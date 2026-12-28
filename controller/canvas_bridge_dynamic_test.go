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

func TestCanvasDynamicKlongStaticOverlap(t *testing.T) {
	const (
		modelID = "gemini-omni-1.2-flash"
		plugin  = "klong-video-partner"
	)
	db := setupCanvasBridgeDB(t, "sqlite")
	require.NoError(t, db.AutoMigrate(&model.CanvasManagedToken{}))
	transport := blockCanvasEstimateNetwork(t)
	generation := jsplugin.DefaultRegistry.Generation()
	vertex, found := generation.Get("vertex-ai")
	require.True(t, found, "fixture requires the built-in Vertex AI plugin")
	require.Contains(t, vertex.Meta.Models, modelID)
	binding, found := generation.LookupPluginEndpoint(http.MethodPost, "/v1/videos", plugin)
	require.True(t, found, "fixture requires the built-in Klong video endpoint")
	require.Equal(t, "channel", binding.Plugin.Meta.ModelRouting)
	require.Equal(t, "openai_video", binding.Protocol)

	user := model.User{
		Username: "canvas-klong-overlap", Password: "placeholder", AffCode: "canvasklongoverlap",
		Status: common.UserStatusEnabled, Group: "default", Quota: 900000,
	}
	require.NoError(t, db.Create(&user).Error)
	authorizedToken := model.Token{
		UserId: user.Id, Key: strings.Repeat("k", 48), Status: common.TokenStatusEnabled,
		RemainQuota: 700000, ExpiredTime: -1, Group: "vip",
	}
	otherGroupToken := model.Token{
		UserId: user.Id, Key: strings.Repeat("d", 48), Status: common.TokenStatusEnabled,
		RemainQuota: 700000, ExpiredTime: -1, Group: "default",
	}
	require.NoError(t, db.Create(&authorizedToken).Error)
	require.NoError(t, db.Create(&otherGroupToken).Error)
	channel := canvasFixtureChannel(t, db, "vip", modelID)
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: plugin})
	require.NoError(t, db.Model(channel).Updates(map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "setting": *channel.Setting,
	}).Error)
	model.InitChannelCache()

	router := gin.New()
	router.GET("/v1/canvas/catalog", middleware.TokenAuth(), GetCanvasCatalog)
	for _, test := range []struct {
		name    string
		token   model.Token
		priced  bool
		visible bool
	}{
		{"priced authorized channel", authorizedToken, true, true},
		{"unpriced authorized channel", authorizedToken, false, true},
		{"priced channel outside token group", otherGroupToken, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			modes, prices := map[string]string{}, map[string]string{}
			if test.priced {
				modes[modelID] = "tiered_expr"
				prices[modelID] = `u("seconds") * 0.125`
			}
			withTieredBillingConfig(t, modes, prices)
			response := canvasBridgeRequest(t, router, http.MethodGet, "/v1/canvas/catalog", test.token.Key, nil)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var catalog struct {
				Models []canvasCatalogModel `json:"models"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &catalog))
			if !test.visible {
				assert.Empty(t, catalog.Models)
				return
			}
			require.Len(t, catalog.Models, 1)
			item := catalog.Models[0]
			assert.Equal(t, modelID, item.ID)
			assert.Equal(t, "video", item.MediaType)
			assert.Equal(t, "newapi-video-v1", item.Contract)
			assert.Equal(t, test.priced, item.Available, item.UnavailableReason)
			if test.priced {
				assert.Empty(t, item.UnavailableReason)
				router.POST("/v1/videos", func(c *gin.Context) {
					defer common.CleanupBodyStorage(c)
					c.Next()
				}, middleware.TokenAuth(), middleware.RouteTaskPluginEndpoint(), middleware.PrepareTaskPluginEndpoint(), middleware.Distribute(), func(c *gin.Context) {
					assert.Equal(t, channel.Id, common.GetContextKeyInt(c, constant.ContextKeyChannelId))
					pinned, found := common.GetContextKeyType[jsplugin.PinnedEndpoint](c, jsplugin.ContextKeyPinnedEndpoint)
					require.True(t, found)
					assert.Same(t, binding.Plugin, pinned.Plugin)
					assert.Equal(t, modelID, pinned.Model)
					c.Status(http.StatusNoContent)
				})
				prepared := canvasBridgeRequest(t, router, http.MethodPost, "/v1/videos", test.token.Key, map[string]any{
					"model": item.ID, "prompt": "A still landscape", "seconds": 5, "resolution": "360p",
				})
				require.Equal(t, http.StatusNoContent, prepared.Code, prepared.Body.String())
			} else {
				assert.Equal(t, "missing_pricing", item.UnavailableReason)
			}
		})
	}
	assert.Zero(t, transport.requests.Load(), "catalog must not call an upstream provider")
}

func TestCanvasDynamicKlongUpscale(t *testing.T) {
	const (
		upscale = "视频超分"
		normal  = "Canvas-Klong-Normal"
		alias   = "Canvas-Klong-Upscale-Alias"
		hidden  = "Canvas-Klong-Hidden"
		plugin  = "klong-video-partner"
	)
	db := setupCanvasBridgeDB(t, "sqlite")
	transport := blockCanvasEstimateNetwork(t)
	user := model.User{Username: "canvas-klong-fixture", Password: "placeholder", AffCode: "canvasklong", Status: common.UserStatusEnabled, Group: "default", Quota: 900000}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{
		UserId: user.Id, Key: strings.Repeat("k", 48), Status: common.TokenStatusEnabled, RemainQuota: 700000, ExpiredTime: -1,
		ModelLimitsEnabled: true, ModelLimits: strings.Join([]string{upscale, normal, alias}, ","),
	}
	require.NoError(t, db.Create(&token).Error)
	channel := canvasFixtureChannel(t, db, "default", upscale, normal, alias, hidden)
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: plugin})
	mapping, err := common.Marshal(map[string]string{alias: upscale})
	require.NoError(t, err)
	require.NoError(t, db.Model(channel).Updates(map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "setting": *channel.Setting, "model_mapping": string(mapping),
	}).Error)
	modes := map[string]string{upscale: "tiered_expr", normal: "tiered_expr", alias: "tiered_expr"}
	prices := map[string]string{upscale: `u("seconds") * 0.125 + u("input_videos") * 0.025`, normal: `u("seconds") * 0.125`, alias: "0.125"}
	withTieredBillingConfig(t, modes, prices)
	model.InitChannelCache()

	router := gin.New()
	router.Use(func(c *gin.Context) {
		defer common.CleanupBodyStorage(c)
		c.Next()
	})
	router.GET("/v1/canvas/catalog", middleware.TokenAuth(), GetCanvasCatalog)
	router.POST("/v1/canvas/estimate", middleware.TokenAuth(), EstimateCanvasPrice)
	router.POST("/v1/videos", middleware.TokenAuth(), middleware.PinTaskPluginEndpoint(), middleware.PrepareTaskPluginEndpoint(), func(c *gin.Context) {
		t.Error("JSON must not reach the real upscale submission handler")
		c.Status(http.StatusInternalServerError)
	})
	loadCatalog := func(t *testing.T) map[string]canvasCatalogModel {
		t.Helper()
		response := canvasBridgeRequest(t, router, http.MethodGet, "/v1/canvas/catalog", token.Key, nil)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var catalog struct {
			Models []canvasCatalogModel `json:"models"`
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &catalog))
		byID := make(map[string]canvasCatalogModel, len(catalog.Models))
		for _, item := range catalog.Models {
			byID[item.ID] = item
		}
		return byID
	}
	byID := loadCatalog(t)
	require.Len(t, byID, 3)
	assert.True(t, byID[upscale].Available, byID[upscale].UnavailableReason)
	assert.Equal(t, "video", byID[upscale].MediaType)
	assert.Equal(t, "newapi-video-v1", byID[upscale].Contract)
	assert.Equal(t, []string{"video"}, byID[upscale].InputMediaTypes)
	assert.Equal(t, []any{"video"}, byID[upscale].Capabilities["mentionMediaTypes"])
	assert.NotContains(t, byID[upscale].Capabilities, "videoReferences")
	assert.NotContains(t, byID, hidden)
	for _, name := range []string{normal, alias} {
		assert.True(t, byID[name].Available, byID[name].UnavailableReason)
		assert.Equal(t, []string{"text"}, byID[name].InputMediaTypes)
	}

	upscaleEstimate := canvasEstimateRequest{Model: upscale, Contract: "newapi-video-v1", InputMedia: canvasReferenceInputs(0, 1, 0)}
	response := canvasBridgeRequest(t, router, http.MethodPost, "/v1/canvas/estimate", token.Key, upscaleEstimate)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"estimated_quota":"75000"`)
	assert.Contains(t, response.Body.String(), `"estimate_only":true`)
	assert.Contains(t, response.Body.String(), byID[upscale].PricingVersion)
	response = canvasBridgeRequest(t, router, http.MethodPost, "/v1/canvas/estimate", token.Key, canvasEstimateRequest{
		Model: normal, Contract: "newapi-video-v1", InputText: "A still landscape", Parameters: map[string]any{"seconds": 6},
	})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"estimated_quota":"375000"`)
	for _, tc := range []struct {
		name    string
		changes map[string]any
		status  int
		code    string
	}{
		{"no video", nil, http.StatusBadRequest, "invalid_estimate"},
		{"two videos", map[string]any{"input_media": canvasReferenceInputs(0, 2, 0)}, http.StatusBadRequest, "invalid_estimate"},
		{"image", map[string]any{"input_media": canvasReferenceInputs(1, 0, 0)}, http.StatusBadRequest, "invalid_estimate"},
		{"audio", map[string]any{"input_media": canvasReferenceInputs(0, 0, 1)}, http.StatusBadRequest, "invalid_estimate"},
		{"video URL", map[string]any{"input_media": []any{map[string]any{"type": "video", "role": "reference_video", "url": "https://canvas.invalid/video.mp4"}}}, http.StatusBadRequest, "invalid_estimate"},
		{"generation prompt", map[string]any{"input_media": upscaleEstimate.InputMedia, "input_text": "Generate a video"}, http.StatusBadRequest, "invalid_estimate"},
		{"generation parameters", map[string]any{"input_media": upscaleEstimate.InputMedia, "parameters": map[string]any{"seconds": 12}}, http.StatusBadRequest, "invalid_estimate"},
		{"another public model", map[string]any{"model": alias, "input_media": upscaleEstimate.InputMedia}, http.StatusUnprocessableEntity, "media_input_unsupported"},
		{"token model restriction", map[string]any{"model": hidden, "input_media": upscaleEstimate.InputMedia}, http.StatusForbidden, "model_not_allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{"model": upscale, "contract": upscaleEstimate.Contract}
			for key, value := range tc.changes {
				body[key] = value
			}
			response := canvasBridgeRequest(t, router, http.MethodPost, "/v1/canvas/estimate", token.Key, body)
			assert.Equal(t, tc.status, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), `"code":"`+tc.code+`"`)
		})
	}
	response = canvasBridgeRequest(t, router, http.MethodPost, "/v1/videos", token.Key, map[string]any{"model": upscale, "video": "https://canvas.invalid/video.mp4"})
	assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "multipart/form-data")

	t.Run("missing price", func(t *testing.T) {
		withTieredBillingConfig(t, map[string]string{}, map[string]string{})
		item := loadCatalog(t)[upscale]
		assert.False(t, item.Available)
		assert.Equal(t, "missing_pricing", item.UnavailableReason)
		assert.NotContains(t, item.InputMediaTypes, "video")
		response := canvasBridgeRequest(t, router, http.MethodPost, "/v1/canvas/estimate", token.Key, upscaleEstimate)
		assert.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
	})
	t.Run("conflicting upstream mapping", func(t *testing.T) {
		other := canvasFixtureChannel(t, db, "default", upscale)
		mapping, err := common.Marshal(map[string]string{upscale: normal})
		require.NoError(t, err)
		require.NoError(t, db.Model(other).Updates(map[string]any{
			"type": constant.ChannelTypeTaskPlugin, "setting": *channel.Setting, "model_mapping": string(mapping),
		}).Error)
		model.InitChannelCache()
		item := loadCatalog(t)[upscale]
		assert.True(t, item.Available, item.UnavailableReason)
		assert.Equal(t, []string{"text"}, item.InputMediaTypes)
		response := canvasBridgeRequest(t, router, http.MethodPost, "/v1/canvas/estimate", token.Key, upscaleEstimate)
		assert.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
		assert.Contains(t, response.Body.String(), `"code":"media_input_unsupported"`)
	})
	var savedUser model.User
	var savedToken model.Token
	require.NoError(t, db.First(&savedUser, user.Id).Error)
	require.NoError(t, db.First(&savedToken, token.Id).Error)
	assert.Equal(t, user.Quota, savedUser.Quota)
	assert.Equal(t, token.RemainQuota, savedToken.RemainQuota)
	assert.Zero(t, savedUser.UsedQuota)
	assert.Zero(t, savedToken.UsedQuota)
	assert.Zero(t, transport.requests.Load())
}
