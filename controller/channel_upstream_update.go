package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MoeForge/moego/regexp"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay/channel/advancedcustom"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	"github.com/QuantumNous/new-api/relay/channel/ollama"
	"github.com/QuantumNous/new-api/relay/channel/providerplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"golang.org/x/net/html"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

const (
	channelUpstreamModelUpdateTaskDefaultIntervalMinutes  = 30
	channelUpstreamModelUpdateTaskBatchSize               = 100
	channelUpstreamModelUpdateMinCheckIntervalSeconds     = 300
	channelUpstreamModelUpdateNotifySuppressWindowSeconds = 86400
	channelUpstreamModelUpdateNotifyMaxChannelDetails     = 8
	channelUpstreamModelUpdateNotifyMaxModelDetails       = 12
	channelUpstreamModelUpdateNotifyMaxFailedChannelIDs   = 10
)

var channelUpstreamModelUpdateSelectFields = []string{
	"id",
	"name",
	"type",
	"key",
	"status",
	"base_url",
	"models",
	"model_mapping",
	"settings",
	"setting",
	"other",
	"group",
	"priority",
	"weight",
	"tag",
	"channel_info",
	"header_override",
}

var channelUpstreamModelUpdateNotifyState = struct {
	sync.Mutex
	lastNotifiedAt      int64
	lastChangedChannels int
	lastFailedChannels  int
}{}

type applyChannelUpstreamModelUpdatesRequest struct {
	ID           int      `json:"id"`
	AddModels    []string `json:"add_models"`
	RemoveModels []string `json:"remove_models"`
	IgnoreModels []string `json:"ignore_models"`
}

type applyAllChannelUpstreamModelUpdatesResult struct {
	ChannelID             int      `json:"channel_id"`
	ChannelName           string   `json:"channel_name"`
	AddedModels           []string `json:"added_models"`
	RemovedModels         []string `json:"removed_models"`
	RemainingModels       []string `json:"remaining_models"`
	RemainingRemoveModels []string `json:"remaining_remove_models"`
}

type detectChannelUpstreamModelUpdatesResult struct {
	ChannelID       int      `json:"channel_id"`
	ChannelName     string   `json:"channel_name"`
	AddModels       []string `json:"add_models"`
	RemoveModels    []string `json:"remove_models"`
	LastCheckTime   int64    `json:"last_check_time"`
	AutoAddedModels int      `json:"auto_added_models"`
}

type upstreamModelUpdateChannelSummary struct {
	ChannelName string
	AddCount    int
	RemoveCount int
}

func normalizeModelNames(models []string) []string {
	return lo.Uniq(lo.FilterMap(models, func(model string, _ int) (string, bool) {
		trimmed := strings.TrimSpace(model)
		return trimmed, trimmed != ""
	}))
}

func mergeModelNames(base []string, appended []string) []string {
	merged := normalizeModelNames(base)
	seen := make(map[string]struct{}, len(merged))
	for _, model := range merged {
		seen[model] = struct{}{}
	}
	for _, model := range normalizeModelNames(appended) {
		if _, ok := seen[model]; ok {
			continue
		}
		seen[model] = struct{}{}
		merged = append(merged, model)
	}
	return merged
}

func subtractModelNames(base []string, removed []string) []string {
	removeSet := make(map[string]struct{}, len(removed))
	for _, model := range normalizeModelNames(removed) {
		removeSet[model] = struct{}{}
	}
	return lo.Filter(normalizeModelNames(base), func(model string, _ int) bool {
		_, ok := removeSet[model]
		return !ok
	})
}

func intersectModelNames(base []string, allowed []string) []string {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, model := range normalizeModelNames(allowed) {
		allowedSet[model] = struct{}{}
	}
	return lo.Filter(normalizeModelNames(base), func(model string, _ int) bool {
		_, ok := allowedSet[model]
		return ok
	})
}

func applySelectedModelChanges(originModels []string, addModels []string, removeModels []string) []string {
	// Add wins when the same model appears in both selected lists.
	normalizedAdd := normalizeModelNames(addModels)
	normalizedRemove := subtractModelNames(normalizeModelNames(removeModels), normalizedAdd)
	return subtractModelNames(mergeModelNames(originModels, normalizedAdd), normalizedRemove)
}

func normalizeChannelModelMapping(channel *model.Channel) map[string]string {
	if channel == nil || channel.ModelMapping == nil {
		return nil
	}
	rawMapping := strings.TrimSpace(*channel.ModelMapping)
	if rawMapping == "" || rawMapping == "{}" {
		return nil
	}
	parsed := make(map[string]string)
	if err := common.UnmarshalJsonStr(rawMapping, &parsed); err != nil {
		return nil
	}
	normalized := make(map[string]string, len(parsed))
	for source, target := range parsed {
		normalizedSource := strings.TrimSpace(source)
		normalizedTarget := strings.TrimSpace(target)
		if normalizedSource == "" || normalizedTarget == "" {
			continue
		}
		normalized[normalizedSource] = normalizedTarget
	}
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}

func collectPendingUpstreamModelChangesFromModels(
	localModels []string,
	upstreamModels []string,
	ignoredModels []string,
	modelMapping map[string]string,
) (pendingAddModels []string, pendingRemoveModels []string) {
	localSet := make(map[string]struct{})
	localModels = normalizeModelNames(localModels)
	upstreamModels = normalizeModelNames(upstreamModels)
	for _, modelName := range localModels {
		localSet[modelName] = struct{}{}
	}
	upstreamSet := make(map[string]struct{}, len(upstreamModels))
	for _, modelName := range upstreamModels {
		upstreamSet[modelName] = struct{}{}
	}

	normalizedIgnoredModels := normalizeModelNames(ignoredModels)

	redirectSourceSet := make(map[string]struct{}, len(modelMapping))
	redirectTargetSet := make(map[string]struct{}, len(modelMapping))
	for source, target := range modelMapping {
		redirectSourceSet[source] = struct{}{}
		redirectTargetSet[target] = struct{}{}
	}

	coveredUpstreamSet := make(map[string]struct{}, len(localSet)+len(redirectTargetSet))
	for modelName := range localSet {
		coveredUpstreamSet[modelName] = struct{}{}
	}
	for modelName := range redirectTargetSet {
		coveredUpstreamSet[modelName] = struct{}{}
	}

	pendingAdd := lo.Filter(upstreamModels, func(modelName string, _ int) bool {
		if _, ok := coveredUpstreamSet[modelName]; ok {
			return false
		}
		if lo.ContainsBy(normalizedIgnoredModels, func(ignoredModel string) bool {
			if regexBody, ok := strings.CutPrefix(ignoredModel, "regex:"); ok {
				matched, err := regexp.MatchString(strings.TrimSpace(regexBody), modelName)
				return err == nil && matched
			}
			return ignoredModel == modelName
		}) {
			return false
		}
		return true
	})
	pendingRemove := lo.Filter(localModels, func(modelName string, _ int) bool {
		// Redirect source models are virtual aliases and should not be removed
		// only because they are absent from upstream model list.
		if _, ok := redirectSourceSet[modelName]; ok {
			return false
		}
		_, ok := upstreamSet[modelName]
		return !ok
	})
	return normalizeModelNames(pendingAdd), normalizeModelNames(pendingRemove)
}

func collectPendingUpstreamModelChanges(channel *model.Channel, settings dto.ChannelOtherSettings) (pendingAddModels []string, pendingRemoveModels []string, err error) {
	upstreamModels, err := fetchChannelUpstreamModelIDs(channel)
	if err != nil {
		return nil, nil, err
	}
	pendingAddModels, pendingRemoveModels = collectPendingUpstreamModelChangesFromModels(
		channel.GetModels(),
		upstreamModels,
		settings.UpstreamModelUpdateIgnoredModels,
		normalizeChannelModelMapping(channel),
	)
	return pendingAddModels, pendingRemoveModels, nil
}

func getUpstreamModelUpdateMinCheckIntervalSeconds() int64 {
	interval := int64(common.GetEnvOrDefault(
		"CHANNEL_UPSTREAM_MODEL_UPDATE_MIN_CHECK_INTERVAL_SECONDS",
		channelUpstreamModelUpdateMinCheckIntervalSeconds,
	))
	if interval < 0 {
		return channelUpstreamModelUpdateMinCheckIntervalSeconds
	}
	return interval
}

func parseOpenAIModelIDs(body []byte) ([]string, error) {
	models, err := parseOpenAIModelCatalog(body)
	if err != nil {
		return nil, err
	}
	return normalizeModelNames(lo.Map(models, func(item taskPluginCatalogModel, _ int) string {
		return item.ID
	})), nil
}

// taskPluginCatalogModel keeps the optional type advertised by an OpenAI
// compatible model directory. Model identity remains the exact ID; the type
// accompanies discovery and is saved separately for protocol selection.
type taskPluginCatalogModel struct {
	ID   string
	Type string
}

