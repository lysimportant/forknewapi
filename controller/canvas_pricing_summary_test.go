package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanvasMidjourneyPricingSummary(t *testing.T) {
	db := setupCanvasBridgeDB(t, "sqlite")
	transport := blockCanvasEstimateNetwork(t)
	const inherited, upscale, variation, explicit, conditional, perImage = "mj-price-inherited", "mj_upscale", "mj_variation", "mj-price-explicit", "mj-price-conditional", "wan2.6-t2i"
	mj := canvasFixtureChannel(t, db, "vip", inherited, upscale, variation, explicit, conditional)
	require.NoError(t, db.Model(mj).Updates(map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "setting": `{"task_plugin_key":"midjourney-image"}`,
	}).Error)
	other := canvasFixtureChannel(t, db, "vip", perImage)
	require.NoError(t, db.Model(other).Update("type", constant.ChannelTypeAli).Error)
	model.InitChannelCache()
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"default":{"vip":0.2}}`))
	operation_setting.USDExchangeRate = 1
	withTieredBillingConfig(t,
		map[string]string{
			inherited: "tiered_expr", upscale: "tiered_expr", variation: "tiered_expr",
			explicit: "tiered_expr", conditional: "tiered_expr", perImage: "tiered_expr",
		},
		map[string]string{
			inherited:   `tier("request", fixed(2.2))`,
			upscale:     `tier("base", fixed(0.5))`,
			variation:   `tier("default", fixed(1.6))`,
			explicit:    `v1:u("image_count") * 1.5e-1`,
			conditional: `tier("request", u("image_count") * 2.2) * (header("X-Quality") == "high" ? 2 : 1)`,
			perImage:    `tier("request", u("image_count") * 2.2)`,
		},
	)
	require.NoError(t, db.Create(&model.Model{ModelName: perImage, Status: 1, Endpoints: `["image-generation"]`}).Error)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "vip")
		c.Next()
	})
	router.GET("/v1/canvas/catalog", GetCanvasCatalog)
	response := canvasBridgeRequest(t, router, http.MethodGet, "/v1/canvas/catalog", "", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var catalog struct {
		Models []canvasCatalogModel `json:"models"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &catalog))
	require.Len(t, catalog.Models, 6)
	items := make(map[string]canvasCatalogModel, len(catalog.Models))
	for _, item := range catalog.Models {
		items[item.ID] = item
	}
	for _, test := range []struct {
		model, mode, headline, compact string
	}{
		{inherited, "按次计费", "44 积分 / 次", "44积分/次"},
		{upscale, "按次计费", "10 积分 / 次", "10积分/次"},
		{variation, "按次计费", "32 积分 / 次", "32积分/次"},
		{explicit, "按次计费", "3 积分 / 次", "3积分/次"},
		{conditional, "动态计费", "动态计费", "动态计费"},
		{perImage, "动态计费", "动态计费", "动态计费"},
	} {
		t.Run(test.model, func(t *testing.T) {
			item, found := items[test.model]
			require.True(t, found)
			require.True(t, item.Available, item.UnavailableReason)
			require.Equal(t, "openai-images", item.Contract)
			require.NotNil(t, item.PricingSummary)
			assert.Equal(t, test.mode, item.PricingSummary.BillingMode)
			assert.Equal(t, test.headline, item.PricingSummary.Headline)
			assert.Equal(t, test.compact, item.PricingSummary.Compact)
		})
	}
	assert.Zero(t, transport.requests.Load())
}

func TestSummarizeTaskExprClipAndSurcharge(t *testing.T) {
	schema := map[string]jsplugin.UsageFieldSchema{
		"resolution":        {Enum: []string{"480p", "720p", "1080p"}},
		"requests":          {Type: "number", Unit: "count"},
		"video_ref_seconds": {Type: "number", Unit: "second"},
	}
	expr := `u("resolution") == "480p" ? tier("480p", u("requests") * 3.5 + u("video_ref_seconds") * 0.13) : u("resolution") == "720p" ? tier("720p", u("requests") * 6.8 + u("video_ref_seconds") * 0.2) : tier("1080p", u("requests") * 12 + u("video_ref_seconds") * 0.31)`
	s := summarizeTaskExpr(expr, schema, 1.0, "全模态视频")
	require.NotNil(t, s)
	assert.Equal(t, "任务按条计费", s.BillingMode)
	assert.Equal(t, "350 – 1200 积分 / 条", s.Headline)
	assert.Equal(t, "350–1200积分/条", s.Compact)
	assert.Equal(t, "全模态视频", s.Note)
	require.Len(t, s.Tiers, 4)
	assert.Equal(t, canvasPricingTier{Label: "480p 一口价", Price: "350 积分 / 条"}, s.Tiers[0])
	assert.Equal(t, canvasPricingTier{Label: "1080p 一口价", Price: "1200 积分 / 条"}, s.Tiers[2])
	assert.Equal(t, canvasPricingTier{Label: "参考视频附加", Price: "+13 – 31 积分 / 秒"}, s.Tiers[3])
}

