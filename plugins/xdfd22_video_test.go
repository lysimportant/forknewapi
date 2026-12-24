package plugins_test

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const xdfd22BaseURL = "https://xdfd22.top"

func loadXDFD22VideoPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("xdfd22-video")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "xdfd22-video"})
	require.NoError(t, err)
	return plugin
}

func xdfd22CallObject(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) map[string]any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), name, args...)
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, common.Unmarshal(encoded, &out))
	return out
}

func TestXDFD22VideoPluginUnifiedSchemaAndBilling(t *testing.T) {
	plugin := loadXDFD22VideoPlugin(t)
	assert.Equal(t, "1.2.0", plugin.Meta.Version)
	assert.Equal(t, []string{"xdfd22.top:443", "video.xdfd22.top:443"}, plugin.Meta.AllowedHosts)
	assert.NoError(t, jsplugin.ValidateRequestURL(
		"https://video.xdfd22.top/v1/tasks/task_vq_1/artifacts/video/content?ticket=abc",
		xdfd22BaseURL,
		plugin.Meta.AllowedHosts,
	))
	assert.Equal(t, "channel", plugin.Meta.ModelRouting)
	assert.Equal(t, "Video generation unit price", plugin.Meta.UsageSchema["count"].Description["en"])
	assert.Equal(t, "视频生成单价", plugin.Meta.UsageSchema["seconds"].Description["zh"])
	assert.Equal(t, "条", plugin.Meta.UsageSchema["count"].UnitLabel["zh"])
	assert.Equal(t, []string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"}, plugin.Meta.UsageSchema["resolution"].Enum)
	assert.Equal(t, "Input image unit price", plugin.Meta.UsageSchema["input_images"].Description["en"])
	assert.Equal(t, "Input video unit price", plugin.Meta.UsageSchema["input_videos"].Description["en"])
	assert.Equal(t, "second", plugin.Meta.UsageSchema["input_video_seconds"].Unit)
	assert.Equal(t, "Input audio unit price", plugin.Meta.UsageSchema["input_audios"].Description["en"])
	_, hasLegacyResolution := plugin.Meta.UsageSchema["video_resolution"]
	assert.False(t, hasLegacyResolution)

	require.Len(t, plugin.Meta.UsageExamples, 7)
	for _, example := range plugin.Meta.UsageExamples {
		assert.Len(t, example.Facts, len(plugin.Meta.UsageSchema))
	}

	submit := xdfd22CallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"model":        "LL- 2.5 满参（满血）",
		"upstreamModel": "LL- 2.5 满参（满血）",
		"baseUrl":      xdfd22BaseURL,
		"apiKey":       "fixture-only",
		"publicTaskId": "pub-xdfd-1",
		"requestBody": map[string]any{
			"model":      "LL- 2.5 满参（满血）",
			"prompt":     "a cinematic shot",
			"resolution": "2k",
			"seconds":    10,
			"images":     []string{"https://cdn.example/1.png", "https://cdn.example/2.png"},
		},
	})
	body := submit["body"].(map[string]any)
	assert.Equal(t, "2k", body["resolution"])

	usage := xdfd22CallObject(t, plugin, "extractUsage", map[string]any{
		"model":        "LL- 2.5 满参（满血）",
		"upstreamModel": "LL- 2.5 满参（满血）",
		"requestBody": map[string]any{
			"model":      "LL- 2.5 满参（满血）",
			"prompt":     "a cinematic shot",
			"resolution": "2k",
			"seconds":    10,
			"images":     []string{"https://cdn.example/1.png", "https://cdn.example/2.png"},
		},
	})
	assert.Equal(t, float64(1), usage["count"])
	assert.Equal(t, float64(10), usage["seconds"])
	assert.Equal(t, "2K", usage["resolution"])
	assert.Equal(t, float64(2), usage["input_images"])
	assert.Equal(t, float64(0), usage["input_videos"])
	assert.Equal(t, float64(0), usage["input_audios"])
	assert.Equal(t, float64(0), usage["input_video_seconds"])
}

