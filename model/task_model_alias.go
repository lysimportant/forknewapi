package model

import (
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
)

// TaskAliasTarget 表示跨渠道聚合后的模型别名或渠道授权模型。
// Declared 为空表示渠道模式或同插件存在多个映射尾目标；ChannelScoped 仅允许
// 显式绑定插件的类型 61 渠道在选中后解析自己的映射，不依赖全局模型声明。
type TaskAliasTarget struct {
	Alias         string
	Declared      string
	PluginKey     string
	ChannelScoped bool
}

type taskAliasView struct {
	generation                 uint64
	expiresAt                  time.Time
	byExact                    map[string]TaskAliasTarget
	byFold                     map[string]TaskAliasTarget
	pricingOnlyByExact         map[string]TaskAliasTarget
	usageByExact               map[string]taskAliasUsage
	channelProvidersByExact    map[string][]string
	channelUsageByKey          map[string]map[string]taskAliasUsage
	activeStaticPluginsByModel map[string]map[string]bool
}

type taskAliasUsage struct {
	schema   map[string]jsplugin.UsageFieldSchema
	examples []jsplugin.UsageExample
}

// ChannelScopedTaskPluginKeys returns the sorted unique keys of channel-routed
// task plugins bound to at least one enabled channel serving exact model name.
func ChannelScopedTaskPluginKeys(g *jsplugin.RoutingGeneration, name string) []string {
	if g == nil || name == "" {
		return nil
	}
	view := loadFreshTaskAliasView(g)
	if view == nil {
		return nil
	}
	return slices.Clone(view.channelProvidersByExact[name])
}

// taskPricingUsage resolves display metadata without changing the routing
// target. Channel-scoped targets intentionally have no global Declared model.
func taskPricingUsage(g *jsplugin.RoutingGeneration, name string) (*jsplugin.LoadedPlugin, taskAliasUsage, bool) {
	channelKeys := ChannelScopedTaskPluginKeys(g, name)
	if len(channelKeys) > 0 {
		view := loadFreshTaskAliasView(g)
		staticProviders := g.PluginsByModel(name)
		hasActiveStatic := false
		if view != nil {
			activeStatic := view.activeStaticPluginsByModel[name]
			for _, provider := range staticProviders {
				if activeStatic[provider.Meta.Key] {
					hasActiveStatic = true
					break
				}
			}
		}
		if !hasActiveStatic {
			if plugin, ok := g.Get(channelKeys[0]); ok {
				if view != nil {
					if usage, found := view.channelUsageByKey[name][channelKeys[0]]; found {
						return plugin, usage, true
					}
				}
				schema, examples := plugin.Meta.UsageForModel(name)
				return plugin, taskAliasUsage{schema, examples}, true
			}
		}
	}
	if plugin, ok := g.GetByModel(name); ok {
		schema, examples := plugin.Meta.UsageForModel(name)
		return plugin, taskAliasUsage{schema, examples}, true
	}
	target, ok := resolveTaskModelAlias(g, name, true)
	if !ok {
		return nil, taskAliasUsage{}, false
	}
	plugin, ok := g.Get(target.PluginKey)
	if !ok {
		return nil, taskAliasUsage{}, false
	}
	if target.ChannelScoped {
		if view := loadFreshTaskAliasView(g); view != nil {
			if usage, found := view.usageByExact[name]; found {
				return plugin, usage, true
			}
		}
	}
	schema, examples := plugin.Meta.UsageForModel(target.Declared)
	return plugin, taskAliasUsage{schema, examples}, true
}