func parseOpenAIModelCatalog(body []byte) ([]taskPluginCatalogModel, error) {
	var result struct {
		Data *[]OpenAIModel `json:"data"`
	}
	if err := common.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("invalid OpenAI Models response: %w", err)
	}
	if result.Data == nil {
		return nil, fmt.Errorf("invalid OpenAI Models response: data is required")
	}
	models := make([]taskPluginCatalogModel, 0, len(*result.Data))
	seen := make(map[string]int, len(*result.Data))
	for _, item := range *result.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		metaType := ""
		if item.Metadata != nil {
			if value, ok := item.Metadata["type"].(string); ok {
				metaType = strings.TrimSpace(value)
			}
		}
		topType := strings.TrimSpace(item.Type)
		if metaType != "" && topType != "" && metaType != topType {
			return nil, fmt.Errorf("invalid OpenAI Models response: model ID %q has conflicting type and metadata.type values", id)
		}
		modelType := cmp.Or(metaType, topType)
		if index, ok := seen[id]; ok {
			// Identical duplicate entries have historically been normalized away;
			// reject only a contradictory type so filtering cannot silently choose
			// one interpretation of the same upstream ID.
			if models[index].Type != "" && modelType != "" && models[index].Type != modelType {
				return nil, fmt.Errorf("invalid OpenAI Models response: model ID %q has conflicting metadata.type values", id)
			}
			if models[index].Type == "" {
				models[index].Type = modelType
			}
			continue
		}
		seen[id] = len(models)
		models = append(models, taskPluginCatalogModel{ID: id, Type: modelType})
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("OpenAI Models response contains no valid model IDs")
	}
	return models, nil
}

// parseAilinggModelCatalog 解析慧心 AI（ailingg.store）GET /api/v1/models 的包装目录，
// 保留精确大小写与原始顺序；重名模型按文档约定使用数值 model_id 区分。
func parseAilinggModelCatalog(body []byte) ([]taskPluginCatalogModel, error) {
	var result struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
		Success *bool  `json:"success"`
		Data    *[]struct {
			ModelID  *int64 `json:"model_id"`
			Model    string `json:"model"`
			ID       string `json:"id"`
			Type     *int   `json:"type"`
			TypeName string `json:"type_name"`
		} `json:"data"`
	}
	if err := common.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("invalid Ailingg Models response: %w", err)
	}
	if (result.Code != nil && *result.Code != http.StatusOK) || (result.Success != nil && !*result.Success) {
		msg := strings.TrimSpace(result.Message)
		if msg == "" {
			msg = "upstream returned an error"
		}
		if result.Code != nil {
			return nil, fmt.Errorf("Ailingg Models request failed (code %d): %s", *result.Code, msg)
		}
		return nil, fmt.Errorf("Ailingg Models request failed: %s", msg)
	}
	if result.Data == nil {
		return nil, fmt.Errorf("invalid Ailingg Models response: data is required")
	}
	models := make([]taskPluginCatalogModel, 0, len(*result.Data))
	seen := make(map[string]int, len(*result.Data))
	for _, item := range *result.Data {
		numericID := ""
		if item.ModelID != nil && *item.ModelID > 0 {
			numericID = strconv.FormatInt(*item.ModelID, 10)
		}
		id := strings.TrimSpace(item.Model)
		if id == "" {
			id = strings.TrimSpace(item.ID)
		}
		if id == "" {
			id = numericID
		}
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists && numericID != "" {
			if _, numericExists := seen[numericID]; !numericExists {
				id = numericID
			}
		}
		modelType := ""
		typeName := strings.TrimSpace(item.TypeName)
		if (item.Type != nil && *item.Type == 3) || typeName == "视频" {
			modelType = "video"
		} else if (item.Type != nil && *item.Type == 2) || typeName == "图片" {
			modelType = "image"
		}
		if index, ok := seen[id]; ok {
			if models[index].Type == "" {
				models[index].Type = modelType
			}
			continue
		}
		seen[id] = len(models)
		models = append(models, taskPluginCatalogModel{ID: id, Type: modelType})
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("Ailingg Models response contains no valid model IDs")
	}
	return models, nil
}

func sanitizeFetchModelsError(err error, key string) error {
	if err == nil {
		return nil
	}

	// net/http includes the complete request URL in url.Error. Discovery routes
	// may put the API key in a custom query name or value, so never return that
	// wrapper to an API client.
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		err = urlErr.Err
	}

	message := err.Error()
	key = strings.TrimSpace(key)
	if key != "" {
		message = strings.ReplaceAll(message, key, "[REDACTED]")
		message = strings.ReplaceAll(message, url.QueryEscape(key), "[REDACTED]")
		message = strings.ReplaceAll(message, url.PathEscape(key), "[REDACTED]")
	}
	return errors.New(message)
}

func sanitizeAdvancedCustomRequestError(err error, key string, requestURL string) error {
	err = sanitizeFetchModelsError(err, key)
	if err == nil {
		return nil
	}
	parsedURL, parseErr := url.Parse(requestURL)
	if parseErr != nil {
		return err
	}
	message := err.Error()
	for _, value := range parsedURL.Query() {
		for _, secret := range value {
			if secret == "" {
				continue
			}
			message = strings.ReplaceAll(message, secret, "[REDACTED]")
			message = strings.ReplaceAll(message, url.QueryEscape(secret), "[REDACTED]")
			message = strings.ReplaceAll(message, url.PathEscape(secret), "[REDACTED]")
		}
	}
	if key != "" {
		message = strings.ReplaceAll(message, key, "[REDACTED]")
		message = strings.ReplaceAll(message, url.QueryEscape(key), "[REDACTED]")
		message = strings.ReplaceAll(message, url.PathEscape(key), "[REDACTED]")
	}
	return errors.New(message)
}

func getFetchModelsResponseBody(method string, requestURL string, channel *model.Channel, headers http.Header) ([]byte, error) {
	response, err := sendFetchModelsRequest(method, requestURL, channel, headers)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return readFetchModelsResponse(response)
}

func readFetchModelsResponse(response *http.Response) ([]byte, error) {
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status code: %d", response.StatusCode)
	}
	return io.ReadAll(response.Body)
}

// sendFetchModelsRequest sends a model list request through the channel's
// proxy and TLS setting. The caller closes the response body.
func sendFetchModelsRequest(method string, requestURL string, channel *model.Channel, headers http.Header) (*http.Response, error) {
	request, err := http.NewRequest(method, requestURL, nil)
	if err != nil {
		return nil, err
	}
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
		if strings.EqualFold(name, "Host") {
			request.Host = headers.Get(name)
		}
	}
	setting := channel.GetSetting()
	client, err := service.GetHttpClientWithProxySettings(setting.Proxy, setting)
	if err != nil {
		return nil, err
	}
	return client.Do(request)
}

// channelUpstreamModelCatalog 区分可供管理员选择的模型与尚未适配模型，来源为 upstream 或 plugin。
// Models 可填入渠道；目录本身不授权生成，渠道路由模式须保存选择后才能使用。
type channelUpstreamModelCatalog struct {
	Models            []string
	Source            string
	UnsupportedModels []string
	ModelAliases      map[string]string
	ModelTypes        map[string]string
}

// discoveryResponse 将目录中已适配的上游模型显示为建议别名，附带待管理员保存的映射。
// 内部 Models 仍为上游 ID，不影响自动更新检测；该方法不写入渠道或覆盖管理员配置。
func (catalog channelUpstreamModelCatalog) discoveryResponse() gin.H {
	models := append([]string{}, catalog.Models...)
	mapping := make(map[string]string)
	byTarget := make(map[string]string, len(catalog.ModelAliases))
	for alias, target := range catalog.ModelAliases {
		byTarget[target] = alias
	}
	for index, upstream := range models {
		if alias, found := byTarget[upstream]; found {
			models[index] = alias
			mapping[alias] = upstream
		}
	}
	response := gin.H{"success": true, "message": "", "data": models}
	if catalog.Source != "" {
		response["source"] = catalog.Source
		response["unsupported_models"] = catalog.UnsupportedModels
	}
	if len(mapping) > 0 {
		response["model_mapping"] = mapping
	}
	if len(catalog.ModelTypes) > 0 {
		// Keys remain upstream IDs even when data contains suggested aliases:
		// request validation resolves channel mappings before reading the type.
		response["model_types"] = catalog.ModelTypes
	}
	return response
}

// taskPluginDiscoveryAliases 仅为本次目录生成导入建议：固定别名优先，其他型号加前缀。
// 拒绝名称冲突和映射链，不截断或改写精确目标；目录读取不修改渠道配置。
func taskPluginDiscoveryAliases(models []string, discovery jsplugin.ModelDiscovery) (map[string]string, error) {
	items := make([]taskPluginCatalogModel, 0, len(models))
	for _, id := range models {
		items = append(items, taskPluginCatalogModel{ID: id})
	}
	return taskPluginDiscoveryAliasesForCatalog(items, discovery)
}

func taskPluginDiscoveryAliasesForCatalog(models []taskPluginCatalogModel, discovery jsplugin.ModelDiscovery) (map[string]string, error) {
	reserved := make([]string, 0, len(models))
	for _, item := range models {
		reserved = append(reserved, item.ID)
	}
	return taskPluginDiscoveryAliasesForCatalogWithReserved(models, discovery, reserved)
}

func taskPluginDiscoveryAliasesForCatalogWithReserved(models []taskPluginCatalogModel, discovery jsplugin.ModelDiscovery, reservedIDs []string) (map[string]string, error) {
	if discovery.AliasPrefix == "" && len(discovery.Aliases) == 0 {
		if len(discovery.TypePrefixes) == 0 {
			return nil, nil
		}
	}
	byTarget := make(map[string]string, len(discovery.Aliases))
	for alias, target := range discovery.Aliases {
		byTarget[target] = alias
	}
	upstreamIDs := make(map[string]bool, len(reservedIDs))
	for _, id := range reservedIDs {
		upstreamIDs[id] = true
	}
	for _, item := range models {
		if item.ID != "" {
			upstreamIDs[item.ID] = true
		}
	}
	aliases := make(map[string]string, len(models))
	for _, item := range models {
		id := item.ID
		alias, found := byTarget[id]
		if !found {
			prefix := discovery.AliasPrefix
			if typePrefix, ok := discovery.TypePrefixes[item.Type]; ok {
				prefix = typePrefix
			}
			if prefix == "" {
				continue
			}
			alias = prefix + id
		}
		for _, name := range []string{alias, id} {
			if name == "" || strings.TrimSpace(name) != name || !utf8.ValidString(name) || strings.Contains(name, ",") || strings.ContainsFunc(name, unicode.IsControl) {
				return nil, errors.New("model discovery alias contains an invalid model name")
			}
		}
		if len(alias) > 200 {
			return nil, errors.New("model discovery alias exceeds 200 UTF-8 bytes")
		}
		if previous, exists := aliases[alias]; exists && previous != id {
			return nil, errors.New("model discovery alias conflicts with another discovered model")
		}
		if alias != id && upstreamIDs[alias] {
			return nil, errors.New("model discovery alias conflicts with an exact upstream ID")
		}
		aliases[alias] = id
	}
	return aliases, nil
}