func TestSummarizeTaskExprSkipsZeroDisabledTiers(t *testing.T) {
	schema := map[string]jsplugin.UsageFieldSchema{
		"video_resolution": {Enum: []string{"480p", "720p", "1080p"}},
		"count":            {Type: "number", Unit: "count"},
		"seconds":          {Type: "number", Unit: "second"},
	}
	expr := `u("video_resolution") == "480p" ? tier("480p", u("count") * 0) : u("video_resolution") == "720p" ? tier("720p", u("count") * 6.8) : tier("1080p", u("count") * 0)`
	s := summarizeTaskExpr(expr, schema, 1.0, "")
	require.NotNil(t, s)
	assert.Equal(t, "680 积分 / 条", s.Headline)
	assert.Equal(t, "680积分/条", s.Compact)
	require.Len(t, s.Tiers, 1)
	assert.Equal(t, canvasPricingTier{Label: "720p 一口价", Price: "680 积分 / 条"}, s.Tiers[0])
}

func TestSummarizeTokenOrFixedExpr(t *testing.T) {
	fixedSummary := summarizeTokenOrFixedExpr(`tier("base", fixed(5))`, "image", 0.02, "生图模型")
	require.NotNil(t, fixedSummary)
	assert.Equal(t, "按次计费", fixedSummary.BillingMode)
	assert.Equal(t, "10 积分 / 张", fixedSummary.Headline)
	assert.Equal(t, "10积分/张", fixedSummary.Compact)

	twoCredits := summarizeTokenOrFixedExpr(`tier("base", fixed(1))`, "image", 0.02, "生图模型")
	require.NotNil(t, twoCredits)
	assert.Equal(t, "2 积分 / 张", twoCredits.Headline)
	assert.Equal(t, "2积分/张", twoCredits.Compact)

	subCredit := summarizeTokenOrFixedExpr(`tier("base", fixed(1))`, "image", 0.005, "生图模型")
	require.NotNil(t, subCredit)
	assert.Equal(t, "0.5 积分 / 张", subCredit.Headline)
	assert.Equal(t, "0.5积分/张", subCredit.Compact)

	tokenSummary := summarizeTokenOrFixedExpr(`tier("base", p * 4 + c * 20 + cr * 0.2)`, "text", 0.35, "对话模型")
	require.NotNil(t, tokenSummary)
	assert.Equal(t, "按量计费", tokenSummary.BillingMode)
	assert.Equal(t, "输入 140 积分 · 输出 700 积分 / 1M", tokenSummary.Headline)
	assert.Equal(t, "140积分/1M", tokenSummary.Compact)
	require.Len(t, tokenSummary.Tiers, 3)
	assert.Equal(t, canvasPricingTier{Label: "缓存读取 / 1M", Price: "7 积分"}, tokenSummary.Tiers[2])
}

func TestCanvasKlongImagePartnerPricingSummary(t *testing.T) {
	db := setupCanvasBridgeDB(t, "sqlite")
	transport := blockCanvasEstimateNetwork(t)
	const mjModel, b3Model = "midjourney-v8.2", "nano-banana-3"
	ch := canvasFixtureChannel(t, db, "vip", mjModel, b3Model)
	require.NoError(t, db.Model(ch).Updates(map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "setting": `{"task_plugin_key":"klong-image-partner"}`,
	}).Error)
	model.InitChannelCache()
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"default":{"vip":1}}`))
	operation_setting.USDExchangeRate = 1
	withTieredBillingConfig(t,
		map[string]string{mjModel: "tiered_expr", b3Model: "tiered_expr"},
		map[string]string{
			mjModel: `tier("request", u("requests") * 0.40)`,
			b3Model: `u("resolution_tier") == "1k" ? tier("1k", u("image_count") * 0.1) : tier("4k", u("image_count") * 0.5)`,
		},
	)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "vip")
		c.Next()
	})
	router.GET("/v1/canvas/catalog", GetCanvasCatalog)
	response := canvasBridgeRequest(t, router, http.MethodGet, "/v1/canvas/catalog", "", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var catalog struct {
		Models []canvasCatalogModel `json:"models"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &catalog))
	require.Len(t, catalog.Models, 2)
	items := make(map[string]canvasCatalogModel, 2)
	for _, item := range catalog.Models {
		items[item.ID] = item
	}

	mjItem := items[mjModel]
	require.True(t, mjItem.Available, mjItem.UnavailableReason)
	require.Equal(t, "openai-images", mjItem.Contract)
	require.NotNil(t, mjItem.PricingSummary)
	assert.Equal(t, "按次计费", mjItem.PricingSummary.BillingMode)
	assert.Equal(t, "40 积分 / 次", mjItem.PricingSummary.Headline)
	assert.Equal(t, "40积分/次", mjItem.PricingSummary.Compact)
	assert.Empty(t, mjItem.PricingSummary.Tiers)

	b3Item := items[b3Model]
	require.True(t, b3Item.Available, b3Item.UnavailableReason)
	require.NotNil(t, b3Item.PricingSummary)
	assert.Equal(t, "按张计费", b3Item.PricingSummary.BillingMode)
	assert.Equal(t, "10 – 50 积分 / 张", b3Item.PricingSummary.Headline)
	assert.Equal(t, "10–50积分/张", b3Item.PricingSummary.Compact)
	assert.Zero(t, transport.requests.Load())
}
