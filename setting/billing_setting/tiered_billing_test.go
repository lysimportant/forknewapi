package billing_setting

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMidjourneyInheritedFixedTaskBilling(t *testing.T) {
	const plugin = "midjourney-image"
	schema := map[string]jsplugin.UsageFieldSchema{"image_count": {Type: "number", Unit: "count"}}
	for _, tc := range []struct {
		name       string
		expression string
		tier       string
		amount     float64
	}{
		{"decimal", `tier("request", fixed(0.012345))`, "request", 0.012345},
		{"zero", `tier("request", fixed(0))`, "request", 0},
		{"version and exponent", `v1:tier( "request", fixed(1.25e-3) )`, "request", 0.00125},
		{"large whole price", `tier("request", fixed(1e19))`, "request", 1e19},
		{"base tier", `tier("base", fixed(0.5))`, "base", 0.5},
		{"single quoted default tier", `tier('default', fixed(1.6))`, "default", 1.6},
		{"cjk tier", `tier("基础", fixed(0.05))`, "基础", 0.05},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expression := NormalizeInheritedTaskBillingExpr(plugin, tc.expression)
			require.True(t, TaskExprCompatible(expression, schema))
			require.NoError(t, SmokeTestTaskExpr(expression, schema))
			cost, trace, err := billingexpr.RunExprWithRequest(expression, billingexpr.TokenParams{}, billingexpr.RequestInput{
				Usage: map[string]any{"image_count": float64(1)},
			})
			require.NoError(t, err)
			assert.Equal(t, tc.amount, cost)
			assert.Equal(t, tc.tier, trace.MatchedTier)
			assert.Nil(t, trace.FixedPrice)
			assert.Equal(t, tc.expression, NormalizeInheritedTaskBillingExpr("alibaba", tc.expression))
		})
	}

	t.Run("other expression shapes remain untouched", func(t *testing.T) {
		for _, expression := range []string{
			`tier("request", fixed(-1))`,
			`tier("request", fixed(1e303))`,
			`tier("request", fixed("0.01"))`,
			`tier("request", fixed(0.01 + 0.02))`,
			`tier("request", fixed(0.01)`,
			`tier("request", fixed(0.01)) * image_count`,
			`len > 10 ? tier("request", fixed(0.01)) : tier("base", p * 2)`,
			`tier("", fixed(0.01))`,
			`tier("base", u("image_count") * 0.01)`,
		} {
			assert.Equal(t, expression, NormalizeInheritedTaskBillingExpr(plugin, expression))
		}
	})
}

func TestResolveMidjourneyTaskBillingExprPrecedence(t *testing.T) {
	const plugin, client, mapped = "midjourney-image", "mj-price-alias", "mj-price-target"
	const clientPrice, mappedPrice = `tier("request", fixed(0.012))`, `tier("request", fixed(0.034))`
	const clientTaskPrice, mappedTaskPrice = `tier("request", u("image_count") * 0.012)`, `tier("request", u("image_count") * 0.034)`
	const clientOverride, mappedOverride = `tier("override", u("image_count") * 0.05)`, `tier("request", fixed(0.06))`
	previous := billingSetting
	t.Cleanup(func() { billingSetting = previous })
	billingSetting = BillingSetting{
		BillingMode:       map[string]string{mapped: BillingModeTieredExpr},
		BillingExpr:       map[string]string{client: clientPrice, mapped: mappedPrice},
		PluginBillingExpr: make(map[string]string),
	}

	expression, overridden, ok := ResolveTaskBillingExpr(plugin, client, mapped)
	require.True(t, ok)
	assert.False(t, overridden)
	assert.Equal(t, mappedTaskPrice, expression)
	expression, _, ok = ResolveTaskBillingExpr("alibaba", client, mapped)
	require.True(t, ok)
	assert.Equal(t, mappedPrice, expression)

	billingSetting.BillingMode[client] = BillingModeTieredExpr
	expression, overridden, ok = ResolveTaskBillingExpr(plugin, client, mapped)
	require.True(t, ok)
	assert.False(t, overridden)
	assert.Equal(t, clientTaskPrice, expression)

	billingSetting.PluginBillingExpr[PluginBillingExprKey(plugin, mapped)] = mappedOverride
	expression, overridden, ok = ResolveTaskBillingExpr(plugin, client, mapped)
	require.True(t, ok)
	assert.True(t, overridden)
	assert.Equal(t, mappedOverride, expression)
	assert.False(t, TaskExprCompatible(expression, nil))

	billingSetting.PluginBillingExpr[PluginBillingExprKey(plugin, client)] = clientOverride
	expression, overridden, ok = ResolveTaskBillingExpr(plugin, client, mapped)
	require.True(t, ok)
	assert.True(t, overridden)
	assert.Equal(t, clientOverride, expression)
	assert.Equal(t, clientPrice, GetBillingExprCopy()[client])
	assert.Equal(t, mappedPrice, GetBillingExprCopy()[mapped])
}