func filterTaskPluginModelCatalog(models []taskPluginCatalogModel, discovery jsplugin.ModelDiscovery) (supported []taskPluginCatalogModel, unsupported []string) {
	if discovery.ModelTypes == nil {
		return models, nil
	}
	allowed := make(map[string]struct{}, len(discovery.ModelTypes))
	for _, modelType := range discovery.ModelTypes {
		allowed[modelType] = struct{}{}
	}
	for _, item := range models {
		if _, ok := allowed[item.Type]; !ok {
			unsupported = append(unsupported, item.ID)
			continue
		}
		supported = append(supported, item)
	}
	return supported, unsupported
}

// fetchChannelUpstreamModelCatalog 为管理页面读取模型及其来源；普通渠道保留既有获取规则。
func fetchChannelUpstreamModelCatalog(channel *model.Channel) (channelUpstreamModelCatalog, error) {
	if channel.Type == constant.ChannelTypeTaskPlugin {
		return fetchTaskPluginModelCatalog(channel)
	}
	models, err := fetchChannelUpstreamModelIDs(channel)
	return channelUpstreamModelCatalog{Models: models, Source: "upstream", UnsupportedModels: []string{}}, err
}

// taskPluginModelDiscoveryURL 合并管理员 Base URL 与插件相对路径，避免重复版本前缀。
// 百炼模型目录位于原生 API，兼容模式 Base URL 的后缀不能用于该目录。
func taskPluginModelDiscoveryURL(baseURL string, discovery jsplugin.ModelDiscovery) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed == nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("模型获取需要有效的 HTTP(S) Base URL，且不能包含凭据、查询参数或片段")
	}
	basePath := strings.TrimRight(parsed.Path, "/")
	if discovery.Protocol == "bailian" {
		basePath = strings.TrimSuffix(basePath, "/compatible-mode/v1")
	}
	baseParts := strings.Split(strings.Trim(basePath, "/"), "/")
	pathParts := strings.Split(strings.Trim(discovery.Path, "/"), "/")
	overlap := min(len(baseParts), len(pathParts))
	for overlap > 0 && !slices.Equal(baseParts[len(baseParts)-overlap:], pathParts[:overlap]) {
		overlap--
	}
	parsed.Path = strings.TrimRight(basePath, "/") + "/" + strings.Join(pathParts[overlap:], "/")
	parsed.RawPath = ""
	return parsed, nil
}

// getTaskPluginModelDiscoveryPage 发出一次只读请求，拒绝重定向及超过剩余字节预算的响应。
// headers 仅发送至构造好的渠道地址；状态错误不包含上游正文或凭据。
func getTaskPluginModelDiscoveryPage(ctx context.Context, client *http.Client, requestURL string, headers http.Header, remainingBytes int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header = headers.Clone()
	request.Host = headers.Get("Host")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status code: %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, remainingBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > remainingBytes {
		return nil, errors.New("模型获取响应总大小超过 1 MiB")
	}
	return body, nil
}

// fetchTaskPluginModelCatalog 获取 type-61 插件目录，最多 100 页、1 MiB、30 秒。
// 未声明发现接口的旧插件返回静态目录；空目录或不完整分页显式报错，不回退或发布部分结果。
const (
	globalStoreModelCenterURL = "https://docs.globalstore.ai/api-reference/model-center"
	// The fixed official page and all supported detail pages exceed the generic 1 MiB directory budget.
	globalStoreModelCatalogMaxBytes = int64(4 << 20)
)

type globalStoreModelPage struct {
	Path string
	Type string
}

func globalStoreNodeText(node *html.Node) string {
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(current *html.Node) {
		if current.Type == html.TextNode {
			text.WriteString(current.Data)
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(node)
	return strings.TrimSpace(text.String())
}

func globalStoreAttribute(node *html.Node, name string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val
		}
	}
	return ""
}

