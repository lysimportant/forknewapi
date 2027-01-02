package plugins_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	zhiyingKey        = "zhiyingai-video"
	zhiyingFixtureKey = "zhiying-fixture-only"
	zhiyingPrompt     = "镜头缓慢向前推进，远处的海面泛起波光"
)

func zhiyingCall(t *testing.T, plugin *jsplugin.LoadedPlugin, hook string, args ...any) map[string]any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), hook, args...)
	require.NoError(t, err, hook)
	var result map[string]any
	require.NoError(t, common.UnmarshalJsonStr(mustJSON(t, value), &result))
	require.NotNil(t, result, hook)
	return result
}

func zhiyingSubmitContext(t *testing.T, plugin *jsplugin.LoadedPlugin, model string, body map[string]any) map[string]any {
	t.Helper()
	return zhiyingMappedContext(t, plugin, model, model, body)
}

func zhiyingMappedContext(t *testing.T, plugin *jsplugin.LoadedPlugin, model, upstream string, body map[string]any) map[string]any {
	t.Helper()
	decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"model": model, "upstreamModel": upstream, "body": map[string]any{"kind": "json", "value": body},
	})
	require.NoError(t, err)
	var intent map[string]any
	require.NoError(t, common.UnmarshalJsonStr(mustJSON(t, decoded), &intent))
	require.Equal(t, "submit", intent["kind"])
	assert.Equal(t, model, intent["model"])
	assert.Equal(t, model, intent["requestBody"].(map[string]any)["model"])
	return map[string]any{
		"model": model, "upstreamModel": upstream, "baseUrl": plugin.Meta.BaseURL,
		"apiKey": zhiyingFixtureKey, "publicTaskId": "public-zhiying-task",
		"requestBody": intent["requestBody"], "action": intent["action"], "usagePurpose": "facts",
	}
}

type zhiyingCatalogTransport struct{ t *testing.T }

func (tr zhiyingCatalogTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	assert.Equal(tr.t, http.MethodGet, req.Method)
	assert.Equal(tr.t, "https://zhiying.invalid/v1/models", req.URL.String())
	const catalog = `{"data":[
		{"id":"Studio/Video.Next-V3","metadata":{"type":"video"}},
		{"id":"studio/video.next-v3","metadata":{"type":"image"}},
		{"id":"unadapted-model"},{"id":"ZY-4K"},{"id":"constructor"},{"id":"__proto__"},
		{"id":"happywan-rush"},{"id":""},{"id":"ZY-4K"}
	]}`
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(catalog))}, nil
}

