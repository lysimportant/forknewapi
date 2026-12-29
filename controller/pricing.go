package controller

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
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
		// The pricing cache is shared by all viewers.
		groups := make([]string, 0, len(item.EnableGroup))
		for _, group := range item.EnableGroup {
			if !service.IsGroupVisible(group, role) {
				continue
			}
			if _, ok := usableGroup[group]; ok || group == "all" {
				groups = append(groups, group)
			}
		}
		if len(groups) > 0 {
			item.EnableGroup = groups
			if len(item.VideoPlugins) > 0 {
				item.VideoPlugins = maps.Clone(item.VideoPlugins)
				maps.DeleteFunc(item.VideoPlugins, func(group string, _ []model.PricingVideoPlugin) bool {
					_, usable := usableGroup[group]
					return !usable || !slices.Contains(item.EnableGroup, group)
				})
			}
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// GetPricing 返回调用者可见的模型、分组倍率与自动分组目录；角色来自认证中间件。
func GetPricing(c *gin.Context) {
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	if userGroup == "" {
		if userId, exists := c.Get("id"); exists {
			if user, err := model.GetUserCache(userId.(int)); err == nil {
				userGroup = user.Group
			}
		}
	}
	usableGroup := service.GetUserUsableGroups(userGroup)
	role := c.GetInt("role")
	for name := range usableGroup {
		if !service.IsGroupVisible(name, role) {
			delete(usableGroup, name)
		}
	}
	pricing := filterPricingByUsableGroups(model.GetPricing(), usableGroup, role)
	autoGroups := slices.DeleteFunc(service.GetUserAutoGroup(userGroup), func(name string) bool {
		return !service.IsGroupVisible(name, role)
	})
	groupRatio := ratio_setting.GetGroupRatioCopy()
	for group := range groupRatio {
		if _, ok := usableGroup[group]; !ok {
			delete(groupRatio, group)
			continue
		}
		if userGroup != "" {
			if ratio, ok := ratio_setting.GetGroupGroupRatio(userGroup, group); ok {
				groupRatio[group] = ratio
			}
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
		"maintenance_models": model.GetMaintenanceModels(),
		"model_order":        service.BuildModelSquareOrder(pricing),
		"pricing_version":    "a42d372ccf0b5dd13ecf71203521f9d2",
	})
}

type modelSquareUsage struct {
	ModelName  string `json:"model_name"`
	Icon       string `json:"icon,omitempty"`
	VendorName string `json:"vendor_name,omitempty"`
	VendorIcon string `json:"vendor_icon,omitempty"`
	Requests   int64  `json:"requests"`
	Tokens     int64  `json:"tokens"`
}

// GetModelSquareUsage lists every model of the model square, whichever group
// can see it, with its usage for the order preview.
func GetModelSquareUsage(c *gin.Context) {
	days := c.DefaultQuery("days", "7")
	if err := operation_setting.ValidateModelSquareOption("model_square_setting.sort_days", days); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	dayCount, _ := strconv.Atoi(days)
	totals, err := service.GetModelUsageTotals(dayCount)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	usage := make(map[string]model.ModelUsageTotal, len(totals))
	for _, total := range totals {
		usage[total.ModelName] = total
	}
	pricing := model.GetPricing()
	vendors := make(map[int]model.PricingVendor)
	for _, vendor := range model.GetVendors() {
		vendors[vendor.ID] = vendor
	}
	rows := make([]modelSquareUsage, 0, len(pricing))
	for _, item := range pricing {
		vendor := vendors[item.VendorID]
		total := usage[item.ModelName]
		rows = append(rows, modelSquareUsage{
			ModelName:  item.ModelName,
			Icon:       item.Icon,
			VendorName: vendor.Name,
			VendorIcon: vendor.Icon,
			Requests:   total.Requests,
			Tokens:     total.Tokens,
		})
	}
	common.ApiSuccess(c, rows)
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

type updateMaintenanceModelRequest struct {
	ModelName   string `json:"model_name"`
	Maintenance bool   `json:"maintenance"`
}

// UpdateMaintenanceModel 设置模型在模型广场的维护状态并隔绝请求，仅管理员可调用。
func UpdateMaintenanceModel(c *gin.Context) {
	var req updateMaintenanceModelRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	name := strings.TrimSpace(req.ModelName)
	if name == "" || len(name) > 512 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid model name"))
		return
	}
	models, err := model.SetModelMaintenance(name, req.Maintenance)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"maintenance_models": models})
}
