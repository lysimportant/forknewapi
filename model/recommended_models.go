package model

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// RecommendedModelsOptionKey 是模型广场优先推荐模型列表在 options 表与内存配置中的键名。
const RecommendedModelsOptionKey = "RecommendedModels"

var recommendedModelsMu sync.Mutex

// ParseRecommendedModels 解析推荐模型 JSON 字符串数组，去空白、去重并保持优先级顺序。
func ParseRecommendedModels(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}, nil
	}
	var parsed []string
	if err := common.UnmarshalJsonStr(trimmed, &parsed); err != nil {
		return nil, errors.New("recommended models must be a JSON array of model names")
	}
	return normalizeRecommendedModels(parsed), nil
}

func normalizeRecommendedModels(items []string) []string {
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

// GetRecommendedModels 返回当前优先推荐的模型名列表（按推荐置顶顺序排列）。
func GetRecommendedModels() []string {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[RecommendedModelsOptionKey]
	common.OptionMapRWMutex.RUnlock()

	models, err := ParseRecommendedModels(raw)
	if err != nil {
		return []string{}
	}
	return models
}

// SetModelRecommended 设置单个模型是否置顶推荐，并持久化到 options 表与内存配置。
func SetModelRecommended(modelName string, recommended bool) ([]string, error) {
	name := strings.TrimSpace(modelName)
	if name == "" || len(name) > 512 {
		return nil, errors.New("invalid model name")
	}

	recommendedModelsMu.Lock()
	defer recommendedModelsMu.Unlock()

	current := GetRecommendedModels()
	next := make([]string, 0, len(current)+1)
	if recommended {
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
	if err := UpdateOption(RecommendedModelsOptionKey, string(encoded)); err != nil {
		return nil, err
	}
	return next, nil
}