func TestXDFD22VideoLatestCatalogModelsAndReferences(t *testing.T) {
	plugin := loadXDFD22VideoPlugin(t)

	// SD2.5-yz uses aspect_ratio and accepts Canvas metadata.content or native mixed references.
	decodedYZ, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"model":         "SD2.5-yz",
		"upstreamModel": "SD2.5-yz",
		"body": map[string]any{
			"kind": "json",
			"value": map[string]any{
				"model":      "SD2.5-yz",
				"prompt":     "ocean breeze",
				"seconds":    10,
				"resolution": "480p",
				"ratio":      "adaptive",
				"metadata": map[string]any{
					"content": []any{
						map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/a.png"}, "role": "reference_image"},
						map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example/v.mp4"}, "role": "reference_video"},
						map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": "https://cdn.example/a.mp3"}, "role": "reference_audio"},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	encodedYZ, err := common.Marshal(decodedYZ)
	require.NoError(t, err)
	var intentYZ map[string]any
	require.NoError(t, common.Unmarshal(encodedYZ, &intentYZ))
	assert.Equal(t, "reference_to_video", intentYZ["action"])

	submitYZ := xdfd22CallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"model":         "SD2.5-yz",
		"upstreamModel": "SD2.5-yz",
		"baseUrl":       xdfd22BaseURL,
		"apiKey":        "fixture-only",
		"publicTaskId":  "pub-xdfd-yz",
		"requestBody":   intentYZ["requestBody"],
	})
	bodyYZ := submitYZ["body"].(map[string]any)
	assert.Equal(t, "16:9", bodyYZ["aspect_ratio"])
	assert.NotContains(t, bodyYZ, "ratio")
	assert.Equal(t, []any{"https://cdn.example/a.png"}, bodyYZ["images"])
	assert.Equal(t, []any{"https://cdn.example/v.mp4"}, bodyYZ["videos"])
	assert.Equal(t, []any{"https://cdn.example/a.mp3"}, bodyYZ["audios"])

	// Native ordered references format on SD2.5-yz.
	submitMixed := xdfd22CallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"model":         "SD2.5-yz",
		"upstreamModel": "SD2.5-yz",
		"baseUrl":       xdfd22BaseURL,
		"apiKey":        "fixture-only",
		"publicTaskId":  "pub-xdfd-yz-mixed",
		"requestBody": map[string]any{
			"model":  "SD2.5-yz",
			"prompt": "follow @视频1 and @图片1",
			"references": []any{
				map[string]any{"type": "video", "source": "https://cdn.example/v.mp4"},
				map[string]any{"type": "image", "source": "https://cdn.example/a.png"},
				map[string]any{"type": "audio", "source": "https://cdn.example/a.mp3"},
			},
		},
	})
	mixedBody := submitMixed["body"].(map[string]any)
	assert.Len(t, mixedBody["references"], 3)
	assert.NotContains(t, mixedBody, "images")
	mixedUsage := xdfd22CallObject(t, plugin, "extractUsage", map[string]any{
		"model":         "SD2.5-yz",
		"upstreamModel": "SD2.5-yz",
		"requestBody": map[string]any{
			"model":  "SD2.5-yz",
			"prompt": "follow @视频1 and @图片1",
			"references": []any{
				map[string]any{"type": "video", "source": "https://cdn.example/v.mp4"},
				map[string]any{"type": "image", "source": "https://cdn.example/a.png"},
				map[string]any{"type": "audio", "source": "https://cdn.example/a.mp3"},
			},
		},
	})
	assert.Equal(t, float64(1), mixedUsage["input_images"])
	assert.Equal(t, float64(1), mixedUsage["input_videos"])
	assert.Equal(t, float64(1), mixedUsage["input_audios"])

	// LL- 2.5 满参（满血） uses aspect_ratio and LG-sd2.5-LL-EC supports 1080p.
	llSubmit := xdfd22CallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"model":         "LL- 2.5 满参（满血）",
		"upstreamModel": "LL- 2.5 满参（满血）",
		"baseUrl":       xdfd22BaseURL,
		"apiKey":        "fixture-only",
		"publicTaskId":  "pub-xdfd-ll",
		"requestBody":   map[string]any{"model": "LL- 2.5 满参（满血）", "prompt": "cinematic", "ratio": "9:16", "resolution": "4k"},
	})
	assert.Equal(t, "9:16", llSubmit["body"].(map[string]any)["aspect_ratio"])

	lgUsage := xdfd22CallObject(t, plugin, "extractUsage", map[string]any{
		"model":         "LG-sd2.5-LL-EC",
		"upstreamModel": "LG-sd2.5-LL-EC",
		"requestBody":   map[string]any{"model": "LG-sd2.5-LL-EC", "prompt": "cinematic", "resolution": "1080p"},
	})
	assert.Equal(t, "1080P", lgUsage["resolution"])
}

func TestXDFD22VideoQueryFallsBackToVideosEndpointOnTaskVQ404(t *testing.T) {
	plugin := loadXDFD22VideoPlugin(t)
	queryCtx := map[string]any{
		"taskId":  "task_vq_3066b20237bd8dbdb01d7936375d2495",
		"baseUrl": xdfd22BaseURL,
		"apiKey":  "fixture-only",
	}

	// When /v1/tasks/{id} returns 404, task_vq_* falls back to /v1/videos/{id}.
	notFoundCtx := jsplugin.WithFetcher(t.Context(), func(_ context.Context, req jsplugin.FetchRequest) (jsplugin.FetchResponse, error) {
		assert.Equal(t, xdfd22BaseURL+"/v1/tasks/task_vq_3066b20237bd8dbdb01d7936375d2495", req.URL)
		return jsplugin.FetchResponse{Status: 404, Body: []byte(`{"error":{"message":"Task not found"}}`)}, nil
	})
	fallbackReq, err := plugin.CallRequestDescriptor(notFoundCtx, "buildQueryRequest", queryCtx)
	require.NoError(t, err)
	assert.Equal(t, xdfd22BaseURL+"/v1/videos/task_vq_3066b20237bd8dbdb01d7936375d2495", fallbackReq.URL)

	// When /v1/tasks/{id} returns 200, keep polling /v1/tasks/{id}.
	okCtx := jsplugin.WithFetcher(t.Context(), func(_ context.Context, req jsplugin.FetchRequest) (jsplugin.FetchResponse, error) {
		return jsplugin.FetchResponse{Status: 200, Body: []byte(`{"status":"IN_PROGRESS"}`)}, nil
	})
	normalReq, err := plugin.CallRequestDescriptor(okCtx, "buildQueryRequest", queryCtx)
	require.NoError(t, err)
	assert.Equal(t, xdfd22BaseURL+"/v1/tasks/task_vq_3066b20237bd8dbdb01d7936375d2495", normalReq.URL)

	// Verify /v1/videos/{id} failure body parses cleanly into FAILURE with exact reason.
	parsed := xdfd22CallObject(t, plugin, "parseTaskResult", queryCtx, map[string]any{
		"id":      "task_vq_3066b20237bd8dbdb01d7936375d2495",
		"object":  "video",
		"model":   "LG-sd2.0-fast-EC",
		"status":  "failed",
		"progress": 0,
		"error": map[string]any{
			"code":    "reference_media_unavailable",
			"message": "Could not read one or more reference media files",
		},
	})
	assert.Equal(t, "FAILURE", parsed["status"])
	assert.Equal(t, "Could not read one or more reference media files", parsed["reason"])
}