func parseGlobalStoreModelCenterIndex(body []byte) ([]globalStoreModelPage, error) {
	document, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("invalid GlobalStore Model Center page: %w", err)
	}
	var modelTable *html.Node
	matchingTables := 0
	var findTables func(*html.Node)
	findTables = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "table" {
			var headerCells []string
			var findHeaders func(*html.Node)
			findHeaders = func(child *html.Node) {
				if child.Type == html.ElementNode && child.Data == "th" {
					headerCells = append(headerCells, globalStoreNodeText(child))
				}
				for nested := child.FirstChild; nested != nil; nested = nested.NextSibling {
					findHeaders(nested)
				}
			}
			findHeaders(node)
			if slices.Equal(headerCells, []string{"分组", "服务类型", "模型"}) {
				matchingTables++
				modelTable = node
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			findTables(child)
		}
	}
	findTables(document)
	if modelTable == nil || matchingTables != 1 {
		return nil, errors.New("invalid GlobalStore Model Center page: published model table is missing or ambiguous")
	}

	pages := make([]globalStoreModelPage, 0)
	seenPaths := make(map[string]struct{})
	var walkRows func(*html.Node) error
	walkRows = func(node *html.Node) error {
		if node.Type == html.ElementNode && node.Data == "tr" {
			var cells []*html.Node
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.ElementNode && child.Data == "td" {
					cells = append(cells, child)
				}
			}
			if len(cells) > 0 {
				if len(cells) != 3 {
					return errors.New("invalid GlobalStore Model Center page: malformed published model row")
				}
				modelType := ""
				switch globalStoreNodeText(cells[1]) {
				case "图片模型":
					modelType = "image"
				case "视频模型":
					modelType = "video"
				default:
					return nil
				}
				var links []*html.Node
				var findLinks func(*html.Node)
				findLinks = func(cell *html.Node) {
					if cell.Type == html.ElementNode && cell.Data == "a" {
						links = append(links, cell)
					}
					for child := cell.FirstChild; child != nil; child = child.NextSibling {
						findLinks(child)
					}
				}
				findLinks(cells[2])
				if len(links) == 0 {
					return errors.New("invalid GlobalStore Model Center page: supported model row has no detail links")
				}
				for _, link := range links {
					path := globalStoreAttribute(link, "href")
					parsed, parseErr := url.Parse(path)
					if parseErr != nil || parsed.IsAbs() || parsed.Host != "" || parsed.RawQuery != "" || parsed.Fragment != "" || !strings.HasPrefix(parsed.Path, "/api-reference/model-center/") {
						return errors.New("invalid GlobalStore Model Center page: model detail link is outside the official model-center path")
					}
					if _, exists := seenPaths[path]; exists {
						return fmt.Errorf("invalid GlobalStore Model Center page: repeated model detail link %q", path)
					}
					seenPaths[path] = struct{}{}
					pages = append(pages, globalStoreModelPage{Path: parsed.Path, Type: modelType})
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := walkRows(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walkRows(modelTable); err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, errors.New("GlobalStore Model Center contains no supported image or video models")
	}
	if len(pages) > 100 {
		return nil, errors.New("GlobalStore Model Center contains more than 100 supported model pages")
	}
	return pages, nil
}

func globalStoreRequestModel(code string) (string, error) {
	for offset := 0; offset < len(code); {
		index := strings.Index(code[offset:], "--data")
		if index < 0 {
			return "", errors.New("request body is missing")
		}
		index += offset + len("--data")
		if strings.HasPrefix(code[index:], "-raw") {
			index += len("-raw")
		}
		for index < len(code) && (code[index] == ' ' || code[index] == '\t' || code[index] == '\r' || code[index] == '\n') {
			index++
		}
		if index >= len(code) || (code[index] != '\'' && code[index] != '"') {
			offset = index
			continue
		}
		quote := code[index]
		index++
		for index < len(code) && code[index] != '{' {
			if code[index] == quote {
				break
			}
			index++
		}
		if index >= len(code) || code[index] != '{' {
			offset = index
			continue
		}
		start := index
		depth := 0
		inString := false
		escaped := false
		for ; index < len(code); index++ {
			char := code[index]
			if inString {
				if escaped {
					escaped = false
				} else if char == '\\' {
					escaped = true
				} else if char == '"' {
					inString = false
				}
				continue
			}
			if char == '"' {
				inString = true
			} else if char == '{' {
				depth++
			} else if char == '}' {
				depth--
				if depth == 0 {
					var request struct {
						Model *string `json:"model"`
					}
					if err := common.Unmarshal([]byte(code[start:index+1]), &request); err != nil {
						return "", fmt.Errorf("request example has invalid JSON: %w", err)
					}
					if request.Model == nil || strings.TrimSpace(*request.Model) == "" || strings.TrimSpace(*request.Model) != *request.Model {
						return "", errors.New("request example has no exact model field")
					}
					return *request.Model, nil
				}
			}
		}
		return "", errors.New("request example has an incomplete JSON body")
	}
	return "", errors.New("request body is missing")
}

func parseGlobalStoreModelDetail(body []byte) (string, error) {
	document, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return "", fmt.Errorf("invalid GlobalStore model detail page: %w", err)
	}
	var article *html.Node
	var findArticle func(*html.Node)
	findArticle = func(node *html.Node) {
		if article == nil && node.Type == html.ElementNode && node.Data == "article" {
			article = node
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			findArticle(child)
		}
	}
	findArticle(document)
	if article == nil {
		return "", errors.New("invalid GlobalStore model detail page: article is missing")
	}
	models := make(map[string]struct{})
	var findRequests func(*html.Node) error
	findRequests = func(node *html.Node) error {
		if node.Type == html.ElementNode && node.Data == "code" {
			code := globalStoreNodeText(node)
			if strings.Contains(code, "curl") && strings.Contains(code, "--data") {
				model, err := globalStoreRequestModel(code)
				if err != nil {
					return err
				}
				models[model] = struct{}{}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := findRequests(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := findRequests(article); err != nil {
		return "", fmt.Errorf("invalid GlobalStore model detail page: %w", err)
	}
	if len(models) != 1 {
		return "", errors.New("invalid GlobalStore model detail page: request examples must declare exactly one model ID")
	}
	for model := range models {
		return model, nil
	}
	return "", errors.New("invalid GlobalStore model detail page: model ID is missing")
}

func parseGlobalStoreModelDetails(pages []globalStoreModelPage, detailBodies [][]byte) ([]taskPluginCatalogModel, error) {
	if len(pages) == 0 || len(pages) != len(detailBodies) {
		return nil, errors.New("invalid GlobalStore Model Center: detail pages do not match the supported model directory")
	}
	models := make([]taskPluginCatalogModel, 0, len(pages))
	seenIDs := make(map[string]struct{}, len(pages))
	for index, page := range pages {
		if page.Type != "image" && page.Type != "video" {
			return nil, fmt.Errorf("invalid GlobalStore Model Center: unsupported media type %q", page.Type)
		}
		id, err := parseGlobalStoreModelDetail(detailBodies[index])
		if err != nil {
			return nil, fmt.Errorf("GlobalStore model detail %q: %w", page.Path, err)
		}
		if _, exists := seenIDs[id]; exists {
			return nil, fmt.Errorf("invalid GlobalStore Model Center: repeated exact model ID %q", id)
		}
		seenIDs[id] = struct{}{}
		models = append(models, taskPluginCatalogModel{ID: id, Type: page.Type})
	}
	return models, nil
}

func fetchGlobalStoreModelCatalog(channel *model.Channel, plugin *jsplugin.LoadedPlugin) (catalog channelUpstreamModelCatalog, err error) {
	defer func() {
		err = sanitizeFetchModelsError(err, "")
	}()
	baseClient, err := service.NewProxyHttpClient(channel.GetSetting().Proxy)
	if err != nil {
		return catalog, errors.New("模型获取的代理配置无效")
	}
	client := *baseClient
	if client.Timeout <= 0 || client.Timeout > 30*time.Second {
		client.Timeout = 30 * time.Second
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	remainingBytes := globalStoreModelCatalogMaxBytes
	fetch := func(requestURL string) ([]byte, error) {
		body, err := getTaskPluginModelDiscoveryPage(ctx, &client, requestURL, nil, remainingBytes)
		if err != nil {
			return nil, err
		}
		remainingBytes -= int64(len(body))
		return body, nil
	}
	indexBody, err := fetch(globalStoreModelCenterURL)
	if err != nil {
		return catalog, err
	}
	pages, err := parseGlobalStoreModelCenterIndex(indexBody)
	if err != nil {
		return catalog, err
	}
	detailBodies := make([][]byte, 0, len(pages))
	for _, page := range pages {
		body, err := fetch("https://docs.globalstore.ai" + page.Path)
		if err != nil {
			return catalog, err
		}
		detailBodies = append(detailBodies, body)
	}
	catalogModels, err := parseGlobalStoreModelDetails(pages, detailBodies)
	if err != nil {
		return catalog, err
	}
	ids := lo.Map(catalogModels, func(item taskPluginCatalogModel, _ int) string { return item.ID })
	models, unsupportedModels := ids, []string{}
	if plugin.Meta.ModelRouting != "channel" {
		models = intersectModelNames(ids, plugin.Meta.Models)
		unsupportedModels = subtractModelNames(ids, plugin.Meta.Models)
	}
	aliases := plugin.Meta.ModelAliases
	if plugin.Meta.ModelRouting == "channel" {
		if plugin.Meta.ModelDiscovery.ModelTypes != nil {
			catalogModels, unsupportedModels = filterTaskPluginModelCatalog(catalogModels, *plugin.Meta.ModelDiscovery)
			models = lo.Map(catalogModels, func(item taskPluginCatalogModel, _ int) string { return item.ID })
		}
		aliases, err = taskPluginDiscoveryAliasesForCatalogWithReserved(catalogModels, *plugin.Meta.ModelDiscovery, ids)
		if err != nil {
			return catalog, err
		}
	}
	modelTypes := make(map[string]string, len(catalogModels))
	for _, item := range catalogModels {
		modelTypes[item.ID] = item.Type
	}
	return channelUpstreamModelCatalog{
		Models: models, Source: "plugin", UnsupportedModels: unsupportedModels,
		ModelAliases: aliases, ModelTypes: modelTypes,
	}, nil
}

func fetchTaskPluginModelCatalog(channel *model.Channel) (catalog channelUpstreamModelCatalog, err error) {
	plugin, ok := jsplugin.DefaultRegistry.Get(channel.GetSetting().TaskPluginKey)
	if !ok {
		return catalog, fmt.Errorf("task plugin %q is not registered", channel.GetSetting().TaskPluginKey)
	}
	if plugin.Meta.ModelDiscovery != nil && plugin.Meta.ModelDiscovery.Protocol == "globalstore" {
		return fetchGlobalStoreModelCatalog(channel, plugin)
	}
	if plugin.Meta.ModelDiscovery == nil {
		if _, hasRoute := plugin.Meta.ModelListRoute(); hasRoute {
			models, err := fetchProviderPluginUpstreamModelIDs(channel, plugin)
			return channelUpstreamModelCatalog{Models: models, Source: "upstream", UnsupportedModels: []string{}}, err
		}
		return channelUpstreamModelCatalog{
			Models: normalizeModelNames(plugin.Meta.Models), Source: "plugin", UnsupportedModels: []string{}, ModelAliases: plugin.Meta.ModelAliases,
			ModelTypes: plugin.Meta.ModelMediaTypes,
		}, nil
	}
	discovery := *plugin.Meta.ModelDiscovery
	baseURL := strings.TrimSpace(channel.GetBaseURL())
	if baseURL == "" {
		baseURL = plugin.Meta.BaseURL
		if baseURL == "" && len(plugin.Meta.ChannelTypes) > 0 {
			baseURL = constant.GetChannelBaseURL(plugin.Meta.ChannelTypes[0])
		}
	}
	requestURL, err := taskPluginModelDiscoveryURL(baseURL, discovery)
	if err != nil {
		return catalog, err
	}
	// 管理目录读取使用副本选择启用密钥，不推进生成请求的轮询索引。
	credentialChannel := *channel
	credentialChannel.ChannelInfo.MultiKeyMode = constant.MultiKeyModeRandom
	key, _, apiErr := credentialChannel.GetNextEnabledKey()
	if apiErr != nil {
		return catalog, fmt.Errorf("获取渠道密钥失败: %w", apiErr)
	}
	key = strings.TrimSpace(key)
	headers := GetAuthHeader(key)
	if discovery.Protocol == "gemini" {
		headers = http.Header{"X-Goog-Api-Key": []string{key}}
	}
	defer func() {
		err = sanitizeFetchModelsError(err, key)
		for _, values := range headers {
			for _, value := range values {
				err = sanitizeFetchModelsError(err, value)
			}
		}
	}()
	if err := applyFetchModelsHeaderOverrides(channel, key, headers); err != nil {
		return catalog, err
	}
	baseClient, err := service.NewProxyHttpClient(channel.GetSetting().Proxy)
	if err != nil {
		return catalog, errors.New("模型获取的代理配置无效")
	}
	client := *baseClient
	if client.Timeout <= 0 || client.Timeout > 30*time.Second {
		client.Timeout = 30 * time.Second
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var ids []string
	var catalogModels []taskPluginCatalogModel
	remainingBytes := int64(1 << 20)
	seenPageTokens := make(map[string]bool)
	seenModelIDs := make(map[string]bool)
	pageToken := ""
	fetchedBailianModels, bailianTotal := 0, -1
	for page := 1; page <= 100; page++ {
		query := requestURL.Query()
		if discovery.Protocol == "gemini" && pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		if discovery.Protocol == "bailian" {
			query.Set("page_no", fmt.Sprint(page))
			query.Set("page_size", "20")
		}
		requestURL.RawQuery = query.Encode()
		body, fetchErr := getTaskPluginModelDiscoveryPage(ctx, &client, requestURL.String(), headers, remainingBytes)
		if fetchErr != nil {
			return catalog, fetchErr
		}
		remainingBytes -= int64(len(body))
		hasNextPage := false
		switch discovery.Protocol {
		case "openai":
			catalogModels, err = parseOpenAIModelCatalog(body)
			if err != nil {
				return catalog, err
			}
			ids = normalizeModelNames(lo.Map(catalogModels, func(item taskPluginCatalogModel, _ int) string {
				return item.ID
			}))
		case "ailingg":
			catalogModels, err = parseAilinggModelCatalog(body)
			if err != nil {
				return catalog, err
			}
			ids = normalizeModelNames(lo.Map(catalogModels, func(item taskPluginCatalogModel, _ int) string {
				return item.ID
			}))
		case "gemini":
			var result struct {
				Models []struct {
					Name string `json:"name"`
				} `json:"models"`
				NextPageToken string `json:"nextPageToken"`
			}
			if err := common.Unmarshal(body, &result); err != nil {
				return catalog, fmt.Errorf("invalid Gemini Models response: %w", err)
			}
			pageToken = result.NextPageToken
			hasNextPage = pageToken != ""
			if hasNextPage && seenPageTokens[pageToken] {
				return catalog, errors.New("invalid Gemini Models response: repeated page token")
			}
			seenPageTokens[pageToken] = true
			// Google 空页可省略 models；是否结束仅取决于 nextPageToken，页数和字节预算仍限制整个目录。
			for _, item := range result.Models {
				id := strings.TrimSpace(strings.TrimPrefix(item.Name, "models/"))
				if id == "" || seenModelIDs[id] {
					return catalog, errors.New("invalid Gemini Models response: empty or repeated model ID")
				}
				seenModelIDs[id] = true
				ids = append(ids, id)
			}
		case "bailian":
			var result struct {
				Success bool `json:"success"`
				Output  *struct {
					Total    *int `json:"total"`
					PageNo   int  `json:"page_no"`
					PageSize int  `json:"page_size"`
					Models   *[]struct {
						Model string `json:"model"`
					} `json:"models"`
				} `json:"output"`
			}
			if err := common.Unmarshal(body, &result); err != nil {
				return catalog, fmt.Errorf("invalid Bailian Models response: %w", err)
			}
			if !result.Success || result.Output == nil || result.Output.Models == nil || result.Output.Total == nil || *result.Output.Total < 0 || result.Output.PageNo != page || result.Output.PageSize <= 0 {
				return catalog, errors.New("invalid Bailian Models response: success, output.models and pagination are required")
			}
			if bailianTotal >= 0 && bailianTotal != *result.Output.Total {
				return catalog, errors.New("invalid Bailian Models response: total changed during pagination")
			}
			bailianTotal = *result.Output.Total
			fetchedBailianModels += len(*result.Output.Models)
			if fetchedBailianModels > bailianTotal || len(*result.Output.Models) > result.Output.PageSize || (len(*result.Output.Models) == 0 && fetchedBailianModels < bailianTotal) {
				return catalog, errors.New("invalid Bailian Models response: model count does not match total")
			}
			for _, item := range *result.Output.Models {
				id := strings.TrimSpace(item.Model)
				if id == "" || seenModelIDs[id] {
					return catalog, errors.New("invalid Bailian Models response: empty or repeated model ID")
				}
				seenModelIDs[id] = true
				ids = append(ids, id)
			}
			hasNextPage = fetchedBailianModels < bailianTotal
		default:
			return catalog, fmt.Errorf("unsupported task plugin model discovery protocol %q", discovery.Protocol)
		}
		if !hasNextPage {
			if len(ids) == 0 {
				return catalog, errors.New("Models response contains no valid model IDs")
			}
			models, unsupportedModels := ids, []string{}
			if plugin.Meta.ModelRouting != "channel" {
				models = intersectModelNames(ids, plugin.Meta.Models)
				unsupportedModels = subtractModelNames(ids, plugin.Meta.Models)
			} else if discovery.ModelTypes != nil {
				filtered, rejected := filterTaskPluginModelCatalog(catalogModels, discovery)
				models = lo.Map(filtered, func(item taskPluginCatalogModel, _ int) string { return item.ID })
				unsupportedModels = rejected
			}
			aliases := plugin.Meta.ModelAliases
			if plugin.Meta.ModelRouting == "channel" {
				if discovery.Protocol == "openai" || discovery.Protocol == "ailingg" {
					aliasModels := catalogModels
					if discovery.ModelTypes != nil {
						aliasModels, _ = filterTaskPluginModelCatalog(catalogModels, discovery)
					}
					aliases, err = taskPluginDiscoveryAliasesForCatalogWithReserved(aliasModels, discovery, ids)
				} else {
					aliases, err = taskPluginDiscoveryAliases(models, discovery)
				}
				if err != nil {
					return catalog, err
				}
			}
			modelTypes := make(map[string]string)
			supportedSet := make(map[string]struct{}, len(models))
			for _, id := range models {
				supportedSet[id] = struct{}{}
			}
			for _, item := range catalogModels {
				if _, supported := supportedSet[item.ID]; supported && (item.Type == "image" || item.Type == "video") {
					modelTypes[item.ID] = item.Type
				}
			}
			typeSettings := dto.ChannelSettings{TaskPluginModelTypes: modelTypes}
			if err := typeSettings.ValidateTaskPluginModelTypes(); err != nil {
				return catalog, err
			}
			return channelUpstreamModelCatalog{
				Models: models, Source: "upstream",
				UnsupportedModels: unsupportedModels,
				ModelAliases:      aliases,
				ModelTypes:        modelTypes,
			}, nil
		}
	}
	return catalog, errors.New("模型获取超过 100 页，未返回不完整目录")
}

func fetchChannelUpstreamModelIDs(channel *model.Channel) ([]string, error) {
	if channel.Type == constant.ChannelTypeTaskPlugin {
		if plugin, ok := jsplugin.DefaultRegistry.Get(channel.GetSetting().TaskPluginKey); ok {
			if _, hasRoute := plugin.Meta.ModelListRoute(); hasRoute {
				return fetchProviderPluginUpstreamModelIDs(channel, plugin)
			}
		}
		catalog, err := fetchTaskPluginModelCatalog(channel)
		if err != nil {
			return nil, err
		}
		// 目录仍有模型但当前插件未适配时，不能把空交集当成上游已下架全部模型。
		if len(catalog.Models) == 0 {
			return nil, errors.New("task plugin catalog contains no supported model IDs; existing channel models are preserved")
		}
		return catalog.Models, nil
	}
	baseURL := constant.GetChannelBaseURL(channel.Type)
	if channel.GetBaseURL() != "" {
		baseURL = channel.GetBaseURL()
	}

	if channel.Type == constant.ChannelTypeOllama {
		key := strings.TrimSpace(strings.Split(channel.Key, "\n")[0])
		models, err := ollama.FetchOllamaModels(baseURL, key)
		if err != nil {
			return nil, err
		}
		return normalizeModelNames(lo.Map(models, func(item ollama.OllamaModel, _ int) string {
			return item.Name
		})), nil
	}

	if channel.Type == constant.ChannelTypeGemini {
		key, _, apiErr := channel.GetNextEnabledKey()
		if apiErr != nil {
			return nil, fmt.Errorf("failed to get channel key: %w", apiErr)
		}
		key = strings.TrimSpace(key)
		models, err := gemini.FetchGeminiModels(baseURL, key, channel.GetSetting())
		if err != nil {
			return nil, err
		}
		return normalizeModelNames(models), nil
	}

	if constant.IsAdvancedCustomChannel(channel.Type) {
		return fetchAdvancedCustomUpstreamModelIDs(channel, baseURL)
	}

	if channel.Type == constant.ChannelTypeCodex {
		return service.FetchCodexChannelModels(channel)
	}

	var url string
	switch channel.Type {
	case constant.ChannelTypeAli:
		url = fmt.Sprintf("%s/compatible-mode/v1/models", baseURL)
	case constant.ChannelTypeZhipu_v4:
		if plan, ok := constant.ChannelSpecialBases[baseURL]; ok && plan.OpenAIBaseURL != "" {
			url = fmt.Sprintf("%s/models", plan.OpenAIBaseURL)
		} else {
			url = fmt.Sprintf("%s/api/paas/v4/models", baseURL)
		}
	case constant.ChannelTypeVolcEngine:
		// 火山方舟 OpenAI 兼容 API 根路径是 /api/v3（chat/embeddings 均为
		// {base}/api/v3/...，见 relay/channel/volcengine 的 GetRequestURL），
		// 不存在 /v1/models 端点。原拼接会导致「获取模型列表」固定 404 失败。
		if plan, ok := constant.ChannelSpecialBases[baseURL]; ok && plan.OpenAIBaseURL != "" {
			url = fmt.Sprintf("%s/v1/models", plan.OpenAIBaseURL)
		} else {
			url = fmt.Sprintf("%s/api/v3/models", baseURL)
		}
	case constant.ChannelTypeMoonshot:
		if plan, ok := constant.ChannelSpecialBases[baseURL]; ok && plan.OpenAIBaseURL != "" {
			url = fmt.Sprintf("%s/models", plan.OpenAIBaseURL)
		} else {
			url = fmt.Sprintf("%s/v1/models", baseURL)
		}
	default:
		url = fmt.Sprintf("%s/v1/models", baseURL)
	}

	key, _, apiErr := channel.GetNextEnabledKey()
	if apiErr != nil {
		return nil, fmt.Errorf("failed to get channel key: %w", apiErr)
	}
	key = strings.TrimSpace(key)

	headers, err := buildFetchModelsHeaders(channel, key)
	if err != nil {
		return nil, sanitizeFetchModelsError(err, key)
	}

	body, err := getFetchModelsResponseBody(http.MethodGet, url, channel, headers)
	if err != nil {
		return nil, sanitizeAdvancedCustomRequestError(err, key, url)
	}

	var result OpenAIModelsResponse
	if err := common.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	ids := lo.Map(result.Data, func(item OpenAIModel, _ int) string {
		if channel.Type == constant.ChannelTypeGemini {
			return strings.TrimPrefix(item.ID, "models/")
		}
		return item.ID
	})
	return normalizeModelNames(ids), nil
}

func fetchAdvancedCustomUpstreamModelIDs(channel *model.Channel, baseURL string) ([]string, error) {
	key, _, apiErr := channel.GetNextEnabledKey()
	if apiErr != nil {
		return nil, fmt.Errorf("failed to get channel key: %w", apiErr)
	}
	key = strings.TrimSpace(key)

	info := &relaycommon.RelayInfo{
		RelayFormat:    types.RelayFormatOpenAI,
		RelayMode:      relayconstant.RelayModeUnknown,
		RequestURLPath: dto.AdvancedCustomModelListPath,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:          channel.Type,
			ChannelBaseUrl:       baseURL,
			ApiKey:               key,
			ChannelOtherSettings: channel.GetOtherSettings(),
		},
	}

	adaptor := &advancedcustom.Adaptor{}
	url, headers, err := adaptor.BuildModelListRequest(info)
	if err != nil {
		return nil, sanitizeFetchModelsError(err, key)
	}
	if err := applyFetchModelsHeaderOverrides(channel, key, headers); err != nil {
		return nil, sanitizeFetchModelsError(err, key)
	}

	body, err := getFetchModelsResponseBody(http.MethodGet, url, channel, headers)
	if err != nil {
		return nil, sanitizeFetchModelsError(err, key)
	}
	return parseOpenAIModelIDs(body)
}

// fetchProviderPluginUpstreamModelIDs lists the models of a channel through
// its plugin's /v1/models relay route, as on an Advanced Custom channel. A
// route with the plugin converter answers in the vendor's format and
// convertResponse turns the reply into an OpenAI model list, chaining more
// pages when the vendor pages it.
func fetchProviderPluginUpstreamModelIDs(channel *model.Channel, plugin *jsplugin.LoadedPlugin) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	key, err := service.PluginModelListKey(ctx, channel, plugin)
	if err != nil {
		return nil, err
	}
	settings := channel.GetOtherSettings()
	settings.AdvancedCustom = plugin.Meta.ChannelRelayConfig(plugin.ChannelConfigFor(settings.PluginConfig), settings.PluginRoutes)
	info := &relaycommon.RelayInfo{
		RelayFormat:    types.RelayFormatOpenAI,
		RelayMode:      relayconstant.RelayModeUnknown,
		RequestURLPath: dto.AdvancedCustomModelListPath,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:          channel.Type,
			ChannelId:            channel.Id,
			ChannelIsMultiKey:    channel.ChannelInfo.IsMultiKey,
			ChannelMultiKeyIndex: pluginKeyIndex(channel, key),
			ChannelBaseUrl:       channel.GetBaseURL(),
			ApiKey:               key,
			ChannelSetting:       channel.GetSetting(),
			ChannelOtherSettings: settings,
		},
	}
	body, err := providerplugin.FetchModelList(ctx, plugin, info, providerplugin.ManagementClient{
		Override: func(headers http.Header, apiKey string) error {
			return applyFetchModelsHeaderOverrides(channel, apiKey, headers)
		},
		Send: func(request *http.Request) (*http.Response, error) {
			return sendChannelRequest(channel, request)
		},
	})
	if err != nil {
		return nil, sanitizeFetchModelsError(err, key)
	}
	return parseOpenAIModelIDs(body)
}

// pluginKeyIndex is the index of the key line key among the channel's keys,
// 0 when it is not one of them.
func pluginKeyIndex(channel *model.Channel, key string) int {
	for index, line := range channel.GetKeys() {
		if line == key {
			return index
		}
	}
	return 0
}

// sendChannelRequest sends a channel management request through the
// channel's proxy and TLS setting. The caller closes the response body.
func sendChannelRequest(channel *model.Channel, request *http.Request) (*http.Response, error) {
	setting := channel.GetSetting()
	client, err := service.GetHttpClientWithProxySettings(setting.Proxy, setting)
	if err != nil {
		return nil, err
	}
	return client.Do(request)
}

func updateChannelUpstreamModelSettings(channel *model.Channel, settings dto.ChannelOtherSettings, updateModels, updateModelTypes bool) error {
	channel.SetOtherSettings(settings)
	updates := map[string]any{
		"settings": channel.OtherSettings,
	}
	if updateModels {
		updates["models"] = channel.Models
	}
	if updateModelTypes {
		updates["setting"] = channel.Setting
	}
	return model.DB.Model(&model.Channel{}).Where("id = ?", channel.Id).Updates(updates).Error
}

// mergeTaskPluginCatalogTypes preserves other channel settings and existing
// model types while refreshing the exact IDs reported by a successful catalog.
// Reading a preview never calls this helper or writes channel configuration.
func mergeTaskPluginCatalogTypes(channel *model.Channel, catalog channelUpstreamModelCatalog) (bool, error) {
	if channel.Type != constant.ChannelTypeTaskPlugin || len(catalog.ModelTypes) == 0 {
		return false, nil
	}
	setting := make(map[string]any)
	if channel.Setting != nil && strings.TrimSpace(*channel.Setting) != "" {
		if err := common.UnmarshalJsonStr(*channel.Setting, &setting); err != nil || setting == nil {
			return false, errors.New("invalid task plugin channel settings")
		}
	}
	types := make(map[string]string)
	if previous, ok := setting["task_plugin_model_types"]; ok {
		encoded, err := common.Marshal(previous)
		if err != nil || common.Unmarshal(encoded, &types) != nil || types == nil {
			return false, errors.New("invalid task plugin model types")
		}
	}
	changed := false
	for id, modelType := range catalog.ModelTypes {
		if types[id] != modelType {
			types[id], changed = modelType, true
		}
	}
	if !changed {
		return false, nil
	}
	typeSettings := dto.ChannelSettings{TaskPluginModelTypes: types}
	if err := typeSettings.ValidateTaskPluginModelTypes(); err != nil {
		return false, err
	}
	setting["task_plugin_model_types"] = types
	encoded, err := common.Marshal(setting)
	if err != nil {
		return false, err
	}
	channel.Setting = common.GetPointer(string(encoded))
	return true, nil
}

func checkAndPersistChannelUpstreamModelUpdates(
	channel *model.Channel,
	settings *dto.ChannelOtherSettings,
	force bool,
	allowAutoApply bool,
) (modelsChanged bool, autoAdded int, err error) {
	now := common.GetTimestamp()
	if !force {
		minInterval := getUpstreamModelUpdateMinCheckIntervalSeconds()
		if settings.UpstreamModelUpdateLastCheckTime > 0 &&
			now-settings.UpstreamModelUpdateLastCheckTime < minInterval {
			return false, 0, nil
		}
	}

	catalog, fetchErr := fetchChannelUpstreamModelCatalog(channel)
	if fetchErr == nil && channel.Type == constant.ChannelTypeTaskPlugin && len(catalog.Models) == 0 {
		fetchErr = errors.New("task plugin catalog contains no supported model IDs; existing channel models are preserved")
	}
	settings.UpstreamModelUpdateLastCheckTime = now
	if fetchErr != nil {
		if err = updateChannelUpstreamModelSettings(channel, *settings, false, false); err != nil {
			return false, 0, err
		}
		return false, 0, fetchErr
	}
	modelTypesChanged, err := mergeTaskPluginCatalogTypes(channel, catalog)
	if err != nil {
		return false, 0, err
	}
	pendingAddModels, pendingRemoveModels := collectPendingUpstreamModelChangesFromModels(
		channel.GetModels(), catalog.Models, settings.UpstreamModelUpdateIgnoredModels, normalizeChannelModelMapping(channel),
	)

	if allowAutoApply && settings.UpstreamModelUpdateAutoSyncEnabled && len(pendingAddModels) > 0 {
		originModels := normalizeModelNames(channel.GetModels())
		mergedModels := mergeModelNames(originModels, pendingAddModels)
		if len(mergedModels) > len(originModels) {
			channel.Models = strings.Join(mergedModels, ",")
			autoAdded = len(mergedModels) - len(originModels)
			modelsChanged = true
		}
		settings.UpstreamModelUpdateLastDetectedModels = []string{}
	} else {
		settings.UpstreamModelUpdateLastDetectedModels = pendingAddModels
	}
	settings.UpstreamModelUpdateLastRemovedModels = pendingRemoveModels

	if err = updateChannelUpstreamModelSettings(channel, *settings, modelsChanged, modelTypesChanged); err != nil {
		return false, autoAdded, err
	}
	if modelsChanged {
		err = channel.UpdateAbilities(nil)
		model.BumpSyncTopic(model.SyncTopicChannels)
		if err != nil {
			return true, autoAdded, err
		}
	}
	return modelsChanged || modelTypesChanged, autoAdded, nil
}

func refreshChannelRuntimeCache() {
	if common.MemoryCacheEnabled {
		func() {
			defer func() {
				if r := recover(); r != nil {
					common.SysLog(common.LogText("InitChannelCache panic: %v", r))
				}
			}()
			model.InitChannelCache()
		}()
	}
}

func shouldSendUpstreamModelUpdateNotification(now int64, changedChannels int, failedChannels int) bool {
	if changedChannels <= 0 && failedChannels <= 0 {
		return true
	}

	channelUpstreamModelUpdateNotifyState.Lock()
	defer channelUpstreamModelUpdateNotifyState.Unlock()

	if channelUpstreamModelUpdateNotifyState.lastNotifiedAt > 0 &&
		now-channelUpstreamModelUpdateNotifyState.lastNotifiedAt < channelUpstreamModelUpdateNotifySuppressWindowSeconds &&
		channelUpstreamModelUpdateNotifyState.lastChangedChannels == changedChannels &&
		channelUpstreamModelUpdateNotifyState.lastFailedChannels == failedChannels {
		return false
	}

	channelUpstreamModelUpdateNotifyState.lastNotifiedAt = now
	channelUpstreamModelUpdateNotifyState.lastChangedChannels = changedChannels
	channelUpstreamModelUpdateNotifyState.lastFailedChannels = failedChannels
	return true
}

func buildUpstreamModelUpdateTaskNotificationContent(
	lang string,
	checkedChannels int,
	changedChannels int,
	detectedAddModels int,
	detectedRemoveModels int,
	autoAddedModels int,
	failedChannelIDs []int,
	channelSummaries []upstreamModelUpdateChannelSummary,
	addModelSamples []string,
	removeModelSamples []string,
) string {
	var builder strings.Builder
	failedChannels := len(failedChannelIDs)
	builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateSummary, map[string]any{
		"Checked":   checkedChannels,
		"Changed":   changedChannels,
		"Added":     detectedAddModels,
		"Removed":   detectedRemoveModels,
		"AutoAdded": autoAddedModels,
		"Failed":    failedChannels,
	}))

	if len(channelSummaries) > 0 {
		displayCount := min(len(channelSummaries), channelUpstreamModelUpdateNotifyMaxChannelDetails)
		builder.WriteString("\n\n")
		builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateChangedChannels, map[string]any{
			"Shown": displayCount,
			"Total": len(channelSummaries),
		}))
		for _, summary := range channelSummaries[:displayCount] {
			builder.WriteString(fmt.Sprintf("\n- %s (+%d / -%d)", summary.ChannelName, summary.AddCount, summary.RemoveCount))
		}
		if len(channelSummaries) > displayCount {
			builder.WriteString("\n- ")
			builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateMoreChannels, map[string]any{
				"Count": len(channelSummaries) - displayCount,
			}))
		}
	}

	normalizedAddModelSamples := normalizeModelNames(addModelSamples)
	if len(normalizedAddModelSamples) > 0 {
		displayCount := min(len(normalizedAddModelSamples), channelUpstreamModelUpdateNotifyMaxModelDetails)
		builder.WriteString("\n\n")
		builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateAddedModels, map[string]any{
			"Shown":  displayCount,
			"Total":  len(normalizedAddModelSamples),
			"Models": strings.Join(normalizedAddModelSamples[:displayCount], ", "),
		}))
		if len(normalizedAddModelSamples) > displayCount {
			builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateMoreOmitted, map[string]any{
				"Count": len(normalizedAddModelSamples) - displayCount,
			}))
		}
	}

	normalizedRemoveModelSamples := normalizeModelNames(removeModelSamples)
	if len(normalizedRemoveModelSamples) > 0 {
		displayCount := min(len(normalizedRemoveModelSamples), channelUpstreamModelUpdateNotifyMaxModelDetails)
		builder.WriteString("\n\n")
		builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateRemovedModels, map[string]any{
			"Shown":  displayCount,
			"Total":  len(normalizedRemoveModelSamples),
			"Models": strings.Join(normalizedRemoveModelSamples[:displayCount], ", "),
		}))
		if len(normalizedRemoveModelSamples) > displayCount {
			builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateMoreOmitted, map[string]any{
				"Count": len(normalizedRemoveModelSamples) - displayCount,
			}))
		}
	}

	if failedChannels > 0 {
		displayCount := min(failedChannels, channelUpstreamModelUpdateNotifyMaxFailedChannelIDs)
		displayIDs := lo.Map(failedChannelIDs[:displayCount], func(channelID int, _ int) string {
			return fmt.Sprintf("%d", channelID)
		})
		builder.WriteString("\n\n")
		builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateFailedChannels, map[string]any{
			"Shown": displayCount,
			"Total": failedChannels,
			"Ids":   strings.Join(displayIDs, ", "),
		}))
		if failedChannels > displayCount {
			builder.WriteString(i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateMoreOmitted, map[string]any{
				"Count": failedChannels - displayCount,
			}))
		}
	}
	return builder.String()
}