func taskPricingPlugins(g *jsplugin.RoutingGeneration, name string) []*jsplugin.LoadedPlugin {
	staticProviders := g.PluginsByModel(name)
	channelKeys := ChannelScopedTaskPluginKeys(g, name)
	if len(channelKeys) > 0 {
		view := loadFreshTaskAliasView(g)
		activeStatic := map[string]bool(nil)
		if view != nil {
			activeStatic = view.activeStaticPluginsByModel[name]
		}
		seen := make(map[string]bool, len(staticProviders)+len(channelKeys))
		merged := make([]*jsplugin.LoadedPlugin, 0, len(staticProviders)+len(channelKeys))
		for _, provider := range staticProviders {
			_, hasOverride := billing_setting.GetPluginBillingExpr(provider.Meta.Key, name)
			if activeStatic[provider.Meta.Key] || hasOverride {
				seen[provider.Meta.Key] = true
				merged = append(merged, provider)
			}
		}
		for _, key := range channelKeys {
			if seen[key] {
				continue
			}
			if plugin, ok := g.Get(key); ok {
				seen[key] = true
				merged = append(merged, plugin)
			}
		}
		slices.SortFunc(merged, func(a, b *jsplugin.LoadedPlugin) int {
			switch {
			case a.Meta.Key < b.Meta.Key:
				return -1
			case a.Meta.Key > b.Meta.Key:
				return 1
			default:
				return 0
			}
		})
		return merged
	}
	if len(staticProviders) > 0 {
		return staticProviders
	}
	if target, ok := resolveTaskModelAlias(g, name, true); ok && target.ChannelScoped {
		if plugin, ok := g.Get(target.PluginKey); ok {
			return []*jsplugin.LoadedPlugin{plugin}
		}
	}
	return nil
}

func taskPricingProviderUsage(g *jsplugin.RoutingGeneration, name string, provider *jsplugin.LoadedPlugin) taskAliasUsage {
	if provider != nil && provider.Meta.ModelRouting == "channel" {
		if view := loadFreshTaskAliasView(g); view != nil {
			if usage, found := view.channelUsageByKey[name][provider.Meta.Key]; found {
				return usage
			}
		}
	}
	if plugin, usage, ok := taskPricingUsage(g, name); ok && plugin.Meta.Key == provider.Meta.Key {
		return usage
	}
	schema, examples := provider.Meta.UsageForModel(name)
	return taskAliasUsage{schema, examples}
}

// Keep the channel plugin's existing billing fields for saved expressions,
// including harmless legacy fields such as seconds*0, while allowing fields
// introduced by its selected profile. This must not rewrite stored prices.
func taskPricingValidationSchema(g *jsplugin.RoutingGeneration, name string, provider *jsplugin.LoadedPlugin) map[string]jsplugin.UsageFieldSchema {
	isChannelProvider := provider != nil && provider.Meta.ModelRouting == "channel" && slices.Contains(ChannelScopedTaskPluginKeys(g, name), provider.Meta.Key)
	if !isChannelProvider {
		target, ok := resolveTaskModelAlias(g, name, true)
		isChannelProvider = ok && target.ChannelScoped && target.PluginKey == provider.Meta.Key
	}
	if isChannelProvider {
		schema := jsplugin.CloneUsageSchema(provider.Meta.UsageSchema)
		if schema == nil {
			schema = make(map[string]jsplugin.UsageFieldSchema)
		}
		usage := taskPricingProviderUsage(g, name, provider)
		for key, field := range usage.schema {
			schema[key] = field
		}
		return schema
	}
	schema, _ := provider.Meta.UsageForModel(name)
	return schema
}

const taskAliasViewTTL = 60 * time.Second

var (
	taskAliasViewPtr   atomic.Pointer[taskAliasView]
	taskAliasRebuildMu sync.Mutex
)

// ResolveTaskModelAlias 返回 name 对应的模型别名或渠道授权模型。
// 渠道模式仅匹配已保存的精确名称，旧别名保持 ASCII 大小写折叠。
// g 为请求固定的路由代次；代次不一致或缓存过期时从已启用渠道重建，未找到返回 false。
func ResolveTaskModelAlias(g *jsplugin.RoutingGeneration, name string) (TaskAliasTarget, bool) {
	return resolveTaskModelAlias(g, name, false)
}