func TestSmokeTestTaskExprValidatesDeclaredUsageVectors(t *testing.T) {
	videoSchema := map[string]jsplugin.UsageFieldSchema{
		"seconds": {Type: "number", Unit: "second"},
		"mode":    {Enum: []string{"std", "pro"}},
		"quality": {Enum: []string{"sd", "hd"}},
	}

	tests := []struct {
		name          string
		schema        map[string]jsplugin.UsageFieldSchema
		expression    string
		expectedError string
	}{
		{
			name:          "fixed prices are not task usage prices",
			schema:        videoSchema,
			expression:    `true ? tier("normal", u("seconds") * 0.4) : tier("fixed", fixed(0.01))`,
			expectedError: "fixed pricing is not supported for task usage expressions",
		},
		{
			// Tasks have no token counts: the expression would bill 0.
			name:          "token counts are not task usage prices",
			schema:        videoSchema,
			expression:    `tier("base", u("seconds") * 0.4 + (len > 1000 ? c * 8 : 0))`,
			expectedError: "task usage expressions cannot read chat request quantities",
		},
		{
			// image_count is the chat request's image count: a task would read 1.
			name:          "image count is not a task usage price",
			schema:        map[string]jsplugin.UsageFieldSchema{"image_count": {Type: "number", Unit: "count"}},
			expression:    `tier("images", image_count * 0.04)`,
			expectedError: "task usage expressions cannot read chat request quantities",
		},
		{
			name:       "task image counts come from usage facts",
			schema:     map[string]jsplugin.UsageFieldSchema{"image_count": {Type: "number", Unit: "count"}},
			expression: `tier("images", u("image_count") * 0.04)`,
		},
		{
			name:       "declared numeric and enum facts",
			schema:     videoSchema,
			expression: `u("mode") == "pro" ? tier("pro", u("seconds") * 0.8) : tier("std", u("seconds") * 0.4)`,
		},
		{
			name:          "undeclared literal key",
			schema:        videoSchema,
			expression:    `tier("base", u("clips") * 0.1)`,
			expectedError: `usage key "clips" is not declared`,
		},
		{
			name:          "negative duration boundary",
			schema:        videoSchema,
			expression:    fmt.Sprintf(`u("seconds") == %d ? -1 : 0`, relaycommon.MaxTaskDurationSeconds),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative count boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"clips": {Type: "number", Unit: "count"}},
			expression:    fmt.Sprintf(`u("clips") == %d ? -1 : 0`, dto.MaxImageN),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative token boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"tokens": {Type: "number", Unit: "token"}},
			expression:    fmt.Sprintf(`u("tokens") == %d ? -1 : 0`, common.MaxQuota),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative credit boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"units": {Type: "number", Unit: "credit"}},
			expression:    fmt.Sprintf(`u("units") == %d ? -1 : 0`, common.MaxQuota),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative enum combination",
			schema:        videoSchema,
			expression:    `u("mode") == "pro" && u("quality") == "hd" ? -1 : 0`,
			expectedError: "result must be finite and non-negative",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			err := SmokeTestTaskExpr(testCase.expression, testCase.schema)
			if testCase.expectedError == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, testCase.expectedError)
		})
	}
}

