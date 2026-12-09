package controller

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

// filterPricingByUsableGroups 返回当前可用模型，并移除调用者不可见的分组名称。
// 结果中的分组切片独立于全局定价缓存，避免不同角色的请求互相污染。
func filterPricingByUsableGroups(pricing []model.Pricing, usableGroup map[string]string, role int) []model.Pricing {
	if len(pricing) == 0 {
		return pricing
	}
	if len(usableGroup) == 0 {
		return []model.Pricing{}
	}

	filtered := make([]model.Pricing, 0, len(pricing))
	for _, item := range pricing {
		item.EnableGroup = slices.DeleteFunc(slices.Clone(item.EnableGroup), func(group string) bool {
			return !service.IsGroupVisible(group, role)
		})
		if len(item.VideoPlugins) > 0 {
			item.VideoPlugins = maps.Clone(item.VideoPlugins)
			maps.DeleteFunc(item.VideoPlugins, func(group string, _ []model.PricingVideoPlugin) bool {
				_, usable := usableGroup[group]
				return !usable || !slices.Contains(item.EnableGroup, group)
			})
		}
		if common.StringsContains(item.EnableGroup, "all") {
			filtered = append(filtered, item)
			continue
		}
		for _, group := range item.EnableGroup {
			if _, ok := usableGroup[group]; ok {
				filtered = append(filtered, item)
				break
			}
		}
	}
	return filtered
}

// GetPricing 返回调用者可见的模型、分组倍率与自动分组目录；角色来自认证中间件。
func GetPricing(c *gin.Context) {
	pricing := model.GetPricing()
	userId, exists := c.Get("id")
	usableGroup := map[string]string{}
	groupRatio := map[string]float64{}
	maps.Copy(groupRatio, ratio_setting.GetGroupRatioCopy())
	var group string
	if exists {
		user, err := model.GetUserCache(userId.(int))
		if err == nil {
			group = user.Group
			for g := range groupRatio {
				ratio, ok := ratio_setting.GetGroupGroupRatio(group, g)
				if ok {
					groupRatio[g] = ratio
				}
			}
		}
	}

	usableGroup = service.GetUserUsableGroups(group)
	role := c.GetInt("role")
	for name := range usableGroup {
		if !service.IsGroupVisible(name, role) {
			delete(usableGroup, name)
		}
	}
	pricing = filterPricingByUsableGroups(pricing, usableGroup, role)
	autoGroups := slices.DeleteFunc(service.GetUserAutoGroup(group), func(name string) bool {
		return !service.IsGroupVisible(name, role)
	})
	// check groupRatio contains usableGroup
	for group := range ratio_setting.GetGroupRatioCopy() {
		if _, ok := usableGroup[group]; !ok {
			delete(groupRatio, group)
		}
	}

	c.JSON(200, gin.H{
		"success":            true,
		"data":               pricing,
		"vendors":            model.GetVendors(),
		"group_ratio":        groupRatio,
		"usable_group":       usableGroup,
		"supported_endpoint": model.GetSupportedEndpointMap(),
		"auto_groups":        autoGroups,
		"recommended_models": model.GetRecommendedModels(),
		"pricing_version":    "a42d372ccf0b5dd13ecf71203521f9d2",
	})
}

func ResetModelRatio(c *gin.Context) {
	defaultStr := ratio_setting.DefaultModelRatio2JSONString()
	err := model.UpdateOption("ModelRatio", defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	err = ratio_setting.UpdateModelRatioByJSONString(defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccessT(c, "Model ratios reset", nil)
}

type updateRecommendedModelRequest struct {
	ModelName   string `json:"model_name"`
	Recommended bool   `json:"recommended"`
}

// UpdateRecommendedModel 设置模型在模型广场的优先推荐置顶状态，仅管理员可调用。
func UpdateRecommendedModel(c *gin.Context) {
	var req updateRecommendedModelRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	name := strings.TrimSpace(req.ModelName)
	if name == "" || len(name) > 512 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid model name"))
		return
	}
	models, err := model.SetModelRecommended(name, req.Recommended)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"recommended_models": models})
}
