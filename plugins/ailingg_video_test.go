package plugins_test

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadAilinggVideoPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("ailingg-video")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: "ailingg-video"})
	require.NoError(t, err)
	return plugin
}

func TestAilinggVideoManifestAndUnifiedBillingSchema(t *testing.T) {
	plugin := loadAilinggVideoPlugin(t)
	meta := plugin.Meta

	assert.Equal(t, "ailingg-video", meta.Key)
	assert.Equal(t, "https://ailingg.store/api/v1", meta.BaseURL)
	assert.Equal(t, []string{"ailingg.store:443", "oss.allaiin.store:443"}, meta.AllowedHosts)
	assert.Equal(t, []string{"vendor", "new_api"}, meta.Upstreams)
	assert.Equal(t, "channel", meta.ModelRouting)
	assert.Empty(t, meta.Models)
	require.NotNil(t, meta.ModelDiscovery)
	assert.Equal(t, "ailingg", meta.ModelDiscovery.Protocol)
	assert.Equal(t, "/api/v1/models", meta.ModelDiscovery.Path)
	assert.Empty(t, meta.ModelDiscovery.ModelTypes)

	expectedKeys := []string{
		"count",
		"seconds",
		"resolution",
		"input_images",
		"input_videos",
		"input_audios",
		"input_video_seconds",
	}
	assert.Len(t, meta.UsageSchema, len(expectedKeys))
	for _, key := range expectedKeys {
		assert.Contains(t, meta.UsageSchema, key)
	}
	assert.Equal(t,
		[]string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"},
		meta.UsageSchema["resolution"].Enum,
	)
	assert.GreaterOrEqual(t, len(meta.UsageExamples), 7)

	binding, claimed := jsplugin.DefaultRegistry.Generation().LookupPluginEndpoint(http.MethodPost, "/v1/videos", "ailingg-video")
	require.True(t, claimed)
	assert.Equal(t, "ailingg-video", binding.Plugin.Meta.Key)
}