func resolveTaskModelAlias(g *jsplugin.RoutingGeneration, name string, forPricing bool) (TaskAliasTarget, bool) {
	if g == nil || name == "" {
		return TaskAliasTarget{}, false
	}
	view := loadFreshTaskAliasView(g)
	if view == nil {
		return TaskAliasTarget{}, false
	}
	if target, ok := view.byExact[name]; ok {
		return target, true
	}
	if forPricing {
		if target, ok := view.pricingOnlyByExact[name]; ok {
			return target, true
		}
	}
	target, ok := view.byFold[jsplugin.ASCIIFold(name)]
	return target, ok
}

// ResolveTaskPluginModel matches a client model name against a plugin's
// declared models as the host protocols do: a case variant is served under
// the declared spelling, a channel alias under the alias. declared is the
// model of models the name stands for. A nil g matches exact names only.
func ResolveTaskPluginModel(g *jsplugin.RoutingGeneration, name string, models []string) (served, declared string, ok bool) {
	if slices.Contains(models, name) {
		return name, name, true
	}
	if canonical, found := g.CanonicalModel(name); found {
		if !slices.Contains(models, canonical) {
			return "", "", false
		}
		return canonical, canonical, true
	}
	target, found := ResolveTaskModelAlias(g, name)
	if !found || target.Declared == "" || !slices.Contains(models, target.Declared) {
		return "", "", false
	}
	return target.Alias, target.Declared, true
}

func loadFreshTaskAliasView(g *jsplugin.RoutingGeneration) *taskAliasView {
	view := taskAliasViewPtr.Load()
	if taskAliasViewFresh(view, g.Number) {
		return view
	}
	taskAliasRebuildMu.Lock()
	defer taskAliasRebuildMu.Unlock()
	view = taskAliasViewPtr.Load()
	if taskAliasViewFresh(view, g.Number) {
		return view
	}
	rebuilt := buildTaskAliasView(g)
	taskAliasViewPtr.Store(rebuilt)
	return rebuilt
}

func taskAliasViewFresh(view *taskAliasView, generation uint64) bool {
	return view != nil && view.generation == generation && time.Now().Before(view.expiresAt)
}

func rebuildTaskAliasView() {
	taskAliasRebuildMu.Lock()
	defer taskAliasRebuildMu.Unlock()
	taskAliasViewPtr.Store(buildTaskAliasView(jsplugin.DefaultRegistry.Generation()))
}

type taskAliasDraft struct {
	spellings     []string
	byPlugin      map[string]map[string]struct{}
	channelScoped bool
	usageByExact  map[string][]taskAliasUsage
}

