package controller

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanvasDynamicPluginCatalog(t *testing.T) {
	const midjourneyPluginKey = "midjourney-image"
	db := setupCanvasBridgeDB(t, "sqlite")
	transport := blockCanvasEstimateNetwork(t)
	user := model.User{
		Username: "canvas-dynamic-fixture", Password: "placeholder", AffCode: "canvasdynamic",
		Status: common.UserStatusEnabled, Group: "default", Quota: 900000,
	}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{
		UserId: user.Id, Key: strings.Repeat("d", 48), Status: common.TokenStatusEnabled,
		RemainQuota: 700000, ExpiredTime: -1,
	}
	require.NoError(t, db.Create(&token).Error)

	type mediaContract struct{ protocol, mediaType, contract string }
	contracts := []mediaContract{
		{"openai_image", "image", "openai-images"},
		{"openai_video", "video", "newapi-video-v1"},
	}
	type catalogCase struct {
		pluginKey, modelID, mediaType, contract string
	}
	var cases []catalogCase
	coveredMedia := make(map[string]bool)
	modes, prices := make(map[string]string), make(map[string]string)
	generation := jsplugin.DefaultRegistry.Generation()
	for _, plugin := range generation.Plugins() {
		if plugin.Meta.ModelRouting != "channel" {
			continue
		}
		var supported []mediaContract
		for _, contract := range contracts {
			if slices.ContainsFunc(plugin.Meta.Protocols, func(claim jsplugin.ProtocolClaim) bool {
				return claim.Name == contract.protocol
			}) {
				supported = append(supported, contract)
			}
		}
		if len(supported) == 0 {
			continue
		}

		fixturePrefix := "CanvasFixture-MiXeD-" + plugin.Meta.Key + "-"
		settings := dto.ChannelSettings{TaskPluginKey: plugin.Meta.Key}
		var channelModels []string
		for _, contract := range supported {
			modelID := fixturePrefix + contract.mediaType
			coveredMedia[contract.mediaType] = true
			channelModels = append(channelModels, modelID)
			cases = append(cases, catalogCase{plugin.Meta.Key, modelID, contract.mediaType, contract.contract})
		}
		if len(supported) > 1 {
			settings.TaskPluginModelTypes = make(map[string]string, len(supported))
			for i, contract := range supported {
				settings.TaskPluginModelTypes[channelModels[i]] = contract.mediaType
			}
			unknownID := fixturePrefix + "UnTyped"
			channelModels = append(channelModels, unknownID)
			cases = append(cases, catalogCase{pluginKey: plugin.Meta.Key, modelID: unknownID})
		}
		price := "0.125"
		if plugin.Meta.Key == midjourneyPluginKey {
			price = `tier("request", fixed(0.125))`
		}
		for _, modelID := range channelModels {
			_, declared := generation.CanonicalModel(modelID)
			require.False(t, declared, "fixture ID %q is already declared", modelID)
			modes[modelID] = "tiered_expr"
			prices[modelID] = price
		}
		channel := canvasFixtureChannel(t, db, "default", channelModels...)
		channel.SetSetting(settings)
		require.NoError(t, db.Model(channel).Updates(map[string]any{
			"type": constant.ChannelTypeTaskPlugin, "setting": *channel.Setting,
		}).Error)
	}
	require.True(t, slices.ContainsFunc(cases, func(test catalogCase) bool {
		return test.pluginKey == midjourneyPluginKey && test.mediaType == "image"
	}), "expected the built-in Midjourney image plugin")
	require.True(t, coveredMedia["video"], "expected at least one dynamic video plugin")
	withTieredBillingConfig(t, modes, prices)
	model.InitChannelCache()

	router := gin.New()
	router.GET("/v1/canvas/catalog", middleware.TokenAuth(), GetCanvasCatalog)
	response := canvasBridgeRequest(t, router, http.MethodGet, "/v1/canvas/catalog", token.Key, nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var catalog struct {
		Models []canvasCatalogModel `json:"models"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &catalog))
	assert.Len(t, catalog.Models, len(cases))
	byID := make(map[string]canvasCatalogModel, len(catalog.Models))
	for _, item := range catalog.Models {
		require.NotContains(t, byID, item.ID, "duplicate catalog model ID")
		byID[item.ID] = item
	}
	for _, test := range cases {
		name := test.mediaType
		if name == "" {
			name = "untyped"
		}
		t.Run(test.pluginKey+"/"+name, func(t *testing.T) {
			item, found := byID[test.modelID]
			require.True(t, found, "catalog is missing exact model ID %q", test.modelID)
			assert.Equal(t, test.mediaType, item.MediaType)
			assert.Equal(t, test.contract, item.Contract)
			if test.contract == "" {
				assert.False(t, item.Available)
				assert.Equal(t, "missing_profile", item.UnavailableReason)
				return
			}
			assert.True(t, item.Available, item.UnavailableReason)
			assert.Empty(t, item.UnavailableReason)
		})
	}
	assert.Zero(t, transport.requests.Load(), "catalog must not call an upstream provider")
}
