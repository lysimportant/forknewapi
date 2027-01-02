package plugins_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/common"
)

func TestChannelVideoPluginsAllowUpstreamDuration(t *testing.T) {
	cases := []struct {
		key         string
		model       string
		durationKey string
		resolution  string
		extraFields map[string]any
		skipMaxTest bool // plugins without a local upper bound delegate 3601 directly to host billing validation
	}{
		{key: "manju", model: "happywan", durationKey: "duration", resolution: "720p"},
		{key: "zhiyingai-video", model: "seedance-2.5-line2", durationKey: "duration", resolution: "720p"},
		{key: "klong-video-partner", model: "MiniMax-H3", durationKey: "seconds", resolution: "768p"},
		{key: "metaso-h3-video", model: "MiniMax-H3", durationKey: "seconds", resolution: "768p"},
		{key: "nskeven-video", model: "sd-2-E5", durationKey: "seconds", resolution: "720p"},
		{key: "pro666-video", model: "sd2.5-720p", durationKey: "duration", resolution: "720p"},
		{key: "globalstore", model: "sd_2.5_special", durationKey: "duration", resolution: "720p"},
		{key: "image2pro-video", model: "无限制-MAX-Video", durationKey: "duration", resolution: "720p"},
		{key: "yuanliu", model: "Yuan-Seedance-2.0-LJ", durationKey: "seconds", resolution: "720p"},
		{key: "moon", model: "seedance-2-5-official", durationKey: "duration", resolution: "720p"},
		{key: "ailingg-video", model: "Seedance 2.6", durationKey: "seconds", resolution: "720p"},
		{key: "grok-video", model: "grok-imagine-video-1.5", durationKey: "seconds", resolution: "720p", skipMaxTest: true},
		{key: "lingdong-video", model: "cvk-2.5-720", durationKey: "seconds", resolution: "720p"},
		{key: "megaviews-video", model: "seedance-2.5-m3", durationKey: "seconds", resolution: "720p"},
		{key: "minimax-h3-video", model: "minimax-h3", durationKey: "seconds", resolution: "768p", skipMaxTest: true},
		{key: "niuzhatian", model: "kling-45-reference-480p", durationKey: "duration", resolution: "480p"},
		{key: "seedance-video", model: "seedance-2.5-custom", durationKey: "duration", resolution: "720p"},
		{key: "v6k-video", model: "dola2.5", durationKey: "seconds", resolution: "720p"},
		{key: "xdfd22-video", model: "custom-video-v1", durationKey: "seconds", resolution: "720p"},
		{key: "xiaoxiao-video", model: "happy-wan-pro", durationKey: "seconds", resolution: "720p"},
	}

	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			plugin := loadTaskPluginByKey(t, tc.key)
			baseURL := "https://upstream.example"
			if plugin.Meta.BaseURL != "" {
				baseURL = plugin.Meta.BaseURL
			}

			for _, seconds := range []int{45, 60} {
				payload := map[string]any{
					"model":        tc.model,
					"prompt":       "A quiet snowfall over a courtyard",
					tc.durationKey: seconds,
					"resolution":   tc.resolution,
					"aspect_ratio": "16:9",
				}
				for k, v := range tc.extraFields {
					payload[k] = v
				}
				decodedRaw, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
					"operation":     "create",
					"model":         tc.model,
					"upstreamModel": tc.model,
					"baseUrl":       baseURL,
					"apiKey":        "fixture-key",
					"body":          map[string]any{"kind": "json", "value": payload},
				})
				require.NoError(t, err, "decodeRequest failed for %s at %ds", tc.key, seconds)

				encoded, err := common.Marshal(decodedRaw)
				require.NoError(t, err)
				var decoded map[string]any
				require.NoError(t, common.Unmarshal(encoded, &decoded))

				ctx := map[string]any{
					"model":         tc.model,
					"upstreamModel": tc.model,
					"baseUrl":       baseURL,
					"apiKey":        "fixture-key",
					"publicTaskId":  "task_dur_check",
					"action":        decoded["action"],
					"requestBody":   decoded["requestBody"],
					"usagePurpose":  "facts",
				}
				_, err = plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", ctx)
				require.NoError(t, err, "buildSubmitRequest failed for %s at %ds", tc.key, seconds)

				usageRaw, err := plugin.Engine.Call(t.Context(), "extractUsage", ctx)
				require.NoError(t, err, "extractUsage failed for %s at %ds", tc.key, seconds)
				usageJSON, err := common.Marshal(usageRaw)
				require.NoError(t, err)
				var usage map[string]any
				require.NoError(t, common.Unmarshal(usageJSON, &usage))
				if got, ok := usage["seconds"]; ok {
					assert.Equal(t, float64(seconds), got, "plugin=%s", tc.key)
				}
			}

			if tc.skipMaxTest {
				return
			}
			for _, invalid := range []int{0, 3601} {
				payload := map[string]any{
					"model":        tc.model,
					"prompt":       "A quiet snowfall over a courtyard",
					tc.durationKey: invalid,
					"resolution":   tc.resolution,
					"aspect_ratio": "16:9",
				}
				decodedRaw, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
					"operation":     "create",
					"model":         tc.model,
					"upstreamModel": tc.model,
					"baseUrl":       baseURL,
					"apiKey":        "fixture-key",
					"body":          map[string]any{"kind": "json", "value": payload},
				})
				if err == nil {
					encoded, mErr := common.Marshal(decodedRaw)
					require.NoError(t, mErr)
					var decoded map[string]any
					require.NoError(t, common.Unmarshal(encoded, &decoded))
					ctx := map[string]any{
						"model":         tc.model,
						"upstreamModel": tc.model,
						"baseUrl":       baseURL,
						"apiKey":        "fixture-key",
						"publicTaskId":  "task_dur_invalid",
						"action":        decoded["action"],
						"requestBody":   decoded["requestBody"],
						"usagePurpose":  "facts",
					}
					_, err = plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", ctx)
					if err == nil {
						_, err = plugin.Engine.Call(t.Context(), "extractUsage", ctx)
					}
				}
				require.Error(t, err, "plugin=%s should reject %ds", tc.key, invalid)
			}
		})
	}
}