type upstreamModelUpdateSummary struct {
	CheckedChannels      int `json:"checked_channels"`
	ChangedChannels      int `json:"changed_channels"`
	DetectedAddModels    int `json:"detected_add_models"`
	DetectedRemoveModels int `json:"detected_remove_models"`
	FailedChannels       int `json:"failed_channels"`
	AutoAddedModels      int `json:"auto_added_models"`
}

// runChannelUpstreamModelUpdateTaskOnce runs one synchronous upstream model
// detection cycle and returns a summary for system task history. It honors ctx
// cancellation between batches so a runner that loses its lease stops promptly.
// force bypasses the per-channel minimum check interval and allowAutoApply lets
// channels with auto-sync enabled adopt detected models automatically. The
// scheduled job calls (force=false, allowAutoApply=true); the manual "detect
// all" trigger calls (force=true, allowAutoApply=false) so it always re-checks
// and only stages changes for explicit review.
func runChannelUpstreamModelUpdateTaskOnce(ctx context.Context, force bool, allowAutoApply bool, report func(processed, total int)) upstreamModelUpdateSummary {
	checkedChannels := 0
	failedChannels := 0
	failedChannelIDs := make([]int, 0)
	changedChannels := 0
	detectedAddModels := 0
	detectedRemoveModels := 0
	autoAddedModels := 0
	channelSummaries := make([]upstreamModelUpdateChannelSummary, 0)
	addModelSamples := make([]string, 0)
	removeModelSamples := make([]string, 0)
	refreshNeeded := false

	// Count the enabled channels up front so progress can be reported as a
	// percentage; a count error is non-fatal (progress just won't show a %).
	var totalChannels int64
	if err := model.DB.Model(&model.Channel{}).Where("status = ?", common.ChannelStatusEnabled).Count(&totalChannels).Error; err != nil {
		totalChannels = 0
	}
	processed := 0

	lastID := 0
scanLoop:
	for {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		var channels []*model.Channel
		query := model.DB.
			Select(channelUpstreamModelUpdateSelectFields).
			Where("status = ?", common.ChannelStatusEnabled).
			Order("id asc").
			Limit(channelUpstreamModelUpdateTaskBatchSize)
		if lastID > 0 {
			query = query.Where("id > ?", lastID)
		}
		err := query.Find(&channels).Error
		if err != nil {
			common.SysLog(common.LogText("upstream model update task query failed: %v", err))
			break
		}
		if len(channels) == 0 {
			break
		}
		lastID = channels[len(channels)-1].Id

		for _, channel := range channels {
			if channel == nil {
				continue
			}
			if ctx != nil && ctx.Err() != nil {
				break scanLoop
			}

			processed++
			if report != nil {
				report(processed, int(totalChannels))
			}

			settings := channel.GetOtherSettings()
			if !settings.UpstreamModelUpdateCheckEnabled {
				continue
			}

			checkedChannels++
			modelsChanged, autoAdded, err := checkAndPersistChannelUpstreamModelUpdates(channel, &settings, force, allowAutoApply)
			if err != nil {
				failedChannels++
				failedChannelIDs = append(failedChannelIDs, channel.Id)
				common.SysLog(common.LogText("upstream model update check failed: channel_id=%d channel_name=%s err=%v", channel.Id, channel.Name, err))
				continue
			}
			currentAddModels := normalizeModelNames(settings.UpstreamModelUpdateLastDetectedModels)
			currentRemoveModels := normalizeModelNames(settings.UpstreamModelUpdateLastRemovedModels)
			currentAddCount := len(currentAddModels) + autoAdded
			currentRemoveCount := len(currentRemoveModels)
			detectedAddModels += currentAddCount
			detectedRemoveModels += currentRemoveCount
			if currentAddCount > 0 || currentRemoveCount > 0 {
				changedChannels++
				channelSummaries = append(channelSummaries, upstreamModelUpdateChannelSummary{
					ChannelName: channel.Name,
					AddCount:    currentAddCount,
					RemoveCount: currentRemoveCount,
				})
			}
			addModelSamples = mergeModelNames(addModelSamples, currentAddModels)
			removeModelSamples = mergeModelNames(removeModelSamples, currentRemoveModels)
			if modelsChanged {
				refreshNeeded = true
			}
			autoAddedModels += autoAdded

			if common.RequestInterval > 0 {
				if ctx == nil {
					time.Sleep(common.RequestInterval)
				} else {
					select {
					case <-ctx.Done():
						break scanLoop
					case <-time.After(common.RequestInterval):
					}
				}
			}
		}

		if len(channels) < channelUpstreamModelUpdateTaskBatchSize {
			break
		}
	}

	if report != nil && (ctx == nil || ctx.Err() == nil) {
		report(int(totalChannels), int(totalChannels)) // mark complete only when the full scan finished
	}

	if refreshNeeded {
		refreshChannelRuntimeCache()
	}

	summary := upstreamModelUpdateSummary{
		CheckedChannels:      checkedChannels,
		ChangedChannels:      changedChannels,
		DetectedAddModels:    detectedAddModels,
		DetectedRemoveModels: detectedRemoveModels,
		FailedChannels:       failedChannels,
		AutoAddedModels:      autoAddedModels,
	}

	if checkedChannels > 0 || common.DebugEnabled {
		common.SysLog(common.LogText(
			"upstream model update task done: checked_channels=%d changed_channels=%d detected_add_models=%d detected_remove_models=%d failed_channels=%d auto_added_models=%d",
			checkedChannels,
			changedChannels,
			detectedAddModels,
			detectedRemoveModels,
			failedChannels,
			autoAddedModels,
		))
	}
	if changedChannels > 0 || failedChannels > 0 {
		now := common.GetTimestamp()
		if !shouldSendUpstreamModelUpdateNotification(now, changedChannels, failedChannels) {
			common.SysLog(common.LogText(
				"upstream model update notification skipped in 24h window: changed_channels=%d failed_channels=%d",
				changedChannels,
				failedChannels,
			))
			return summary
		}
		service.NotifyUpstreamModelUpdateWatchers(func(lang string) (string, string) {
			return i18n.Translate(lang, i18n.MsgChannelUpstreamUpdateNotifySubject),
				buildUpstreamModelUpdateTaskNotificationContent(
					lang,
					checkedChannels,
					changedChannels,
					detectedAddModels,
					detectedRemoveModels,
					autoAddedModels,
					failedChannelIDs,
					channelSummaries,
					addModelSamples,
					removeModelSamples,
				)
		})
	}
	return summary
}