func TestSmokeTestTaskExprCapsOversizedEnumProductsAtLastCombination(t *testing.T) {
	schema := make(map[string]jsplugin.UsageFieldSchema, 7)
	condition := ""
	for index := range 7 {
		schema[fmt.Sprintf("enum_%d", index)] = jsplugin.UsageFieldSchema{Enum: []string{"first", "middle", "last"}}
		if condition != "" {
			condition += " && "
		}
		condition += fmt.Sprintf(`u("enum_%d") == "last"`, index)
	}

	err := SmokeTestTaskExpr(condition+" ? -1 : 0", schema)
	require.ErrorContains(t, err, "result must be finite and non-negative")
}

func TestSmokeTestExprRejectsTaskUsageWithoutSchema(t *testing.T) {
	err := SmokeTestExpr(`u("mode") == "std" ? 1 : 2`)
	require.Error(t, err)
	assert.ErrorContains(t, err, "mode")
	assert.ErrorContains(t, err, "no task plugin usage schema")

	require.NoError(t, SmokeTestExpr(`tier("base", p * 2 + c * 8)`))
}

func TestNormalizeLegacyVideoTaskExprCompatibility(t *testing.T) {
	unifiedSchema := map[string]jsplugin.UsageFieldSchema{
		"count":               {Type: "number", Unit: "count"},
		"seconds":             {Type: "number", Unit: "second"},
		"resolution":          {Enum: []string{"480P", "720P", "768P", "1080P", "2K", "4K"}},
		"input_images":        {Type: "number", Unit: "count"},
		"input_videos":        {Type: "number", Unit: "count"},
		"input_video_seconds": {Type: "number", Unit: "second"},
		"input_audios":        {Type: "number", Unit: "count"},
	}

	legacy := `u("video_resolution") == "480p" ? tier("480p", u("seconds") * 0.01) : u("size") == "2k" ? tier("2k", u("seconds") * 0.04) : tier("other", u("video_count") * 0.2 + u("image_input_count") * 0.05 + u("video_input_count") * 0.1 + (u("video_input") == "video" ? 0.3 : 0))`
	normalized := NormalizeLegacyVideoTaskExpr(legacy, unifiedSchema)
	assert.Contains(t, normalized, `u("resolution") == "480P"`)
	assert.Contains(t, normalized, `u("resolution") == "2K"`)
	assert.Contains(t, normalized, `u("count") * 0.2`)
	assert.Contains(t, normalized, `u("input_images") * 0.05`)
	assert.Contains(t, normalized, `u("input_videos") * 0.1`)
	assert.Contains(t, normalized, `u("input_videos") > 0`)
	assert.True(t, TaskExprCompatible(legacy, unifiedSchema))
	require.NoError(t, SmokeTestTaskExpr(legacy, unifiedSchema))

	unspecified := `u("resolution") == "unspecified" ? tier("default", u("seconds") * 0.1) : tier("4k", u("seconds") * 0.4)`
	assert.Equal(t, `u("resolution") == "720P" ? tier("default", u("seconds") * 0.1) : tier("4k", u("seconds") * 0.4)`, NormalizeLegacyVideoTaskExpr(unspecified, unifiedSchema))

	// Legacy xdfd22-video & klong-video-partner saved expressions also upgrade transparently.
	xdfdLegacy := `u("video_resolution") == "480p" ? tier("480p", u("count") * 0) : u("video_resolution") == "720p" ? tier("720p", u("count") * 5.5) : tier("4k", u("count") * 10)`
	xdfdNorm := NormalizeLegacyVideoTaskExpr(xdfdLegacy, unifiedSchema)
	assert.Contains(t, xdfdNorm, `u("resolution") == "480P"`)
	assert.Contains(t, xdfdNorm, `u("resolution") == "720P"`)
	assert.True(t, TaskExprCompatible(xdfdLegacy, unifiedSchema))
	require.NoError(t, SmokeTestTaskExpr(xdfdLegacy, unifiedSchema))

	klongLegacy := `u("resolution") == "480p" ? tier("480p", u("requests") * 3.5 + u("video_ref_seconds") * 0.13) : u("resolution") == "1088p" ? tier("1080p", u("requests") * 12 + u("video_ref_seconds") * 0.31) : tier("2k", u("resolution") == "1440p" ? u("seconds") * 0.5 : u("seconds") * 0.2)`
	klongNorm := NormalizeLegacyVideoTaskExpr(klongLegacy, unifiedSchema)
	assert.Contains(t, klongNorm, `u("count") * 3.5`)
	assert.Contains(t, klongNorm, `u("input_video_seconds") * 0.13`)
	assert.Contains(t, klongNorm, `u("resolution") == "1080P"`)
	assert.Contains(t, klongNorm, `u("resolution") == "2K"`)
	assert.True(t, TaskExprCompatible(klongLegacy, unifiedSchema))
	require.NoError(t, SmokeTestTaskExpr(klongLegacy, unifiedSchema))

	// Unconvertible removed keys remain incompatible rather than being silently faked.
	assert.False(t, TaskExprCompatible(`tier("base", u("tokens") * 0.001)`, unifiedSchema))
	assert.False(t, TaskExprCompatible(`u("mode") == "text" ? tier("t", u("seconds") * 0.1) : tier("r", u("seconds") * 0.2)`, unifiedSchema))

	// Non-unified schemas (such as official plugins or image-only profiles) are untouched.
	officialSchema := map[string]jsplugin.UsageFieldSchema{
		"seconds":    {Type: "number", Unit: "second"},
		"resolution": {Enum: []string{"480p", "720p", "1080p"}},
	}
	assert.Equal(t, `u("resolution") == "480p" ? 1 : 2`, NormalizeLegacyVideoTaskExpr(`u("resolution") == "480p" ? 1 : 2`, officialSchema))
}

