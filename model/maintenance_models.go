package model

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// MaintenanceModelsOptionKey 是模型广场维护中模型列表在 options 表与内存配置中的键名。
const MaintenanceModelsOptionKey = "MaintenanceModels"

var maintenanceModelsMu sync.Mutex

// ParseMaintenanceModels 解析维护中模型 JSON 字符串数组，去空白、去重并保持顺序。
func ParseMaintenanceModels(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}, nil
	}
	var parsed []string
	if err := common.UnmarshalJsonStr(trimmed, &parsed); err != nil {
		return nil, errors.New("maintenance models must be a JSON array of model names")
	}
	return normalizeMaintenanceModels(parsed), nil
}

func normalizeMaintenanceModels(items []string) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		name := strings.TrimSpace(item)
		if name == "" || len(name) > 512 || slices.Contains(result, name) {
			continue
		}
		result = append(result, name)
	}
	return result
}

// GetMaintenanceModels 返回当前处于维护状态的模型名列表。
func GetMaintenanceModels() []string {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[MaintenanceModelsOptionKey]
	common.OptionMapRWMutex.RUnlock()

	models, err := ParseMaintenanceModels(raw)
	if err != nil {
		return []string{}
	}
	return models
}

// IsModelInMaintenance 检查指定模型（或其规范化匹配名）是否处于维护状态。
func IsModelInMaintenance(modelName string) bool {
	name := strings.TrimSpace(modelName)
	if name == "" {
		return false
	}
	models := GetMaintenanceModels()
	if len(models) == 0 {
		return false
	}
	if slices.Contains(models, name) {
		return true
	}
	if formatted := ratio_setting.FormatMatchingModelName(name); formatted != "" && slices.Contains(models, formatted) {
		return true
	}
	if routed := ratio_setting.RoutingMatchModelName(name); routed != "" && slices.Contains(models, routed) {
		return true
	}
	return false
}

// SetModelMaintenance 设置单个模型是否处于维护状态，并持久化到 options 表与内存配置。
func SetModelMaintenance(modelName string, maintenance bool) ([]string, error) {
	name := strings.TrimSpace(modelName)
	if name == "" || len(name) > 512 {
		return nil, errors.New("invalid model name")
	}

	maintenanceModelsMu.Lock()
	defer maintenanceModelsMu.Unlock()

	current := GetMaintenanceModels()
	next := make([]string, 0, len(current)+1)
	if maintenance {
		next = append(next, name)
	}
	for _, item := range current {
		if item != name {
			next = append(next, item)
		}
	}

	encoded, err := common.Marshal(next)
	if err != nil {
		return nil, err
	}
	if err := UpdateOption(MaintenanceModelsOptionKey, string(encoded)); err != nil {
		return nil, err
	}
	return next, nil
}