func ApplyChannelUpstreamModelUpdates(c *gin.Context) {
	var req applyChannelUpstreamModelUpdatesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.ID <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "invalid channel id",
		})
		return
	}

	channel, err := model.GetChannelById(req.ID, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	beforeSettings := channel.GetOtherSettings()
	ignoredModels := intersectModelNames(req.IgnoreModels, beforeSettings.UpstreamModelUpdateLastDetectedModels)

	addedModels, removedModels, remainingModels, remainingRemoveModels, modelsChanged, err := applyChannelUpstreamModelUpdates(
		channel,
		req.AddModels,
		req.IgnoreModels,
		req.RemoveModels,
	)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	if modelsChanged {
		refreshChannelRuntimeCache()
	}

	recordManageAudit(c, "channel.upstream_apply", map[string]any{
		"id": channel.Id,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"id":                      channel.Id,
			"added_models":            addedModels,
			"removed_models":          removedModels,
			"ignored_models":          ignoredModels,
			"remaining_models":        remainingModels,
			"remaining_remove_models": remainingRemoveModels,
			"models":                  channel.Models,
			"settings":                channel.OtherSettings,
		},
	})
}

func DetectChannelUpstreamModelUpdates(c *gin.Context) {
	var req applyChannelUpstreamModelUpdatesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.ID <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "invalid channel id",
		})
		return
	}

	channel, err := model.GetChannelById(req.ID, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	settings := channel.GetOtherSettings()
	modelsChanged, autoAdded, err := checkAndPersistChannelUpstreamModelUpdates(channel, &settings, true, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if modelsChanged {
		refreshChannelRuntimeCache()
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": detectChannelUpstreamModelUpdatesResult{
			ChannelID:       channel.Id,
			ChannelName:     channel.Name,
			AddModels:       normalizeModelNames(settings.UpstreamModelUpdateLastDetectedModels),
			RemoveModels:    normalizeModelNames(settings.UpstreamModelUpdateLastRemovedModels),
			LastCheckTime:   settings.UpstreamModelUpdateLastCheckTime,
			AutoAddedModels: autoAdded,
		},
	})
}