func TestAilinggVideoRequestConversionAndBilling(t *testing.T) {
	plugin := loadAilinggVideoPlugin(t)

	t.Run("text-to-video numeric model_id and pixel size inference", func(t *testing.T) {
		ctx := map[string]any{
			"baseUrl":       "https://ailingg.store/api/v1",
			"apiKey":        "ak_test_key",
			"model":         "108",
			"upstreamModel": "108",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model":   "108",
					"prompt":  "海边日落延时摄影",
					"seconds": 6,
					"size":    "1280x720",
				},
			},
		}
		decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, ctx)
		require.NoError(t, err)
		intent := decoded.(map[string]any)
		assert.Equal(t, "text_to_video", intent["action"])

		ctx["requestBody"] = intent["requestBody"]
		submit, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
		require.NoError(t, err)
		req := submit.(map[string]any)
		assert.Equal(t, "https://ailingg.store/api/v1/video/generations", req["url"])
		assert.Equal(t, http.MethodPost, req["method"])
		assert.Equal(t, true, req["noRetry"])
		body := req["body"].(map[string]any)
		assert.Equal(t, int64(108), body["model_id"])
		_, hasModel := body["model"]
		assert.False(t, hasModel)
		assert.Equal(t, "16:9", body["size"])
		assert.Equal(t, "720P", body["resolution"])
		assert.Equal(t, int64(6), body["seconds"])

		usage, err := plugin.Engine.Call(t.Context(), "extractUsage", ctx)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{
			"count":               int64(1),
			"seconds":             int64(6),
			"resolution":          "720P",
			"input_images":        int64(0),
			"input_videos":        int64(0),
			"input_audios":        int64(0),
			"input_video_seconds": int64(0),
		}, usage)
	})

	t.Run("generic input_reference maps to reference_image instead of frame_start", func(t *testing.T) {
		ctx := map[string]any{
			"baseUrl":       "https://ailingg.store",
			"apiKey":        "ak_test_key",
			"model":         "Seedance 2.6 特惠版",
			"upstreamModel": "Seedance 2.6 特惠版",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model":           "Seedance 2.6 特惠版",
					"prompt":          "人物微笑",
					"input_reference": "https://cdn.example.com/a.png",
					"seconds":         5,
					"ratio":           "9:16",
					"resolution":      "1080p",
				},
			},
		}
		decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, ctx)
		require.NoError(t, err)
		intent := decoded.(map[string]any)
		assert.Equal(t, "image_to_video", intent["action"])

		ctx["requestBody"] = intent["requestBody"]
		submit, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
		require.NoError(t, err)
		body := submit.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "Seedance 2.6 特惠版", body["model"])
		assert.Equal(t, "https://cdn.example.com/a.png", body["reference_image"])
		_, hasStart := body["frame_start"]
		assert.False(t, hasStart)
		assert.Equal(t, "9:16", body["size"])
		assert.Equal(t, "1080P", body["resolution"])
	})

	t.Run("explicit first and last frames map to frame_start/frame_end and are not billed as input_images", func(t *testing.T) {
		ctx := map[string]any{
			"baseUrl":       "https://ailingg.store/api",
			"apiKey":        "ak_test_key",
			"model":         "101",
			"upstreamModel": "101",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model":       "101",
					"prompt":      "首尾帧转场",
					"frame_start": "https://cdn.example.com/start.png",
					"frame_end":   "https://cdn.example.com/end.png",
					"seconds":     5,
					"draft_mode":  true,
					"resolution":  "1080P",
				},
			},
		}
		decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, ctx)
		require.NoError(t, err)
		intent := decoded.(map[string]any)
		ctx["requestBody"] = intent["requestBody"]
		submit, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
		require.NoError(t, err)
		body := submit.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "https://cdn.example.com/start.png", body["frame_start"])
		assert.Equal(t, "https://cdn.example.com/end.png", body["frame_end"])
		assert.Equal(t, true, body["draft_mode"])

		usage, err := plugin.Engine.Call(t.Context(), "extractUsage", ctx)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{
			"count":               int64(1),
			"seconds":             int64(5),
			"resolution":          "480P",
			"input_images":        int64(0),
			"input_videos":        int64(0),
			"input_audios":        int64(0),
			"input_video_seconds": int64(0),
		}, usage)
	})

	t.Run("canvas metadata.content omni-reference populates reference fields, strips metadata, and bills inputs", func(t *testing.T) {
		ctx := map[string]any{
			"baseUrl":       "https://ailingg.store/api/v1",
			"apiKey":        "ak_test_key",
			"model":         "Future-MiXeD-Video",
			"upstreamModel": "Future-MiXeD-Video",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model": "Future-MiXeD-Video",
					"metadata": map[string]any{
						"ratio":      "adaptive",
						"resolution": "720p",
						"seconds":    10,
						"content": []any{
							map[string]any{"type": "text", "text": "角色在雨夜奔跑"},
							map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]any{"url": "https://cdn.example.com/ff.png"}},
							map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://cdn.example.com/ref1.png"}},
							map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example.com/ref2.png"}},
							map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example.com/v1.mp4", "duration_seconds": 4.5}},
							map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": "https://cdn.example.com/a1.mp3"}},
						},
					},
				},
			},
		}
		decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, ctx)
		require.NoError(t, err)
		intent := decoded.(map[string]any)
		assert.Equal(t, "reference_to_video", intent["action"])

		ctx["requestBody"] = intent["requestBody"]
		submit, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
		require.NoError(t, err)
		body := submit.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "Future-MiXeD-Video", body["model"])
		assert.Equal(t, "角色在雨夜奔跑", body["prompt"])
		assert.Equal(t, "https://cdn.example.com/ff.png", body["frame_start"])
		assert.Equal(t, []any{"https://cdn.example.com/ref1.png", "https://cdn.example.com/ref2.png"}, body["reference_images"])
		assert.Equal(t, "https://cdn.example.com/v1.mp4", body["reference_video"])
		assert.Equal(t, "https://cdn.example.com/a1.mp3", body["reference_audio"])
		_, hasSize := body["size"]
		assert.False(t, hasSize, "adaptive ratio should omit size")
		_, hasMetadata := body["metadata"]
		assert.False(t, hasMetadata, "transport metadata must not leak upstream")

		usage, err := plugin.Engine.Call(t.Context(), "extractUsage", ctx)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{
			"count":               int64(1),
			"seconds":             int64(10),
			"resolution":          "720P",
			"input_images":        int64(2),
			"input_videos":        int64(1),
			"input_audios":        int64(1),
			"input_video_seconds": float64(4.5),
		}, usage)
	})

	t.Run("rejects audio-only reference and base64 data URL", func(t *testing.T) {
		audioOnlyCtx := map[string]any{
			"model": "108",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model":           "108",
					"prompt":          "纯音频参考",
					"reference_audio": "https://cdn.example.com/only.mp3",
				},
			},
		}
		_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, audioOnlyCtx)
		require.ErrorContains(t, err, "audio cannot be the only reference")

		base64Ctx := map[string]any{
			"model": "108",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model":           "108",
					"prompt":          "base64",
					"reference_image": "data:image/png;base64,iVBORw0KGgo=",
				},
			},
		}
		_, err = plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, base64Ctx)
		require.ErrorContains(t, err, "Base64")
	})

	t.Run("docs example fields generate_audio, seed and size resolution tier are accepted cleanly", func(t *testing.T) {
		ctx := map[string]any{
			"baseUrl":       "https://ailingg.store/api/v1",
			"apiKey":        "ak_test_key",
			"model":         "Seedance 2.6 特惠版",
			"upstreamModel": "Seedance 2.6 特惠版",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model":            "Seedance 2.6 特惠版",
					"prompt":           "@图1 中的角色参考 @视频1 的动作节奏，搭配 @音频1",
					"duration":         10,
					"size":             "1080p",
					"aspect_ratio":     "16:9",
					"generate_audio":   true,
					"seed":             42,
					"reference_images": []any{"https://cdn.example.com/c.png"},
					"reference_videos": []any{"https://cdn.example.com/v.mp4"},
					"reference_audios": []any{"https://cdn.example.com/a.mp3"},
				},
			},
		}
		decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, ctx)
		require.NoError(t, err)
		intent := decoded.(map[string]any)
		ctx["requestBody"] = intent["requestBody"]
		submit, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
		require.NoError(t, err)
		body := submit.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "1080P", body["resolution"])
		assert.Equal(t, "16:9", body["size"])
		assert.Equal(t, int64(10), body["seconds"])
		_, hasAudioToggle := body["generate_audio"]
		_, hasSeed := body["seed"]
		assert.False(t, hasAudioToggle)
		assert.False(t, hasSeed)

		conflictCtx := map[string]any{
			"model": "108",
			"body": map[string]any{
				"kind": "json",
				"value": map[string]any{
					"model":      "108",
					"prompt":     "conflict",
					"size":       "720p",
					"resolution": "1080p",
				},
			},
		}
		_, err = plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, conflictCtx)
		require.ErrorContains(t, err, "size conflicts with resolution")
	})
}