func buildTaskAliasView(generation *jsplugin.RoutingGeneration) *taskAliasView {
	genNum := uint64(0)
	if generation != nil {
		genNum = generation.Number
	}
	view := &taskAliasView{
		generation:                 genNum,
		expiresAt:                  time.Now().Add(taskAliasViewTTL),
		byExact:                    make(map[string]TaskAliasTarget),
		byFold:                     make(map[string]TaskAliasTarget),
		pricingOnlyByExact:         make(map[string]TaskAliasTarget),
		usageByExact:               make(map[string]taskAliasUsage),
		channelProvidersByExact:    make(map[string][]string),
		channelUsageByKey:          make(map[string]map[string]taskAliasUsage),
		activeStaticPluginsByModel: make(map[string]map[string]bool),
	}
	if DB == nil {
		return view
	}

	var channels []Channel
	err := DB.Select("id", "type", "models", "model_mapping", "setting").
		Where("status = ?", common.ChannelStatusEnabled).
		Find(&channels).Error
	if err != nil {
		common.SysError(common.LogText("rebuild task alias view: %s", err.Error()))
		return view
	}

	channelProviderSets := make(map[string]map[string]bool)
	recordChannelProvider := func(alias string, plugin *jsplugin.LoadedPlugin, usage taskAliasUsage) {
		if plugin == nil || alias == "" {
			return
		}
		key := plugin.Meta.Key
		set := channelProviderSets[alias]
		if set == nil {
			set = make(map[string]bool)
			channelProviderSets[alias] = set
		}
		set[key] = true
		byKey := view.channelUsageByKey[alias]
		if byKey == nil {
			byKey = make(map[string]taskAliasUsage)
			view.channelUsageByKey[alias] = byKey
		}
		if existing, exists := byKey[key]; !exists {
			byKey[key] = usage
		} else if !reflect.DeepEqual(existing, usage) {
			byKey[key] = taskAliasUsage{plugin.Meta.UsageSchema, plugin.Meta.UsageExamples}
		}
	}
	recordActiveStatic := func(modelName string, plugin *jsplugin.LoadedPlugin) {
		if plugin == nil || modelName == "" {
			return
		}
		set := view.activeStaticPluginsByModel[modelName]
		if set == nil {
			set = make(map[string]bool)
			view.activeStaticPluginsByModel[modelName] = set
		}
		set[plugin.Meta.Key] = true
	}

	drafts := make(map[string]*taskAliasDraft)
	for i := range channels {
		channel := &channels[i]
		var channelPlugin *jsplugin.LoadedPlugin
		var setting dto.ChannelSettings
		var boundPlugins []*jsplugin.LoadedPlugin
		if (channel.Type == constant.ChannelTypeTaskPlugin || channel.Type == constant.ChannelTypeNewAPI) && channel.Setting != nil && *channel.Setting != "" {
			// GetSetting 在解析失败时保存渠道；这里只加载部分列，必须保持只读。
			if err := common.UnmarshalJsonStr(*channel.Setting, &setting); err != nil {
				common.SysError(common.LogText("task alias view: channel %d invalid setting JSON (%T)", channel.Id, err))
				continue
			}
			if channel.Type == constant.ChannelTypeTaskPlugin {
				if plugin, ok := generation.Get(setting.TaskPluginKey); ok {
					boundPlugins = append(boundPlugins, plugin)
					if plugin.Meta.ModelRouting == "channel" {
						channelPlugin = plugin
					}
				}
			} else {
				seenKeys := make(map[string]bool)
				if setting.TaskPluginKey != "" {
					if plugin, ok := generation.Get(setting.TaskPluginKey); ok {
						seenKeys[plugin.Meta.Key] = true
						boundPlugins = append(boundPlugins, plugin)
					}
				}
				for _, extKey := range setting.TaskExtendPluginKeys {
					if extKey == "" || seenKeys[extKey] {
						continue
					}
					if plugin, ok := generation.Get(extKey); ok {
						seenKeys[extKey] = true
						boundPlugins = append(boundPlugins, plugin)
					}
				}
			}
		} else if generation != nil {
			boundPlugins = generation.PluginsByChannelType(channel.Type)
		}
		mappingJSON := channel.GetModelMapping()
		modelMap := make(map[string]string)
		if mappingJSON != "" && mappingJSON != "{}" {
			if err := common.UnmarshalJsonStr(mappingJSON, &modelMap); err != nil {
				common.SysError(common.LogText("task alias view: channel %d model_mapping: %s", channel.Id, err.Error()))
				continue
			}
		}
		inModels := make(map[string]struct{})
		for _, modelName := range channel.GetModels() {
			inModels[modelName] = struct{}{}
		}
		for alias := range inModels {
			if alias == "" {
				continue
			}
			tail, cyclic := followChannelModelMapping(modelMap, alias)
			if cyclic {
				common.SysError(common.LogText("task alias mapping cycle dropped: channel=%d key=%q", channel.Id, alias))
				continue
			}
			for _, bp := range boundPlugins {
				if bp.Meta.ModelRouting == "channel" {
					modelType := TaskPluginModelType(bp, setting, tail)
					schema, examples := bp.Meta.UsageForModelType(tail, modelType)
					recordChannelProvider(alias, bp, taskAliasUsage{schema, examples})
				} else {
					if canonical, ok := generation.CanonicalModel(alias); ok && slices.Contains(bp.Meta.Models, canonical) {
						recordActiveStatic(canonical, bp)
					}
					if canonical, ok := generation.CanonicalModel(tail); ok && slices.Contains(bp.Meta.Models, canonical) {
						recordActiveStatic(canonical, bp)
					}
				}
			}
			if canonical, declared := generation.CanonicalModel(alias); declared && (canonical == alias || channelPlugin == nil) {
				continue
			}
			plugin := channelPlugin
			declared := ""
			if plugin == nil {
				if modelMap[alias] == "" {
					continue
				}
				var ok bool
				declared, ok = generation.CanonicalModel(tail)
				if !ok {
					continue
				}
				plugin, ok = generation.GetByModel(declared)
				if !ok {
					continue
				}
			}
			fold := jsplugin.ASCIIFold(alias)
			draft := drafts[fold]
			if draft == nil {
				draft = &taskAliasDraft{byPlugin: make(map[string]map[string]struct{}), usageByExact: make(map[string][]taskAliasUsage)}
				drafts[fold] = draft
			}
			draft.spellings = append(draft.spellings, alias)
			draft.channelScoped = draft.channelScoped || channelPlugin != nil
			declareds := draft.byPlugin[plugin.Meta.Key]
			if declareds == nil {
				declareds = make(map[string]struct{})
				draft.byPlugin[plugin.Meta.Key] = declareds
			}
			declareds[declared] = struct{}{}
			if channelPlugin != nil {
				modelType := TaskPluginModelType(channelPlugin, setting, tail)
				schema, examples := channelPlugin.Meta.UsageForModelType(tail, modelType)
				draft.usageByExact[alias] = append(draft.usageByExact[alias], taskAliasUsage{schema, examples})
			}
		}
	}
	for alias, set := range channelProviderSets {
		keys := make([]string, 0, len(set))
		for key := range set {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		view.channelProvidersByExact[alias] = keys
	}

	for _, draft := range drafts {
		alias := draft.spellings[0]
		for _, spelling := range draft.spellings[1:] {
			if spelling < alias {
				alias = spelling
			}
		}
		if len(draft.byPlugin) != 1 {
			pluginKeys := make([]string, 0, len(draft.byPlugin))
			for key := range draft.byPlugin {
				pluginKeys = append(pluginKeys, key)
			}
			common.SysLog(common.LogText("task model alias %q dropped: maps to multiple plugins %v", alias, pluginKeys))
			continue
		}
		var pluginKey, declared string
		for key, declareds := range draft.byPlugin {
			pluginKey = key
			if len(declareds) == 1 {
				for name := range declareds {
					declared = name
				}
			}
		}
		target := TaskAliasTarget{
			Alias:         alias,
			Declared:      declared,
			PluginKey:     pluginKey,
			ChannelScoped: draft.channelScoped,
		}
		if draft.channelScoped {
			exact := view.byExact
			if _, declared := generation.CanonicalModel(alias); declared {
				// A channel spelling that folds to a declaration is pricing-only.
				exact = view.pricingOnlyByExact
			}
			for _, spelling := range draft.spellings {
				target.Alias = spelling
				exact[spelling] = target
				if usages := draft.usageByExact[spelling]; len(usages) > 0 {
					usage := usages[0]
					for _, other := range usages[1:] {
						if !reflect.DeepEqual(usage, other) {
							plugin, _ := generation.Get(pluginKey)
							usage = taskAliasUsage{plugin.Meta.UsageSchema, plugin.Meta.UsageExamples}
							break
						}
					}
					view.usageByExact[spelling] = usage
				}
			}
		} else {
			view.byFold[jsplugin.ASCIIFold(alias)] = target
		}
	}
	return view
}

// followChannelModelMapping 按 ModelMappedHelper 的规则解析单个渠道的映射。
// 自映射停在当前名称，其他循环返回 cyclic=true，调用方必须拒绝该模型。
func followChannelModelMapping(modelMap map[string]string, start string) (string, bool) {
	current := start
	visited := map[string]bool{current: true}
	for {
		mapped, exists := modelMap[current]
		if !exists || mapped == "" {
			return current, false
		}
		if visited[mapped] {
			if mapped == current {
				return current, false
			}
			return "", true
		}
		visited[mapped] = true
		current = mapped
	}
}