func applyChannelUpstreamModelUpdates(
	channel *model.Channel,
	addModelsInput []string,
	ignoreModelsInput []string,
	removeModelsInput []string,
) (
	addedModels []string,
	removedModels []string,
	remainingModels []string,
	remainingRemoveModels []string,
	modelsChanged bool,
	err error,
) {
	settings := channel.GetOtherSettings()
	pendingAddModels := normalizeModelNames(settings.UpstreamModelUpdateLastDetectedModels)
	pendingRemoveModels := normalizeModelNames(settings.UpstreamModelUpdateLastRemovedModels)
	addModels := intersectModelNames(addModelsInput, pendingAddModels)
	ignoreModels := intersectModelNames(ignoreModelsInput, pendingAddModels)
	removeModels := intersectModelNames(removeModelsInput, pendingRemoveModels)
	removeModels = subtractModelNames(removeModels, addModels)

	originModels := normalizeModelNames(channel.GetModels())
	nextModels := applySelectedModelChanges(originModels, addModels, removeModels)
	modelsChanged = !slices.Equal(originModels, nextModels)
	if modelsChanged {
		channel.Models = strings.Join(nextModels, ",")
	}

	settings.UpstreamModelUpdateIgnoredModels = mergeModelNames(settings.UpstreamModelUpdateIgnoredModels, ignoreModels)
	if len(addModels) > 0 {
		settings.UpstreamModelUpdateIgnoredModels = subtractModelNames(settings.UpstreamModelUpdateIgnoredModels, addModels)
	}
	remainingModels = subtractModelNames(pendingAddModels, append(addModels, ignoreModels...))
	remainingRemoveModels = subtractModelNames(pendingRemoveModels, removeModels)
	settings.UpstreamModelUpdateLastDetectedModels = remainingModels
	settings.UpstreamModelUpdateLastRemovedModels = remainingRemoveModels
	settings.UpstreamModelUpdateLastCheckTime = common.GetTimestamp()

	if err := updateChannelUpstreamModelSettings(channel, settings, modelsChanged, false); err != nil {
		return nil, nil, nil, nil, false, err
	}

	if modelsChanged {
		err := channel.UpdateAbilities(nil)
		model.BumpSyncTopic(model.SyncTopicChannels)
		if err != nil {
			return addModels, removeModels, remainingModels, remainingRemoveModels, true, err
		}
	}
	return addModels, removeModels, remainingModels, remainingRemoveModels, modelsChanged, nil
}