func TestUnifiedVideoFreeAllowanceAndRules(t *testing.T) {
	unifiedSchema := map[string]jsplugin.UsageFieldSchema{
		"count":               {Type: "number", Unit: "count"},
		"seconds":             {Type: "number", Unit: "second"},
		"resolution":          {Enum: []string{"480P", "720P", "768P", "1080P", "2K", "4K"}},
		"input_images":        {Type: "number", Unit: "count"},
		"input_videos":        {Type: "number", Unit: "count"},
		"input_video_seconds": {Type: "number", Unit: "second"},
		"input_audios":        {Type: "number", Unit: "count"},
	}

	exprStr := `(u("resolution") == "480P" ? tier("480P", max(u("input_images") - 5, 0) * 0.02 + u("input_video_seconds") * 0.023 + u("seconds") * 0.1) : tier("1080P", max(u("input_images") - 5, 0) * 0.02 + u("input_video_seconds") * 0.055 + u("seconds") * 0.2)) * (u("seconds") > 15 ? 2 : 1) * (param("fast_mode") == true ? 2 : 1)`

	assert.True(t, TaskExprCompatible(exprStr, unifiedSchema))
	require.NoError(t, SmokeTestTaskExpr(exprStr, unifiedSchema))

	// 3 images (<= 5 free): only seconds charged (10 * 0.1 = 1.0)
	cost1, _, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
		Usage: map[string]any{
			"resolution":          "480P",
			"seconds":             10,
			"input_images":        3,
			"input_video_seconds": 0,
		},
	})
	require.NoError(t, err)
	assert.InDelta(t, 1.0, cost1, 1e-9)

	// 5 images (== 5 free): still 0 image surcharge
	cost2, _, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
		Usage: map[string]any{
			"resolution":          "480P",
			"seconds":             10,
			"input_images":        5,
			"input_video_seconds": 0,
		},
	})
	require.NoError(t, err)
	assert.InDelta(t, 1.0, cost2, 1e-9)

	// 7 images (2 billable * 0.02 = 0.04) + 10s * 0.1 = 1.04
	cost3, _, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
		Usage: map[string]any{
			"resolution":          "480P",
			"seconds":             10,
			"input_images":        7,
			"input_video_seconds": 0,
		},
	})
	require.NoError(t, err)
	assert.InDelta(t, 1.04, cost3, 1e-9)

	// 1080P, 20s (>15s => x2), 7 images ((7-5)*0.02=0.04), fast_mode=true (x2)
	// Base: 0.04 + 20 * 0.2 = 4.04; * 2 * 2 = 16.16
	cost4, _, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{
		Usage: map[string]any{
			"resolution":          "1080P",
			"seconds":             20,
			"input_images":        7,
			"input_video_seconds": 0,
		},
		Body: []byte(`{"fast_mode": true}`),
	})
	require.NoError(t, err)
	assert.InDelta(t, 16.16, cost4, 1e-9)
}