func TestAilinggVideoSubmitQueryStatusAndArtifacts(t *testing.T) {
	plugin := loadAilinggVideoPlugin(t)
	ctx := map[string]any{
		"baseUrl": "https://ailingg.store/api/v1",
		"apiKey":  "ak_super_secret",
		"model":   "108",
		"requestBody": map[string]any{
			"model":   "108",
			"prompt":  "测试视频",
			"seconds": 4,
		},
	}

	submitRes, err := plugin.Engine.Call(t.Context(), "parseSubmitResponse", ctx, map[string]any{
		"statusCode": 200,
		"body": map[string]any{
			"code":    200,
			"message": "操作成功",
			"data": map[string]any{
				"task_id": "T202604271430001234C001",
				"status":  0,
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "T202604271430001234C001", submitRes.(map[string]any)["taskId"])

	_, err = plugin.Engine.Call(t.Context(), "parseSubmitResponse", ctx, map[string]any{
		"statusCode": 200,
		"body": map[string]any{
			"code":    400,
			"message": "不支持 frame_start 参数 https://internal.example/debug ak_super_secret",
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不支持 frame_start 参数")
	assert.NotContains(t, err.Error(), "https://")
	assert.NotContains(t, err.Error(), "ak_super_secret")

	queryReq, err := plugin.Engine.Call(t.Context(), "buildQueryRequest", map[string]any{
		"baseUrl": "https://ailingg.store/api/v1",
		"apiKey":  "ak_super_secret",
		"taskId":  "T202604271430001234C001",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://ailingg.store/api/v1/tasks/T202604271430001234C001", queryReq.(map[string]any)["url"])

	for _, tc := range []struct {
		code       int
		wantStatus string
	}{
		{0, "QUEUED"},
		{4, "QUEUED"},
		{3, "IN_PROGRESS"},
		{5, "IN_PROGRESS"},
		{6, "IN_PROGRESS"},
		{1, "SUCCESS"},
		{2, "FAILURE"},
	} {
		data := map[string]any{"status": tc.code}
		if tc.code == 1 {
			data["result"] = "https://oss.allaiin.store/video/fallback.mp4"
			data["video_url"] = "https://oss.allaiin.store/video/final.mp4"
		}
		if tc.code == 2 {
			data["error"] = "内容审核未通过 https://secret.example/x Bearer secret_tok"
		}
		res, err := plugin.Engine.Call(t.Context(), "parseTaskResult", ctx, map[string]any{
			"code": 200,
			"data": data,
		})
		require.NoError(t, err)
		parsed := res.(map[string]any)
		assert.Equal(t, tc.wantStatus, parsed["status"], "status code %d", tc.code)
		if tc.code == 1 {
			assert.Equal(t, "https://oss.allaiin.store/video/final.mp4", parsed["url"])
			assert.Equal(t, "100%", parsed["progress"])
		}
		if tc.code == 2 {
			assert.Contains(t, parsed["reason"], "内容审核未通过")
			assert.NotContains(t, parsed["reason"], "https://")
			assert.NotContains(t, parsed["reason"], "secret_tok")
		}
	}

	contentReq, err := plugin.Engine.Call(t.Context(), "buildContentRequest", map[string]any{
		"baseUrl":     "https://ailingg.store/api/v1",
		"apiKey":      "ak_super_secret",
		"artifactKey": "video",
		"data": map[string]any{
			"video_url": "https://oss.allaiin.store/video/final.mp4",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, true, contentReq.(map[string]any)["credentialless"])
	assert.Equal(t, "https://oss.allaiin.store/video/final.mp4", contentReq.(map[string]any)["url"])
}