func collectPendingApplyUpstreamModelChanges(settings dto.ChannelOtherSettings) (pendingAddModels []string, pendingRemoveModels []string) {
	return normalizeModelNames(settings.UpstreamModelUpdateLastDetectedModels), normalizeModelNames(settings.UpstreamModelUpdateLastRemovedModels)
}

func findEnabledChannelsAfterID(lastID int, batchSize int) ([]*model.Channel, error) {
	var channels []*model.Channel
	query := model.DB.
		Select(channelUpstreamModelUpdateSelectFields).
		Where("status = ?", common.ChannelStatusEnabled).
		Order("id asc").
		Limit(batchSize)
	if lastID > 0 {
		query = query.Where("id > ?", lastID)
	}
	return channels, query.Find(&channels).Error
}

func ApplyAllChannelUpstreamModelUpdates(c *gin.Context) {
	results := make([]applyAllChannelUpstreamModelUpdatesResult, 0)
	failed := make([]int, 0)
	refreshNeeded := false
	addedModelCount := 0
	removedModelCount := 0

	lastID := 0
	for {
		channels, err := findEnabledChannelsAfterID(lastID, channelUpstreamModelUpdateTaskBatchSize)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if len(channels) == 0 {
			break
		}
		lastID = channels[len(channels)-1].Id

		for _, channel := range channels {
			if channel == nil {
				continue
			}

			settings := channel.GetOtherSettings()
			if !settings.UpstreamModelUpdateCheckEnabled {
				continue
			}

			pendingAddModels, pendingRemoveModels := collectPendingApplyUpstreamModelChanges(settings)
			if len(pendingAddModels) == 0 && len(pendingRemoveModels) == 0 {
				continue
			}

			addedModels, removedModels, remainingModels, remainingRemoveModels, modelsChanged, err := applyChannelUpstreamModelUpdates(
				channel,
				pendingAddModels,
				nil,
				pendingRemoveModels,
			)
			if err != nil {
				failed = append(failed, channel.Id)
				continue
			}
			if modelsChanged {
				refreshNeeded = true
			}
			addedModelCount += len(addedModels)
			removedModelCount += len(removedModels)
			results = append(results, applyAllChannelUpstreamModelUpdatesResult{
				ChannelID:             channel.Id,
				ChannelName:           channel.Name,
				AddedModels:           addedModels,
				RemovedModels:         removedModels,
				RemainingModels:       remainingModels,
				RemainingRemoveModels: remainingRemoveModels,
			})
		}

		if len(channels) < channelUpstreamModelUpdateTaskBatchSize {
			break
		}
	}

	if refreshNeeded {
		refreshChannelRuntimeCache()
	}

	recordManageAudit(c, "channel.upstream_apply_all", map[string]any{
		"count": len(results),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"processed_channels": len(results),
			"added_models":       addedModelCount,
			"removed_models":     removedModelCount,
			"failed_channel_ids": failed,
			"results":            results,
		},
	})
}

// DetectAllChannelUpstreamModelUpdates enqueues a model_update system task
// (manual variant) instead of scanning inline. Routing the manual trigger
// through the framework gives it the same cross-instance lease dedup and run
// history as the scheduled scan. If any model_update task is already active, the
// manual run is rejected so the caller does not mistake a scheduled run for this
// manual one.
func DetectAllChannelUpstreamModelUpdates(c *gin.Context) {
	task, created, err := service.EnqueueSystemTask(model.SystemTaskTypeModelUpdate, modelUpdateTaskPayload{Manual: true})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !created {
		msg := common.NewMessage("A model update task is already running or queued. Cannot start this manual task")
		common.ApiErrorStatus(c, http.StatusConflict, msg, gin.H{"data": gin.H{
			"task_id": task.TaskID,
			"status":  task.Status,
			"type":    task.Type,
		}})
		return
	}

	recordManageAudit(c, "channel.upstream_detect_all", map[string]any{
		"task_id": task.TaskID,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"task_id": task.TaskID,
			"status":  task.Status,
		},
	})
}
