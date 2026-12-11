package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