func TestZhiyingVideo(t *testing.T) {
	source, err := plugins.Source(zhiyingKey)
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: zhiyingKey})
	require.NoError(t, err)
	assert.Equal(t, zhiyingKey, plugin.Meta.Key)
	assert.Equal(t, "智赢 AI 视频", plugin.Meta.Name)
	assert.Equal(t, []jsplugin.ProtocolClaim{{Name: "openai_video"}}, plugin.Meta.Protocols)

	t.Run("channel routing and unfiltered discovery", func(t *testing.T) {
		assert.Empty(t, plugin.Meta.Models)
		assert.Equal(t, "channel", plugin.Meta.ModelRouting)
		require.NotNil(t, plugin.Meta.ModelDiscovery)
		assert.Equal(t, "openai", plugin.Meta.ModelDiscovery.Protocol)
		assert.Equal(t, "/v1/models", plugin.Meta.ModelDiscovery.Path)
		assert.Nil(t, plugin.Meta.ModelDiscovery.ModelTypes)
		binding, found := registry.Generation().LookupPluginEndpoint("POST", "/v1/videos", zhiyingKey)
		require.True(t, found)
		assert.Same(t, plugin, binding.Plugin)
		_, claimed := registry.Generation().LookupEndpoint("POST", "/v1/videos", "happywan-rush")
		assert.False(t, claimed)

		// Exercise the real preview handler entirely in memory, including catalog filtering.
		client, err := service.GetHttpClientWithProxy("")
		require.NoError(t, err)
		previous := client.Transport
		t.Cleanup(func() { client.Transport = previous })
		client.Transport = zhiyingCatalogTransport{t}
		body := mustJSON(t, map[string]any{
			"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": zhiyingKey,
			"base_url": "https://zhiying.invalid/v1", "key": zhiyingFixtureKey,
		})
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", strings.NewReader(body))
		controller.FetchModels(ctx)
		var result struct {
			Success     bool     `json:"success"`
			Source      string   `json:"source"`
			Data        []string `json:"data"`
			Unsupported []string `json:"unsupported_models"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
		require.True(t, result.Success)
		assert.Equal(t, "upstream", result.Source)
		assert.ElementsMatch(t, []string{"Studio/Video.Next-V3", "studio/video.next-v3", "unadapted-model", "ZY-4K", "constructor", "__proto__", "happywan-rush"}, result.Data)
		assert.Equal(t, []string{}, result.Unsupported)
	})

	t.Run("usage schema", func(t *testing.T) {
		schema := plugin.Meta.UsageSchema
		require.Len(t, schema, 7)
		assert.True(t, billing_setting.IsUnifiedVideoUsageSchema(schema))
		assert.Empty(t, plugin.Meta.UsageProfiles)
		for key, unit := range map[string]string{
			"count": "count", "seconds": "second", "input_images": "count",
			"input_videos": "count", "input_audios": "count", "input_video_seconds": "second",
		} {
			field, ok := schema[key]
			require.True(t, ok, key)
			assert.Equal(t, unit, field.Unit, key)
		}
		assert.Equal(t, []string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"}, schema["resolution"].Enum)
		var tiers []any
		for _, example := range plugin.Meta.UsageExamples {
			assert.Len(t, example.Facts, 7)
			tiers = append(tiers, example.Facts["resolution"])
		}
		assert.ElementsMatch(t, schema["resolution"].Enum, tiers)
	})

	t.Run("channel IDs preserve case through submission and polling", func(t *testing.T) {
		for _, id := range []string{"Studio/Video.Next-V3", "studio/video.next-v3", "unadapted-model", "ZY-4K", "constructor", "__proto__"} {
			for _, tc := range []struct{ model, upstream string }{{id, ""}, {"My-Alias", id}} {
				ctx := zhiyingMappedContext(t, plugin, tc.model, tc.upstream, map[string]any{
					"model": tc.model, "prompt": zhiyingPrompt, "seconds": "12", "resolution": "1440p",
					"metadata": map[string]any{"reference_videos": []any{"file_video_1234567890"}},
				})
				submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
				assert.Equal(t, plugin.Meta.BaseURL+"/v1/generations", submit["url"])
				assert.Equal(t, true, submit["noRetry"])
				payload := submit["body"].(map[string]any)
				assert.Equal(t, id, payload["model"])
				assert.Equal(t, "2k", payload["resolution"])
				assert.Equal(t, float64(12), payload["duration"])
				assert.JSONEq(t, `{"count":1,"seconds":12,"resolution":"2K","input_images":0,"input_videos":1,"input_audios":0,"input_video_seconds":0}`,
					mustJSON(t, zhiyingCall(t, plugin, "extractUsage", ctx)))
				ctx["taskId"] = "task_123"
				query := zhiyingCall(t, plugin, "buildQueryRequest", ctx)
				assert.Equal(t, plugin.Meta.BaseURL+"/v1/generations/task_123", query["url"])
			}
		}
	})

	t.Run("late mapping uses the known model endpoint and default", func(t *testing.T) {
		ctx := zhiyingMappedContext(t, plugin, "My-Alias", "", map[string]any{"model": "My-Alias", "prompt": zhiyingPrompt})
		ctx["upstreamModel"] = "sd-2.5-fullblood-line1"
		submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/sd25-line1/generations", submit["url"])
		assert.Equal(t, ctx["upstreamModel"], submit["body"].(map[string]any)["model"])
		assert.Equal(t, float64(30), submit["body"].(map[string]any)["duration"])
		assert.Equal(t, "720p", submit["body"].(map[string]any)["resolution"])
		assert.Equal(t, float64(30), zhiyingCall(t, plugin, "extractUsage", ctx)["seconds"])

		klingCtx := zhiyingMappedContext(t, plugin, "My-Kling-Alias", "", map[string]any{"model": "My-Kling-Alias", "prompt": zhiyingPrompt})
		klingCtx["upstreamModel"] = "kling-4.5"
		klingSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", klingCtx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/kling-45/generations", klingSubmit["url"])
		assert.Equal(t, "kling-4.5", klingSubmit["body"].(map[string]any)["model"])
		assert.Equal(t, float64(5), klingSubmit["body"].(map[string]any)["duration"])
		assert.Equal(t, "480p", klingSubmit["body"].(map[string]any)["resolution"])
		assert.Equal(t, "480P", zhiyingCall(t, plugin, "extractUsage", klingCtx)["resolution"])

		sd26Ctx := zhiyingMappedContext(t, plugin, "My-SD26-Alias", "", map[string]any{"model": "My-SD26-Alias", "prompt": zhiyingPrompt, "ratio": "adaptive"})
		sd26Ctx["upstreamModel"] = "seedance-2.6-line1"
		sd26Submit := zhiyingCall(t, plugin, "buildSubmitRequest", sd26Ctx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line1/generations", sd26Submit["url"])
		assert.Equal(t, "seedance-2.6-line1", sd26Submit["body"].(map[string]any)["model"])
		assert.Equal(t, float64(5), sd26Submit["body"].(map[string]any)["duration"])
		assert.Equal(t, "720p", sd26Submit["body"].(map[string]any)["resolution"])
		assert.Equal(t, "16:9", sd26Submit["body"].(map[string]any)["aspect_ratio"])
		assert.Equal(t, "720P", zhiyingCall(t, plugin, "extractUsage", sd26Ctx)["resolution"])
	})

	t.Run("seedance-2.6-line3 contract", func(t *testing.T) {
		ctx := zhiyingSubmitContext(t, plugin, "seedance-2.6-line3", map[string]any{
			"model":            "seedance-2.6-line3",
			"prompt":           zhiyingPrompt,
			"resolution":       "720p",
			"duration":         30,
			"aspect_ratio":     "16:9",
			"generate_audio":   true,
			"reference_images": []string{"https://example.com/ref.png"},
			"reference_audios": []string{"https://example.com/bgm.mp3"},
		})
		submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line3/generations", submit["url"])
		payload := submit["body"].(map[string]any)
		assert.Equal(t, "seedance-2.6-line3", payload["model"])
		assert.Equal(t, float64(30), payload["duration"])
		assert.Equal(t, "720p", payload["resolution"])
		assert.Equal(t, true, payload["generate_audio"])
		assert.Equal(t, []any{"https://example.com/ref.png"}, payload["reference_images"])
		assert.Equal(t, []any{"https://example.com/bgm.mp3"}, payload["reference_audios"])

		query := zhiyingCall(t, plugin, "buildQueryRequest", map[string]any{
			"apiKey": zhiyingFixtureKey, "upstreamModel": "seedance-2.6-line3", "taskId": "task_123",
		})
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line3/generations/task_123", query["url"])

		_, videoErr := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
			"model": "seedance-2.6-line3", "upstreamModel": "seedance-2.6-line3",
			"body": map[string]any{"kind": "json", "value": map[string]any{
				"model":            "seedance-2.6-line3",
				"prompt":           zhiyingPrompt,
				"reference_videos": []string{"https://example.com/ref.mp4"},
			}},
		})
		require.Error(t, videoErr)

		_, audioErr := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
			"model": "seedance-2.6-line3", "upstreamModel": "seedance-2.6-line3",
			"body": map[string]any{"kind": "json", "value": map[string]any{
				"model":          "seedance-2.6-line3",
				"prompt":         zhiyingPrompt,
				"generate_audio": false,
			}},
		})
		require.Error(t, audioErr)

		// Predictable future numbered seedance-2.6 lines route automatically without hardcoding.
		futureCtx := zhiyingSubmitContext(t, plugin, "seedance-2.6-line4", map[string]any{
			"model":  "seedance-2.6-line4",
			"prompt": zhiyingPrompt,
		})
		futureSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", futureCtx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line4/generations", futureSubmit["url"])
		futureQuery := zhiyingCall(t, plugin, "buildQueryRequest", map[string]any{
			"apiKey": zhiyingFixtureKey, "upstreamModel": "seedance-2.6-line4", "taskId": "task_456",
		})
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line4/generations/task_456", futureQuery["url"])

		unknownCtx := zhiyingSubmitContext(t, plugin, "unadapted-model", map[string]any{
			"model":  "unadapted-model",
			"prompt": zhiyingPrompt,
		})
		unknownSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", unknownCtx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/generations", unknownSubmit["url"])
	})

	t.Run("seedance-2.6-line1-full contract", func(t *testing.T) {
		const model = "seedance-2.6-line1-full"
		fileIDs := func(kind string, count int) []any {
			ids := make([]any, count)
			for i := range ids {
				ids[i] = fmt.Sprintf("file_%s_%016d", kind, i)
			}
			return ids
		}

		for _, tc := range []struct {
			raw     string
			billing string
		}{
			{"720p", "720P"},
			{"1080p", "1080P"},
			{"2k", "2K"},
			{"4k", "4K"},
		} {
			ctx := zhiyingSubmitContext(t, plugin, model, map[string]any{
				"model": model, "prompt": zhiyingPrompt, "resolution": tc.raw, "generate_audio": true,
			})
			submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
			assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line1-full/generations", submit["url"])
			payload := submit["body"].(map[string]any)
			assert.Equal(t, model, payload["model"])
			assert.Equal(t, tc.raw, payload["resolution"])
			assert.Equal(t, float64(30), payload["duration"])
			assert.Equal(t, true, payload["generate_audio"])
			facts := zhiyingCall(t, plugin, "extractUsage", ctx)
			assert.Equal(t, tc.billing, facts["resolution"])
			assert.Equal(t, float64(30), facts["seconds"])
		}

		// Omnireference via metadata.content keeps reference_to_video and exact counts.
		prompt := " \t" + strings.Repeat("影", 45001) + "\r\n "
		contentCtx := zhiyingSubmitContext(t, plugin, model, map[string]any{
			"model": model, "prompt": prompt, "duration": 20, "resolution": "2k",
			"metadata": map[string]any{
				"content": []any{
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://example.com/char.png"}},
					map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]any{"url": "https://example.com/ref.mp4"}},
					map[string]any{"type": "audio_url", "role": "reference_audio", "audio_url": map[string]any{"url": "https://example.com/bgm.mp3"}},
				},
			},
		})
		assert.Equal(t, "reference_to_video", contentCtx["action"])
		contentSubmit, err := plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", contentCtx)
		require.NoError(t, err)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line1-full/generations", contentSubmit.URL)
		contentPayload := contentSubmit.Body.(map[string]any)
		assert.Equal(t, prompt, contentPayload["prompt"])
		assert.Equal(t, []any{"https://example.com/char.png"}, contentPayload["reference_images"])
		assert.Equal(t, []any{"https://example.com/ref.mp4"}, contentPayload["reference_videos"])
		assert.Equal(t, []any{"https://example.com/bgm.mp3"}, contentPayload["reference_audios"])
		assert.JSONEq(t, `{"count":1,"seconds":20,"resolution":"2K","input_images":1,"input_videos":1,"input_audios":1,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", contentCtx)))

		// Combined 30-item limit passes; 31 fails.
		ok30Ctx := zhiyingSubmitContext(t, plugin, model, map[string]any{
			"model": model, "prompt": zhiyingPrompt,
			"reference_images": fileIDs("image", 20), "reference_videos": fileIDs("video", 5), "reference_audios": fileIDs("audio", 5),
		})
		facts30 := zhiyingCall(t, plugin, "extractUsage", ok30Ctx)
		assert.Equal(t, float64(20), facts30["input_images"])
		assert.Equal(t, float64(5), facts30["input_videos"])
		assert.Equal(t, float64(5), facts30["input_audios"])

		for _, bad := range []struct {
			name string
			body map[string]any
		}{
			{"31 combined refs", map[string]any{"reference_images": fileIDs("image", 21), "reference_videos": fileIDs("video", 5), "reference_audios": fileIDs("audio", 5)}},
			{"generate_audio false", map[string]any{"generate_audio": false}},
			{"unsupported 480p", map[string]any{"resolution": "480p"}},
			{"duration zero", map[string]any{"duration": 0}},
			{"duration above host maximum", map[string]any{"duration": relaycommon.MaxTaskDurationSeconds + 1}},
		} {
			bad.body["model"] = model
			if _, ok := bad.body["prompt"]; !ok {
				bad.body["prompt"] = zhiyingPrompt
			}
			_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"model": model, "upstreamModel": model, "body": map[string]any{"kind": "json", "value": bad.body},
			})
			require.Error(t, err, bad.name)
		}

		// Reference video completion settlement honors 30s limit.
		okBody := map[string]any{"status": "succeeded", "result_url": "https://cdn.example/finished.mp4", "usage": map[string]any{"reference_video_seconds": 30}}
		okRes := zhiyingCall(t, plugin, "parseTaskResult", map[string]any{"model": model}, okBody)
		assert.Equal(t, float64(30), zhiyingCall(t, plugin, "extractUsageOnComplete", map[string]any{"model": model}, okRes, okBody)["input_video_seconds"])
		overBody := map[string]any{"status": "succeeded", "result_url": "https://cdn.example/finished.mp4", "usage": map[string]any{"reference_video_seconds": 30.1}}
		overRes := zhiyingCall(t, plugin, "parseTaskResult", map[string]any{"model": model}, overBody)
		assert.NotContains(t, zhiyingCall(t, plugin, "extractUsageOnComplete", map[string]any{"model": model}, overRes, overBody), "input_video_seconds")

		// Polling endpoint and dynamic future suffixed 2.6 line.
		query := zhiyingCall(t, plugin, "buildQueryRequest", map[string]any{
			"apiKey": zhiyingFixtureKey, "upstreamModel": model, "taskId": "task_full_123",
		})
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line1-full/generations/task_full_123", query["url"])

		// task_id fallback when id is absent in submit response.
		accepted := zhiyingCall(t, plugin, "parseSubmitResponse", map[string]any{"model": model}, map[string]any{
			"statusCode": 202, "body": map[string]any{"task_id": "task_alias_999", "status": "queued"},
		})
		assert.Equal(t, "task_alias_999", accepted["taskId"])

		futureCtx := zhiyingSubmitContext(t, plugin, "seedance-2.6-line2-full", map[string]any{
			"model": "seedance-2.6-line2-full", "prompt": zhiyingPrompt,
		})
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/seedance26-line2-full/generations", zhiyingCall(t, plugin, "buildSubmitRequest", futureCtx)["url"])
	})

	t.Run("kling-4.5-1080p, happywan-prime, and mini-discount contracts", func(t *testing.T) {
		// kling-4.5-1080p: first+last frames via metadata.content -> ordered reference_images, input_images=0.
		klingCtx := zhiyingSubmitContext(t, plugin, "kling-4.5-1080p", map[string]any{
			"model": "kling-4.5-1080p", "prompt": zhiyingPrompt, "ratio": "9:16", "duration": 20,
			"metadata": map[string]any{
				"content": []any{
					map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]any{"url": "https://example.com/first.png"}},
					map[string]any{"type": "image_url", "role": "last_frame", "image_url": map[string]any{"url": "https://example.com/last.png"}},
				},
			},
		})
		klingSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", klingCtx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/kling-45-1080p/generations", klingSubmit["url"])
		klingPayload := klingSubmit["body"].(map[string]any)
		assert.Equal(t, []any{"https://example.com/first.png", "https://example.com/last.png"}, klingPayload["reference_images"])
		assert.NotContains(t, klingPayload, "reference_mode")
		assert.Equal(t, "1080p", klingPayload["resolution"])
		assert.JSONEq(t, `{"count":1,"seconds":20,"resolution":"1080P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", klingCtx)))

		// kling-4.5-1080p rejects 720p, generate_audio, reference_videos, and last_frame without first_frame.
		for _, bad := range []map[string]any{
			{"model": "kling-4.5-1080p", "prompt": zhiyingPrompt, "resolution": "720p"},
			{"model": "kling-4.5-1080p", "prompt": zhiyingPrompt, "generate_audio": true},
			{"model": "kling-4.5-1080p", "prompt": zhiyingPrompt, "reference_videos": []string{"https://example.com/v.mp4"}},
			{"model": "kling-4.5-1080p", "prompt": zhiyingPrompt, "last_frame": "https://example.com/last.png"},
		} {
			_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"model": "kling-4.5-1080p", "upstreamModel": "kling-4.5-1080p", "body": map[string]any{"kind": "json", "value": bad},
			})
			require.Error(t, err)
		}

		// happywan-prime: preserves adaptive ratio and supports reference_mode=frames with input_images=0.
		primeRefCtx := zhiyingSubmitContext(t, plugin, "happywan-prime", map[string]any{
			"model": "happywan-prime", "prompt": zhiyingPrompt, "ratio": "adaptive", "duration": 2, "generate_audio": false,
			"reference_videos": []string{"https://example.com/clip.mp4"},
			"reference_images": []string{"https://example.com/img.png"},
		})
		primeRefPayload := zhiyingCall(t, plugin, "buildSubmitRequest", primeRefCtx)["body"].(map[string]any)
		assert.Equal(t, "adaptive", primeRefPayload["aspect_ratio"])
		assert.Equal(t, false, primeRefPayload["generate_audio"])
		assert.JSONEq(t, `{"count":1,"seconds":2,"resolution":"720P","input_images":1,"input_videos":1,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", primeRefCtx)))

		primeFrameCtx := zhiyingSubmitContext(t, plugin, "happywan-prime", map[string]any{
			"model": "happywan-prime", "prompt": zhiyingPrompt,
			"first_frame": "https://example.com/start.png", "last_frame": "https://example.com/end.png",
		})
		primeFramePayload := zhiyingCall(t, plugin, "buildSubmitRequest", primeFrameCtx)["body"].(map[string]any)
		assert.Equal(t, "frames", primeFramePayload["reference_mode"])
		assert.Equal(t, []any{"https://example.com/start.png", "https://example.com/end.png"}, primeFramePayload["reference_images"])
		assert.Equal(t, float64(0), zhiyingCall(t, plugin, "extractUsage", primeFrameCtx)["input_images"])

		for _, bad := range []map[string]any{
			{"model": "happywan-prime", "prompt": zhiyingPrompt, "first_frame": "https://example.com/s.png", "reference_videos": []string{"https://example.com/v.mp4"}},
			{"model": "happywan-prime", "prompt": zhiyingPrompt, "reference_mode": "frames", "reference_images": []string{"https://example.com/1.png", "https://example.com/2.png", "https://example.com/3.png"}},
		} {
			_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"model": "happywan-prime", "upstreamModel": "happywan-prime", "body": map[string]any{"kind": "json", "value": bad},
			})
			require.Error(t, err)
		}

		// seedance-2.0-mini-discount rejects videos, audios, and frames.
		for _, bad := range []map[string]any{
			{"model": "seedance-2.0-mini-discount", "prompt": zhiyingPrompt, "reference_videos": []string{"https://example.com/v.mp4"}},
			{"model": "seedance-2.0-mini-discount", "prompt": zhiyingPrompt, "reference_audios": []string{"https://example.com/a.mp3"}},
			{"model": "seedance-2.0-mini-discount", "prompt": zhiyingPrompt, "first_frame": "https://example.com/f.png"},
		} {
			_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"model": "seedance-2.0-mini-discount", "upstreamModel": "seedance-2.0-mini-discount", "body": map[string]any{"kind": "json", "value": bad},
			})
			require.Error(t, err)
		}
	})

	models := []struct {
		model             string
		path              string
		defaultSeconds    int
		defaultResolution string
	}{
		{"seedance-2.0-official", "/v1/generations", 5, "720P"},
		{"seedance-2.0-fast-official", "/v1/generations", 5, "720P"},
		{"seedance-2.5-official", "/v1/generations", 30, "720P"},
		{"seedance-2.0-fast-discount", "/v1/generations", 15, "720P"},
		{"muse", "/v1/generations", 5, "720P"},
		{"happywan-rush", "/v1/generations", 45, "720P"},
		{"seedance-2.0-special-98", "/v1/seedance-2.0-special-98/generations", 15, "720P"},
		{"seedance-2.5-line2", "/v1/sd25-xl2/generations", 5, "720P"},
		{"sd-2.5-fullblood-line1", "/v1/sd25-line1/generations", 30, "720P"},
		{"happywan-line1", "/v1/happywan-line1/generations", 5, "720P"},
		{"happywan-special", "/v1/happywan-special/generations", 45, "720P"},
		{"sd-2.5-fullblood-line2", "/v1/generations", 30, "720P"},
		{"seedance-2.5-line-1", "/v1/seedance25-line-1/generations", 30, "720P"},
		{"happywan-deal", "/v1/happywan-deal/generations", 5, "720P"},
		{"seedance-2.0-mini-discount", "/v1/seedance20-mini-discount/generations", 15, "720P"},
		{"seedance-2.6-line1", "/v1/seedance26-line1/generations", 5, "720P"},
		{"seedance-2.6-line1-full", "/v1/seedance26-line1-full/generations", 30, "720P"},
		{"seedance-2.6-line2", "/v1/seedance26-line2/generations", 5, "720P"},
		{"seedance-2.6-line3", "/v1/seedance26-line3/generations", 30, "720P"},
		{"happywan-prime", "/v1/happywan-prime/generations", 45, "720P"},
		{"kling-4.5", "/v1/kling-45/generations", 5, "480P"},
		{"kling-4.5-1080p", "/v1/kling-45-1080p/generations", 45, "1080P"},
	}
	for _, tc := range models {
		t.Run(tc.model, func(t *testing.T) {
			body := map[string]any{"model": tc.model, "prompt": zhiyingPrompt}
			if tc.model == "happywan-rush" {
				body["generate_audio"] = false
			}
			ctx := zhiyingSubmitContext(t, plugin, tc.model, body)
			submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
			assert.Equal(t, "POST", submit["method"])
			assert.Equal(t, plugin.Meta.BaseURL+tc.path, submit["url"])
			headers, ok := submit["headers"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "Bearer "+zhiyingFixtureKey, headers["Authorization"])
			assert.Equal(t, ctx["publicTaskId"], headers["Idempotency-Key"])
			payload, ok := submit["body"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, tc.model, payload["model"])
			assert.Equal(t, float64(tc.defaultSeconds), payload["duration"])
			assert.Equal(t, strings.ToLower(tc.defaultResolution), payload["resolution"])
			if tc.model == "happywan-rush" {
				assert.Equal(t, false, payload["generate_audio"])
			}
			assert.Equal(t, map[string]any{
				"count": float64(1), "seconds": float64(tc.defaultSeconds), "resolution": tc.defaultResolution,
				"input_images": float64(0), "input_videos": float64(0), "input_audios": float64(0), "input_video_seconds": float64(0),
			}, zhiyingCall(t, plugin, "extractUsage", ctx))

			query := zhiyingCall(t, plugin, "buildQueryRequest", map[string]any{
				"model": tc.model, "upstreamModel": tc.model, "baseUrl": plugin.Meta.BaseURL, "apiKey": zhiyingFixtureKey,
				"taskId": "task_fixture_123", "publicTaskId": ctx["publicTaskId"],
			})
			assert.Equal(t, "GET", query["method"])
			assert.Equal(t, plugin.Meta.BaseURL+tc.path+"/task_fixture_123", query["url"])
			queryHeaders, ok := query["headers"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "Bearer "+zhiyingFixtureKey, queryHeaders["Authorization"])
		})
	}

	t.Run("fullblood line2 reference usage", func(t *testing.T) {
		const model = "sd-2.5-fullblood-line2"
		refs := map[string]any{
			"reference_images": []any{"file_image_1234567890", "file_image_0987654321"},
			"reference_videos": []any{"file_video_1234567890"},
			"reference_audios": []any{"file_audio_1234567890"},
		}
		ctx := zhiyingSubmitContext(t, plugin, model, map[string]any{
			"model": model, "prompt": zhiyingPrompt, "seconds": "5", "resolution": "1080p", "aspect_ratio": "21:9", "metadata": refs,
			"reference_video_seconds": 9, "input_video_seconds": 8,
		})
		submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
		payload, ok := submit["body"].(map[string]any)
		require.True(t, ok)
		assert.Subset(t, payload, refs)
		assert.Equal(t, "1080p", payload["resolution"])
		assert.Equal(t, "21:9", payload["aspect_ratio"])
		assert.Equal(t, float64(5), payload["duration"])
		assert.JSONEq(t, `{"count":1,"seconds":5,"resolution":"1080P","input_images":2,"input_videos":1,"input_audios":1,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", ctx)))
	})

	t.Run("HTTPS references", func(t *testing.T) {
		for _, model := range []string{"muse", "happywan-rush"} {
			ctx := zhiyingSubmitContext(t, plugin, model, map[string]any{
				"model": model, "prompt": zhiyingPrompt, "reference_images": []any{"https://media.example/image.png"},
				"reference_audios": []any{"https://media.example/audio.wav"},
			})
			facts := zhiyingCall(t, plugin, "extractUsage", ctx)
			assert.Equal(t, float64(1), facts["input_images"], model)
			assert.Equal(t, float64(1), facts["input_audios"], model)
		}

		ctx := zhiyingSubmitContext(t, plugin, "kling-4.5", map[string]any{
			"model": "kling-4.5", "prompt": zhiyingPrompt, "seconds": "45", "resolution": "1080p", "aspect_ratio": "auto",
			"reference_images": []any{"https://media.example/image.png", "file_image_1234567890"},
		})
		submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/kling-45/generations", submit["url"])
		payload := submit["body"].(map[string]any)
		assert.Equal(t, "1080p", payload["resolution"])
		assert.Equal(t, float64(45), payload["duration"])
		assert.Equal(t, "auto", payload["aspect_ratio"])
		assert.JSONEq(t, `{"count":1,"seconds":45,"resolution":"1080P","input_images":2,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", ctx)))

		contentCtx := zhiyingSubmitContext(t, plugin, "kling-4.5", map[string]any{
			"model": "kling-4.5", "prompt": "@图1 小猫晒太阳", "duration": 10, "ratio": "9:16",
			"metadata": map[string]any{
				"content": []any{
					map[string]any{"type": "text", "text": "@图1 小猫晒太阳"},
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://media.example/cat.png"}},
				},
			},
		})
		contentSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", contentCtx)
		contentPayload := contentSubmit["body"].(map[string]any)
		assert.Equal(t, []any{"https://media.example/cat.png"}, contentPayload["reference_images"])
		assert.Equal(t, "9:16", contentPayload["aspect_ratio"])
		assert.Equal(t, "480p", contentPayload["resolution"])
		assert.JSONEq(t, `{"count":1,"seconds":10,"resolution":"480P","input_images":1,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", contentCtx)))

		objectRefCtx := zhiyingSubmitContext(t, plugin, "kling-4.5", map[string]any{
			"model": "kling-4.5", "prompt": zhiyingPrompt,
			"reference_images": []any{map[string]any{"url": "https://media.example/ref.png"}},
		})
		objectPayload := zhiyingCall(t, plugin, "buildSubmitRequest", objectRefCtx)["body"].(map[string]any)
		assert.Equal(t, []any{"https://media.example/ref.png"}, objectPayload["reference_images"])
		assert.Equal(t, float64(1), zhiyingCall(t, plugin, "extractUsage", objectRefCtx)["input_images"])

		for _, sd26 := range []struct {
			model string
			path  string
		}{
			{"seedance-2.6-line1", "/v1/seedance26-line1/generations"},
			{"seedance-2.6-line2", "/v1/seedance26-line2/generations"},
		} {
			sd26Ctx := zhiyingSubmitContext(t, plugin, sd26.model, map[string]any{
				"model": sd26.model, "prompt": zhiyingPrompt, "duration": 15, "ratio": "adaptive", "generate_audio": true,
				"metadata": map[string]any{
					"content": []any{
						map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://media.example/char.png"}},
						map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]any{"url": "https://media.example/clip.mp4"}},
						map[string]any{"type": "audio_url", "role": "reference_audio", "audio_url": map[string]any{"url": "https://media.example/bgm.mp3"}},
					},
				},
			})
			sd26Submit := zhiyingCall(t, plugin, "buildSubmitRequest", sd26Ctx)
			assert.Equal(t, plugin.Meta.BaseURL+sd26.path, sd26Submit["url"])
			sd26Payload := sd26Submit["body"].(map[string]any)
			assert.Equal(t, []any{"https://media.example/char.png"}, sd26Payload["reference_images"])
			assert.Equal(t, []any{"https://media.example/clip.mp4"}, sd26Payload["reference_videos"])
			assert.Equal(t, []any{"https://media.example/bgm.mp3"}, sd26Payload["reference_audios"])
			assert.Equal(t, "16:9", sd26Payload["aspect_ratio"])
			assert.Equal(t, "720p", sd26Payload["resolution"])
			assert.Equal(t, float64(15), sd26Payload["duration"])
			assert.Equal(t, true, sd26Payload["generate_audio"])
			assert.JSONEq(t, `{"count":1,"seconds":15,"resolution":"720P","input_images":1,"input_videos":1,"input_audios":1,"input_video_seconds":0}`,
				mustJSON(t, zhiyingCall(t, plugin, "extractUsage", sd26Ctx)))
		}

		dealCtx := zhiyingSubmitContext(t, plugin, "happywan-deal", map[string]any{
			"model": "happywan-deal", "prompt": zhiyingPrompt, "duration": 10, "resolution": "1080p",
			"images": []any{"https://media.example/a.png"}, "videos": []any{"file_video_1234567890"},
		})
		dealSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", dealCtx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/happywan-deal/generations", dealSubmit["url"])
		dealPayload := dealSubmit["body"].(map[string]any)
		assert.Equal(t, []any{"https://media.example/a.png"}, dealPayload["reference_images"])
		assert.Equal(t, []any{"file_video_1234567890"}, dealPayload["reference_videos"])
		assert.JSONEq(t, `{"count":1,"seconds":10,"resolution":"1080P","input_images":1,"input_videos":1,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", dealCtx)))
	})

	t.Run("kling 45 reference 480p contract", func(t *testing.T) {
		const model = "kling-45-reference-480p"
		const path = "/v1/kling-45-reference-480p/generations"

		defaultCtx := zhiyingSubmitContext(t, plugin, model, map[string]any{
			"model": model, "prompt": zhiyingPrompt,
		})
		defaultSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", defaultCtx)
		assert.Equal(t, "POST", defaultSubmit["method"])
		assert.Equal(t, plugin.Meta.BaseURL+path, defaultSubmit["url"])
		assert.Equal(t, true, defaultSubmit["noRetry"])
		defaultHeaders := defaultSubmit["headers"].(map[string]any)
		assert.Equal(t, defaultCtx["publicTaskId"], defaultHeaders["Idempotency-Key"])
		defaultPayload := defaultSubmit["body"].(map[string]any)
		assert.Equal(t, model, defaultPayload["model"])
		assert.Equal(t, float64(45), defaultPayload["duration"])
		assert.Equal(t, "480p", defaultPayload["resolution"])
		assert.Equal(t, "16:9", defaultPayload["aspect_ratio"])
		assert.JSONEq(t, `{"count":1,"seconds":45,"resolution":"480P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", defaultCtx)))

		alias := "My-Kling-Reference-Alias"
		aliasCtx := zhiyingMappedContext(t, plugin, alias, model, map[string]any{
			"model": alias, "prompt": "@图1 和 @图2 一起进入镜头",
			"resolution": "480p", "prompt_mode": "director",
			"metadata": map[string]any{
				"content": []any{
					map[string]any{"type": "text", "text": "@图1 和 @图2 一起进入镜头"},
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://media.example/first.png"}},
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://media.example/second.png"}},
				},
			},
		})
		assert.Equal(t, "reference_to_video", aliasCtx["action"])
		aliasSubmit := zhiyingCall(t, plugin, "buildSubmitRequest", aliasCtx)
		assert.Equal(t, plugin.Meta.BaseURL+path, aliasSubmit["url"])
		assert.Equal(t, true, aliasSubmit["noRetry"])
		aliasHeaders := aliasSubmit["headers"].(map[string]any)
		assert.Equal(t, aliasCtx["publicTaskId"], aliasHeaders["Idempotency-Key"])
		aliasPayload := aliasSubmit["body"].(map[string]any)
		assert.Equal(t, model, aliasPayload["model"])
		assert.Equal(t, []any{"https://media.example/first.png", "https://media.example/second.png"}, aliasPayload["reference_images"])
		assert.Equal(t, "director", aliasPayload["prompt_mode"])
		assert.Equal(t, "480p", aliasPayload["resolution"])
		assert.JSONEq(t, `{"count":1,"seconds":45,"resolution":"480P","input_images":2,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", aliasCtx)))

		aliasCtx["taskId"] = "task_kling_reference_480p"
		query := zhiyingCall(t, plugin, "buildQueryRequest", aliasCtx)
		assert.Equal(t, "GET", query["method"])
		assert.Equal(t, plugin.Meta.BaseURL+path+"/task_kling_reference_480p", query["url"])

		languageCtx := zhiyingSubmitContext(t, plugin, model, map[string]any{
			"model": model, "prompt": zhiyingPrompt, "resolution": "1080p", "language": "ja",
		})
		languagePayload := zhiyingCall(t, plugin, "buildSubmitRequest", languageCtx)["body"].(map[string]any)
		assert.Equal(t, "1080p", languagePayload["resolution"])
		assert.Equal(t, "ja", languagePayload["language"])
		assert.JSONEq(t, `{"count":1,"seconds":45,"resolution":"1080P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
			mustJSON(t, zhiyingCall(t, plugin, "extractUsage", languageCtx)))
	})

	t.Run("late mapped kling reference alias keeps model parameters", func(t *testing.T) {
		const model = "kling-45-reference-480p"
		const alias = "My-Late-Kling-Reference-Alias"
		ctx := zhiyingMappedContext(t, plugin, alias, "", map[string]any{
			"model": alias, "prompt": zhiyingPrompt, "prompt_mode": "director",
		})
		assert.Empty(t, ctx["upstreamModel"])
		ctx["upstreamModel"] = model

		submit := zhiyingCall(t, plugin, "buildSubmitRequest", ctx)
		assert.Equal(t, plugin.Meta.BaseURL+"/v1/kling-45-reference-480p/generations", submit["url"])
		payload := submit["body"].(map[string]any)
		assert.Equal(t, model, payload["model"])
		assert.Equal(t, "director", payload["prompt_mode"])
		assert.Equal(t, float64(45), payload["duration"])
		assert.Equal(t, "480p", payload["resolution"])

		otherCtx := zhiyingSubmitContext(t, plugin, "kling-4.5", map[string]any{
			"model": "kling-4.5", "prompt": zhiyingPrompt,
		})
		otherPayload := zhiyingCall(t, plugin, "buildSubmitRequest", otherCtx)["body"].(map[string]any)
		assert.NotContains(t, otherPayload, "generate_audio")
	})

	t.Run("short prompts reach the selected endpoint", func(t *testing.T) {
		for _, tc := range []struct{ model, path string }{
			{"happywan-rush", "/v1/generations"},
			{"seedance-2.6-line1", "/v1/seedance26-line1/generations"},
		} {
			t.Run(tc.model, func(t *testing.T) {
				const prompt = "字"
				ctx := zhiyingSubmitContext(t, plugin, tc.model, map[string]any{"model": tc.model, "prompt": prompt})
				assert.Equal(t, "text_to_video", ctx["action"])
				submit, err := plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", ctx)
				require.NoError(t, err)
				assert.Equal(t, plugin.Meta.BaseURL+tc.path, submit.URL)
				assert.Equal(t, prompt, submit.Body.(map[string]any)["prompt"])
			})
		}
	})

	t.Run("empty or non-string prompts are invalid", func(t *testing.T) {
		const model = "seedance-2.6-line1"
		for _, prompt := range []any{"", " \t\r\n\u3000", 123, nil} {
			_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"model": model, "upstreamModel": model, "body": map[string]any{"kind": "json", "value": map[string]any{
					"model": model, "prompt": prompt,
				}},
			})
			require.ErrorContains(t, err, "prompt is required")
		}
	})

	t.Run("request limits", func(t *testing.T) {
		const line2 = "sd-2.5-fullblood-line2"
		fileIDs := func(kind string, count int) []any {
			ids := make([]any, count)
			for i := range ids {
				ids[i] = fmt.Sprintf("file_%s_%016d", kind, i)
			}
			return ids
		}
		t.Run("line2 accepts a long prompt and all 20 references", func(t *testing.T) {
			prompt := strings.Repeat("影", 15001)
			ctx := zhiyingSubmitContext(t, plugin, line2, map[string]any{
				"model": line2, "prompt": prompt,
				"reference_images": fileIDs("image", 10), "reference_videos": fileIDs("video", 5), "reference_audios": fileIDs("audio", 5),
			})
			submit, err := plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", ctx)
			require.NoError(t, err)
			assert.Equal(t, prompt, submit.Body.(map[string]any)["prompt"])
			facts := zhiyingCall(t, plugin, "extractUsage", ctx)
			assert.Equal(t, float64(10), facts["input_images"])
			assert.Equal(t, float64(5), facts["input_videos"])
			assert.Equal(t, float64(5), facts["input_audios"])
		})
		for _, tc := range []struct {
			name, model string
			body        map[string]any
		}{
			{"audio only", line2, map[string]any{"reference_audios": fileIDs("audio", 1)}},
			{"too many images", line2, map[string]any{"reference_images": fileIDs("image", 11)}},
			{"too many videos", line2, map[string]any{"reference_videos": fileIDs("video", 6)}},
			{"too many audios", line2, map[string]any{"reference_images": fileIDs("image", 1), "reference_audios": fileIDs("audio", 6)}},
			{"URL instead of file ID", line2, map[string]any{"reference_images": []any{"https://media.example/image.png"}}},
			{"unsupported aspect ratio", line2, map[string]any{"aspect_ratio": "4:3"}},
			{"unsupported resolution", line2, map[string]any{"resolution": "4k"}},
			{"duration above host maximum", line2, map[string]any{"metadata": map[string]any{"duration": relaycommon.MaxTaskDurationSeconds + 1}}},
			{"images only", "seedance-2.0-fast-discount", map[string]any{"reference_videos": fileIDs("video", 1)}},
			{"combined limit", "seedance-2.0-official", map[string]any{"reference_images": fileIDs("image", 9), "reference_videos": fileIDs("video", 3), "reference_audios": fileIDs("audio", 1)}},
			{"channel duration overflow", "NewModel", map[string]any{"metadata": map[string]any{"seconds": relaycommon.MaxTaskDurationSeconds + 1}}},
			{"channel invalid output count", "NewModel", map[string]any{"n": 2}},
			{"channel frame input", "NewModel", map[string]any{"first_frame": "file_image_1234567890"}},
			{"kling 4.5 unsupported 720p", "kling-4.5", map[string]any{"resolution": "720p"}},
			{"kling 4.5 duration zero", "kling-4.5", map[string]any{"duration": 0}},
			{"kling 4.5 duration above host maximum", "kling-4.5", map[string]any{"duration": relaycommon.MaxTaskDurationSeconds + 1}},
			{"kling 4.5 too many images", "kling-4.5", map[string]any{"reference_images": fileIDs("image", 7)}},
			{"kling 4.5 rejects reference videos", "kling-4.5", map[string]any{"reference_videos": fileIDs("video", 1)}},
			{"kling 4.5 rejects reference audios", "kling-4.5", map[string]any{"reference_audios": fileIDs("audio", 1)}},
			{"kling 4.5 rejects generate_audio", "kling-4.5", map[string]any{"generate_audio": true}},
			{"kling 4.5 rejects direct mode", "kling-4.5", map[string]any{"reference_mode": "multi_reference"}},
			{"kling 4.5 rejects content first frame", "kling-4.5", map[string]any{
				"metadata": map[string]any{
					"content": []any{
						map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]any{"url": "https://media.example/first.png"}},
					},
				},
			}},
			{"sd26 line1 rejects generate_audio false", "seedance-2.6-line1", map[string]any{"generate_audio": false}},
			{"sd26 line1 unsupported 1080p", "seedance-2.6-line1", map[string]any{"resolution": "1080p"}},
			{"sd26 line1 duration zero", "seedance-2.6-line1", map[string]any{"duration": 0}},
			{"sd26 line1 duration above host maximum", "seedance-2.6-line1", map[string]any{"duration": relaycommon.MaxTaskDurationSeconds + 1}},
			{"sd26 line1 unsupported auto ratio", "seedance-2.6-line1", map[string]any{"aspect_ratio": "auto"}},
			{"sd26 line1 rejects direct mode", "seedance-2.6-line1", map[string]any{"reference_mode": "multi_reference"}},
			{"sd26 line1 rejects first frame", "seedance-2.6-line1", map[string]any{"first_frame": "https://media.example/first.png"}},
			{"sd26 line2 too many images", "seedance-2.6-line2", map[string]any{"reference_images": fileIDs("image", 11)}},
			{"sd26 line2 too many videos", "seedance-2.6-line2", map[string]any{"reference_videos": fileIDs("video", 6)}},
			{"sd26 line2 too many audios", "seedance-2.6-line2", map[string]any{"reference_audios": fileIDs("audio", 6)}},
			{"happywan deal rejects audio only", "happywan-deal", map[string]any{"reference_audios": fileIDs("audio", 1)}},
			{"blank model", "  ", map[string]any{}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.body["model"] = tc.model
				if _, ok := tc.body["prompt"]; !ok {
					tc.body["prompt"] = zhiyingPrompt
				}
				_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
					"model": tc.model, "upstreamModel": tc.model, "body": map[string]any{"kind": "json", "value": tc.body},
				})
				require.Error(t, err)
			})
		}
	})

	t.Run("reference video settlement", func(t *testing.T) {
		const line2 = "sd-2.5-fullblood-line2"
		for _, tc := range []struct {
			name, model string
			usage       map[string]any
			want        any // nil means no override of the submitted fact, not a measured zero.
		}{
			{"fractional measurement", line2, map[string]any{"reference_video_seconds": 7.5}, 7.5},
			{"explicit zero", line2, map[string]any{"input_video_seconds": 0}, float64(0)},
			{"30 second limit", line2, map[string]any{"reference_video_seconds": 30}, float64(30)},
			{"above 30 seconds", line2, map[string]any{"input_video_seconds": 30.1}, nil},
			{"45 second limit", "seedance-2.5-line2", map[string]any{"input_video_seconds": 45}, float64(45)},
			{"above 45 seconds", "happywan-line1", map[string]any{"reference_video_seconds": 46}, nil},
			{"happywan deal 45.2 limit", "happywan-deal", map[string]any{"reference_video_seconds": 45.2}, 45.2},
			{"happywan deal above 45.2", "happywan-deal", map[string]any{"reference_video_seconds": 45.3}, nil},
			{"host limit", "seedance-2.0-official", map[string]any{"input_video_seconds": relaycommon.MaxTaskDurationSeconds}, float64(relaycommon.MaxTaskDurationSeconds)},
			{"above host limit", "seedance-2.0-official", map[string]any{"reference_video_seconds": relaycommon.MaxTaskDurationSeconds + 1}, nil},
			{"missing measurement", line2, map[string]any{"seconds": 12}, nil},
			{"negative measurement", line2, map[string]any{"reference_video_seconds": -1}, nil},
			{"numeric string", line2, map[string]any{"input_video_seconds": "8"}, nil},
			{"valid alternate field", line2, map[string]any{"reference_video_seconds": 31, "input_video_seconds": 8}, float64(8)},
			{"video references unsupported", "muse", map[string]any{"reference_video_seconds": 5}, nil},
			{"channel input seconds", "Studio-V3", map[string]any{"input_seconds": 6.5}, 6.5},
			{"channel invalid measurement", "Studio-V3", map[string]any{"input_seconds": relaycommon.MaxTaskDurationSeconds + 1}, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx := map[string]any{"model": tc.model}
				body := map[string]any{"status": "succeeded", "result_url": "https://cdn.example/finished.mp4", "usage": tc.usage}
				result := zhiyingCall(t, plugin, "parseTaskResult", ctx, body)
				require.Equal(t, "SUCCESS", result["status"])
				facts := zhiyingCall(t, plugin, "extractUsageOnComplete", ctx, result, body)
				if tc.want == nil {
					assert.NotContains(t, facts, "input_video_seconds")
					return
				}
				assert.Equal(t, tc.want, facts["input_video_seconds"])
			})
		}

		t.Run("immediate completion", func(t *testing.T) {
			ctx := map[string]any{"model": line2}
			accepted := zhiyingCall(t, plugin, "parseSubmitResponse", ctx, map[string]any{
				"statusCode": 200, "body": map[string]any{
					"id": "task_immediate", "status": "succeeded", "result_url": "https://cdn.example/finished.mp4",
					"usage": map[string]any{"reference_video_seconds": 3.5},
				},
			})
			facts := zhiyingCall(t, plugin, "extractUsageOnComplete", ctx, accepted["immediate"], accepted["taskData"])
			assert.Equal(t, 3.5, facts["input_video_seconds"])
		})
	})

	t.Run("task delivery", func(t *testing.T) {
		const resultURL = "https://cdn.example/finished.mp4"
		ctx := map[string]any{"model": "sd-2.5-fullblood-line2", "apiKey": zhiyingFixtureKey, "taskId": "task_fixture_123"}
		accepted := zhiyingCall(t, plugin, "parseSubmitResponse", ctx, map[string]any{
			"statusCode": 202, "body": map[string]any{"id": "task_fixture_123", "status": "queued"},
		})
		assert.Equal(t, "task_fixture_123", accepted["taskId"])
		assert.NotContains(t, accepted, "immediate")
		for _, delivery := range []string{"retrieving", "delayed"} {
			pending := map[string]any{"status": "succeeded", "delivery_status": delivery, "result_url": resultURL}
			parsed := zhiyingCall(t, plugin, "parseTaskResult", ctx, pending)
			assert.Equal(t, "IN_PROGRESS", parsed["status"], delivery)
		}
		missing := zhiyingCall(t, plugin, "parseTaskResult", ctx, map[string]any{"status": "succeeded"})
		assert.NotEqual(t, "SUCCESS", missing["status"])
		failed := zhiyingCall(t, plugin, "parseTaskResult", ctx, map[string]any{"status": "failed"})
		assert.Equal(t, "FAILURE", failed["status"])
		assert.NotEmpty(t, failed["reason"])

		detailedFail := zhiyingCall(t, plugin, "parseTaskResult", ctx, map[string]any{
			"status": "failed",
			"error": map[string]any{
				"code":    "output_policy_rejected",
				"message": "生成结果未通过内容审核 https://internal.example.com/detail?x=1，请调整提示词后重试",
			},
		})
		assert.Equal(t, "FAILURE", detailedFail["status"])
		assert.Equal(t, "生成结果未通过内容审核，请调整提示词后重试", detailedFail["reason"])
		assert.NotContains(t, detailedFail["reason"], "https://")

		_, submitErr := plugin.Engine.Call(t.Context(), "parseSubmitResponse", ctx, map[string]any{
			"statusCode": 400,
			"body": map[string]any{
				"error": map[string]any{"message": "参考视频格式不支持 http://docs.example.com/spec"},
			},
		})
		require.Error(t, submitErr)
		assert.Contains(t, submitErr.Error(), "参考视频格式不支持")
		assert.NotContains(t, submitErr.Error(), "http://")

		rendered, renderErr := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "render"}, ctx, map[string]any{
			"status":      "FAILURE",
			"fail_reason": "生成结果未通过内容审核 https://secret.example.com/a",
		})
		require.NoError(t, renderErr)
		var renderedMap map[string]any
		require.NoError(t, common.UnmarshalJsonStr(mustJSON(t, rendered), &renderedMap))
		renderedErr, ok := renderedMap["error"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "生成结果未通过内容审核", renderedErr["message"])
		assert.NotContains(t, renderedErr["message"], "https://")

		delivered := map[string]any{"status": "succeeded", "result_url": resultURL, "duration": 12, "resolution": "1080p"}
		result := zhiyingCall(t, plugin, "parseTaskResult", ctx, delivered)
		require.Equal(t, "SUCCESS", result["status"])
		measured := zhiyingCall(t, plugin, "extractUsageOnComplete", ctx, result, delivered)
		assert.Equal(t, float64(12), measured["seconds"])
		assert.Equal(t, "1080P", measured["resolution"])
		assert.NotContains(t, measured, "input_video_seconds")
		invalid := zhiyingCall(t, plugin, "extractUsageOnComplete", ctx, result, map[string]any{"duration": relaycommon.MaxTaskDurationSeconds + 1, "resolution": "4k"})
		assert.NotContains(t, invalid, "seconds")
		assert.NotContains(t, invalid, "resolution")

		content := zhiyingCall(t, plugin, "buildContentRequest", map[string]any{
			"apiKey": zhiyingFixtureKey, "artifactKey": "video", "data": delivered, "clientRequest": map[string]any{"method": "GET"},
		})
		assert.Equal(t, resultURL, content["url"])
		assert.Equal(t, true, content["credentialless"])
		assert.NotContains(t, content, "headers")
	})
}
