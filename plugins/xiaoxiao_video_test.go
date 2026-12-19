package plugins_test

import (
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
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const xiaoxiaoBaseURL = "https://xiaoxiao.lat"

func loadXiaoxiaoVideoPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("xiaoxiao-video")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "xiaoxiao-video"})
	require.NoError(t, err)
	return plugin
}

func xiaoxiaoCallObject(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) map[string]any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), name, args...)
	require.NoError(t, err)
	return xiaoxiaoObject(t, value)
}

func xiaoxiaoObject(t *testing.T, value any) map[string]any {
	t.Helper()
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, common.Unmarshal(encoded, &out))
	return out
}

func xiaoxiaoSubmitContext(model string, body map[string]any) map[string]any {
	return map[string]any{
		"model": model, "upstreamModel": model, "baseUrl": xiaoxiaoBaseURL,
		"apiKey": "sk-secret-fixture-key", "publicTaskId": "pub-xx-1",
		"requestBody": body,
	}
}

type xiaoxiaoCatalogTransport struct{ t *testing.T }

func (transport xiaoxiaoCatalogTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	assert.Equal(transport.t, http.MethodGet, req.Method)
	assert.Equal(transport.t, "https://xiaoxiao.invalid/v1/models", req.URL.String())
	assert.Equal(transport.t, "Bearer fixture-only", req.Header.Get("Authorization"))
	const catalog = `{"data":[{"id":"H3满血版"},{"id":"Future-MiXeD-v3"},{"id":"future-mixed-v3"},{"id":"pixverse-v7"},{"id":"sd2.0-fast满血"},{"id":"笑笑自部署对比H3官方版"},{"id":""},{"id":"H3满血版"}]}`
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(catalog))}, nil
}

func TestXiaoxiaoVideoPluginContract(t *testing.T) {
	plugin := loadXiaoxiaoVideoPlugin(t)
	assert.Empty(t, plugin.Meta.Models)
	assert.Equal(t, "channel", plugin.Meta.ModelRouting)
	require.NotNil(t, plugin.Meta.ModelDiscovery)
	assert.Equal(t, "openai", plugin.Meta.ModelDiscovery.Protocol)
	assert.Equal(t, "/v1/models", plugin.Meta.ModelDiscovery.Path)
	assert.Nil(t, plugin.Meta.ModelDiscovery.ModelTypes)
	assert.Equal(t, "per_task", plugin.Meta.FetchMode)
	assert.Equal(t, xiaoxiaoBaseURL, plugin.Meta.BaseURL)
	assert.Equal(t, []string{"xiaoxiao.lat:443", "api.xiaoxiao.lat:443"}, plugin.Meta.AllowedHosts)
	assert.Equal(t, []string{"task-submit-no-retry@1"}, plugin.Meta.RequiredCapabilities)
	assert.Equal(t, []jsplugin.ProtocolClaim{{Name: "openai_video"}}, plugin.Meta.Protocols)

	require.Len(t, plugin.Meta.UsageSchema, 7)
	assert.Equal(t, "Video generation unit price", plugin.Meta.UsageSchema["count"].Description["en"])
	assert.Equal(t, "视频生成单价", plugin.Meta.UsageSchema["count"].Description["zh"])
	assert.Equal(t, "条", plugin.Meta.UsageSchema["count"].UnitLabel["zh"])
	assert.Equal(t, "second", plugin.Meta.UsageSchema["seconds"].Unit)
	assert.Equal(t, []string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"}, plugin.Meta.UsageSchema["resolution"].Enum)
	assert.Equal(t, "输出视频分辨率", plugin.Meta.UsageSchema["resolution"].Description["zh"])
	assert.Equal(t, "张", plugin.Meta.UsageSchema["input_images"].UnitLabel["zh"])
	assert.Equal(t, "段", plugin.Meta.UsageSchema["input_videos"].UnitLabel["zh"])
	assert.Equal(t, "段", plugin.Meta.UsageSchema["input_audios"].UnitLabel["zh"])
	assert.Equal(t, "second", plugin.Meta.UsageSchema["input_video_seconds"].Unit)
	assert.Empty(t, plugin.Meta.UsageProfiles)

	require.Len(t, plugin.Meta.UsageExamples, 8)
	for _, example := range plugin.Meta.UsageExamples {
		assert.Len(t, example.Facts, 7)
	}

	registry := jsplugin.NewRegistry()
	source, err := plugins.Source("xiaoxiao-video")
	require.NoError(t, err)
	registered, err := registry.RegisterFactory(source, jsplugin.Options{Key: "xiaoxiao-video"})
	require.NoError(t, err)
	binding, claimed := registry.Generation().LookupPluginEndpoint(http.MethodPost, "/v1/videos", "xiaoxiao-video")
	require.True(t, claimed)
	assert.Same(t, registered, binding.Plugin)
}

func TestXiaoxiaoVideoChannelDiscovery(t *testing.T) {
	registry := jsplugin.NewRegistry()
	source, err := plugins.Source("xiaoxiao-video")
	require.NoError(t, err)
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: "xiaoxiao-video"})
	require.NoError(t, err)

	client, err := service.GetHttpClientWithProxy("")
	require.NoError(t, err)
	oldRegistry, oldTransport := jsplugin.DefaultRegistry, client.Transport
	t.Cleanup(func() { jsplugin.DefaultRegistry, client.Transport = oldRegistry, oldTransport })
	jsplugin.DefaultRegistry, client.Transport = registry, xiaoxiaoCatalogTransport{t}

	body, err := common.Marshal(map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": plugin.Meta.Key,
		"base_url": "https://xiaoxiao.invalid/v1", "key": "fixture-only",
	})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", strings.NewReader(string(body)))
	controller.FetchModels(ctx)

	var response struct {
		Success     bool     `json:"success"`
		Source      string   `json:"source"`
		Data        []string `json:"data"`
		Unsupported []string `json:"unsupported_models"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, "upstream", response.Source)
	assert.Equal(t, []string{"H3满血版", "Future-MiXeD-v3", "future-mixed-v3", "pixverse-v7", "sd2.0-fast满血", "笑笑自部署对比H3官方版"}, response.Data)
	assert.Equal(t, []string{}, response.Unsupported)
}

func TestXiaoxiaoVideoExactModelAndFieldSerialization(t *testing.T) {
	plugin := loadXiaoxiaoVideoPlugin(t)

	cases := []struct {
		name     string
		alias    string
		upstream string
		baseURL  string
		body     map[string]any
		wantJSON string
	}{
		{
			name:     "unmapped mixed case uses ratio",
			alias:    "Future-MiXeD-v3",
			upstream: "",
			baseURL:  xiaoxiaoBaseURL + "/v1/",
			body:     map[string]any{"model": "Future-MiXeD-v3", "prompt": "a cat", "seconds": 5, "ratio": "adaptive", "resolution": "720P"},
			wantJSON: `{"model":"Future-MiXeD-v3","prompt":"a cat","seconds":5,"resolution":"720p","ratio":"adaptive"}`,
		},
		{
			name:     "mapped mixed case preserves upstream ID",
			alias:    "local-alias",
			upstream: "Future-MiXeD-v3",
			baseURL:  xiaoxiaoBaseURL,
			body:     map[string]any{"model": "local-alias", "prompt": "clouds", "duration": "6", "aspect_ratio": "16:9"},
			wantJSON: `{"model":"Future-MiXeD-v3","prompt":"clouds","seconds":6,"ratio":"16:9"}`,
		},
		{
			name:     "pixverse-v7 serializes aspect_ratio",
			alias:    "pixverse-v7",
			upstream: "pixverse-v7",
			baseURL:  xiaoxiaoBaseURL,
			body:     map[string]any{"prompt": "ocean", "seconds": 10, "ratio": "21:9", "resolution": "2K"},
			wantJSON: `{"model":"pixverse-v7","prompt":"ocean","seconds":10,"resolution":"2k","aspect_ratio":"21:9"}`,
		},
		{
			name:     "sd2.0-fast满血 serializes aspect_ratio",
			alias:    "sd2.0-fast满血",
			upstream: "sd2.0-fast满血",
			baseURL:  xiaoxiaoBaseURL,
			body:     map[string]any{"prompt": "city night", "seconds": 4, "ratio": "9:16", "resolution": "720p"},
			wantJSON: `{"model":"sd2.0-fast满血","prompt":"city night","seconds":4,"resolution":"720p","aspect_ratio":"9:16"}`,
		},
		{
			name:     "H3满血版 single first frame emits image",
			alias:    "H3满血版",
			upstream: "H3满血版",
			baseURL:  xiaoxiaoBaseURL,
			body:     map[string]any{"prompt": "sunrise", "resolution": "608p", "first_frame": "https://cdn.example/start.png"},
			wantJSON: `{"model":"H3满血版","prompt":"sunrise","resolution":"608p","image":"https://cdn.example/start.png"}`,
		},
		{
			name:     "first and last frame emit both fields",
			alias:    "h3-video-frames",
			upstream: "h3-video-frames",
			baseURL:  xiaoxiaoBaseURL,
			body: map[string]any{
				"prompt":      "transition",
				"first_frame": "https://cdn.example/first.png",
				"last_frame":  "https://cdn.example/last.png",
			},
			wantJSON: `{"model":"h3-video-frames","prompt":"transition","first_frame":"https://cdn.example/first.png","last_frame":"https://cdn.example/last.png"}`,
		},
		{
			name:     "self-deployed H3 forwards quality",
			alias:    "笑笑自部署对比H3官方版",
			upstream: "笑笑自部署对比H3官方版",
			baseURL:  xiaoxiaoBaseURL,
			body:     map[string]any{"prompt": "mountain", "seconds": 8, "resolution": "768p", "quality": "旗舰版", "ratio": "16:9"},
			wantJSON: `{"model":"笑笑自部署对比H3官方版","prompt":"mountain","seconds":8,"resolution":"768p","quality":"旗舰版","ratio":"16:9"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := map[string]any{
				"model": tc.alias, "upstreamModel": tc.upstream, "baseUrl": tc.baseURL,
				"apiKey": "fixture-only", "publicTaskId": "pub-xx-1",
				"requestBody": tc.body,
			}
			req := xiaoxiaoCallObject(t, plugin, "buildSubmitRequest", ctx)
			assert.Equal(t, xiaoxiaoBaseURL+"/v1/videos", req["url"])
			assert.Equal(t, http.MethodPost, req["method"])
			assert.Equal(t, true, req["noRetry"])
			headers := req["headers"].(map[string]any)
			assert.Equal(t, "Bearer fixture-only", headers["Authorization"])
			assert.Equal(t, "application/json", headers["Content-Type"])
			assert.Equal(t, "pub-xx-1", headers["Idempotency-Key"])
			assert.JSONEq(t, tc.wantJSON, mustJSON(t, req["body"]))
		})
	}
}

func TestXiaoxiaoVideoCanvasOmniReferenceMetadata(t *testing.T) {
	plugin := loadXiaoxiaoVideoPlugin(t)
	rawBody := map[string]any{
		"model": "seedance-2.5",
		"metadata": map[string]any{
			"omni_reference_task_type": "omni_reference",
			"ratio":                    "16:9",
			"resolution":               "960p",
			"seconds":                  6,
			"custom_tag":               "episode-1",
			"content": []any{
				map[string]any{"type": "text", "text": "omni showcase"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/first.png"}, "role": "first_frame"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/last.png"}, "role": "last_frame"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/ref1.png"}, "role": "reference_image"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/ref2.png"}},
				map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example/ref1.mp4", "duration_seconds": 3.5}, "role": "reference_video"},
				map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example/ref2.mp4", "duration_seconds": 2.5}},
				map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": "https://cdn.example/ctrl.mp3"}, "role": "control_audio"},
				map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": "https://cdn.example/ref.mp3"}, "role": "reference_audio"},
			},
		},
	}

	decodedVal, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"operation":     "create",
		"model":         "seedance-2.5",
		"upstreamModel": "seedance-2.5",
		"body":          map[string]any{"kind": "json", "value": rawBody},
	})
	require.NoError(t, err)
	decoded := xiaoxiaoObject(t, decodedVal)
	assert.Equal(t, "reference_to_video", decoded["action"])

	ctx := xiaoxiaoSubmitContext("seedance-2.5", decoded["requestBody"].(map[string]any))
	submit := xiaoxiaoCallObject(t, plugin, "buildSubmitRequest", ctx)
	assert.JSONEq(t, `{
		"model":"seedance-2.5",
		"prompt":"omni showcase",
		"seconds":6,
		"resolution":"960p",
		"ratio":"16:9",
		"first_frame":"https://cdn.example/first.png",
		"last_frame":"https://cdn.example/last.png",
		"images":["https://cdn.example/ref1.png","https://cdn.example/ref2.png"],
		"videos":["https://cdn.example/ref1.mp4","https://cdn.example/ref2.mp4"],
		"audios":["https://cdn.example/ctrl.mp3","https://cdn.example/ref.mp3"],
		"metadata":{"custom_tag":"episode-1"}
	}`, mustJSON(t, submit["body"]))

	usage := xiaoxiaoCallObject(t, plugin, "extractUsage", ctx)
	assert.Equal(t, map[string]any{
		"count":               float64(1),
		"seconds":             float64(6),
		"resolution":          "1080P",
		"input_images":        float64(2),
		"input_videos":        float64(2),
		"input_audios":        float64(1),
		"input_video_seconds": float64(6),
	}, usage)
}

func TestXiaoxiaoVideoBillingResolutionAndSettlement(t *testing.T) {
	plugin := loadXiaoxiaoVideoPlugin(t)
	for raw, want := range map[string]string{
		"360p":  "360P",
		"480p":  "480P",
		"608p":  "720P",
		"720p":  "720P",
		"768p":  "768P",
		"960p":  "1080P",
		"1080p": "1080P",
		"1088p": "1080P",
		"1440p": "2K",
		"2k":    "2K",
		"2160p": "4K",
		"4k":    "4K",
	} {
		usage := xiaoxiaoCallObject(t, plugin, "extractUsage", xiaoxiaoSubmitContext("H3满血版", map[string]any{
			"prompt": "test", "resolution": raw,
		}))
		assert.Equal(t, want, usage["resolution"], raw)
	}

	ctx := xiaoxiaoSubmitContext("seedance-2.5", map[string]any{
		"prompt":           "settlement test",
		"seconds":          7,
		"resolution":       "608p",
		"reference_images": []string{"https://cdn.example/a.png"},
		"reference_videos": []any{map[string]any{"url": "https://cdn.example/v.mp4", "duration_seconds": 4}},
	})
	submitted := xiaoxiaoCallObject(t, plugin, "parseSubmitResponse", ctx, map[string]any{
		"statusCode": 200,
		"body":       map[string]any{"id": "xx-job-1", "status": "queued"},
	})
	task := map[string]any{"state": submitted["state"]}
	success := map[string]any{"status": "SUCCESS"}

	assert.Empty(t, xiaoxiaoCallObject(t, plugin, "extractUsageOnComplete", task, map[string]any{"status": "FAILURE"}, map[string]any{}))

	invalidUpstream := map[string]any{
		"resolution": "unknown",
		"usage":      map[string]any{"seconds": 9999, "input_video_seconds": 9999, "input_images": 500},
	}
	assert.Equal(t, map[string]any{
		"count":               float64(1),
		"seconds":             float64(7),
		"resolution":          "720P",
		"input_images":        float64(1),
		"input_videos":        float64(1),
		"input_audios":        float64(0),
		"input_video_seconds": float64(4),
	}, xiaoxiaoCallObject(t, plugin, "extractUsageOnComplete", task, success, invalidUpstream))

	measured := xiaoxiaoCallObject(t, plugin, "extractUsageOnComplete", task, success, map[string]any{
		"usage": map[string]any{
			"seconds":                 9,
			"resolution":              "1088p",
			"reference_video_seconds": 5,
			"input_images":            2,
		},
	})
	assert.Equal(t, map[string]any{
		"count":               float64(1),
		"seconds":             float64(9),
		"resolution":          "1080P",
		"input_images":        float64(2),
		"input_videos":        float64(1),
		"input_audios":        float64(0),
		"input_video_seconds": float64(5),
	}, measured)
}

func TestXiaoxiaoVideoValidationErrors(t *testing.T) {
	plugin := loadXiaoxiaoVideoPlugin(t)
	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{"missing prompt", map[string]any{}, "prompt is required"},
		{"private host", map[string]any{"prompt": "x", "images": []string{"http://localhost/a.png"}}, "public HTTP(S) URL"},
		{"loopback ip", map[string]any{"prompt": "x", "images": []string{"https://127.0.0.1/a.png"}}, "public HTTP(S) URL"},
		{"data url", map[string]any{"prompt": "x", "image": "data:image/png;base64,AAA="}, "Base64 data URLs"},
		{"conflicting durations", map[string]any{"prompt": "x", "seconds": 5, "duration": 6}, "conflicts with seconds"},
		{"conflicting ratios", map[string]any{"prompt": "x", "ratio": "16:9", "aspect_ratio": "9:16"}, "conflicts with ratio"},
		{"zero seconds", map[string]any{"prompt": "x", "seconds": 0}, "between 1 and 3600"},
		{"oversized seconds", map[string]any{"prompt": "x", "seconds": 3601}, "between 1 and 3600"},
		{"n not one", map[string]any{"prompt": "x", "n": 2}, "n must be 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", xiaoxiaoSubmitContext("H3满血版", tc.body))
			require.ErrorContains(t, err, tc.want)
		})
	}

	_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"operation": "create", "model": "H3满血版",
		"body": map[string]any{
			"kind":   "multipart",
			"fields": map[string]any{"prompt": []string{"x"}},
			"files":  []any{map[string]any{"field": "image", "ref": "f1"}},
		},
	})
	require.ErrorContains(t, err, "local file upload is not supported")
}

func TestXiaoxiaoVideoPollingContentAndRender(t *testing.T) {
	plugin := loadXiaoxiaoVideoPlugin(t)
	ctx := xiaoxiaoSubmitContext("H3满血版", map[string]any{"prompt": "cat"})

	for _, tc := range []struct {
		name   string
		resp   map[string]any
		wantID string
	}{
		{"top id", map[string]any{"statusCode": 200, "body": map[string]any{"id": "vid_1"}}, "vid_1"},
		{"task_id", map[string]any{"statusCode": 201, "body": map[string]any{"task_id": "vid_2"}}, "vid_2"},
		{"nested data id", map[string]any{"statusCode": 200, "body": map[string]any{"data": map[string]any{"id": "vid_3", "status": "queued"}}}, "vid_3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			submitted := xiaoxiaoCallObject(t, plugin, "parseSubmitResponse", ctx, tc.resp)
			assert.Equal(t, tc.wantID, submitted["taskId"])
		})
	}

	query := xiaoxiaoCallObject(t, plugin, "buildQueryRequest", map[string]any{
		"taskId": "vid_1", "baseUrl": xiaoxiaoBaseURL, "apiKey": "sk-secret-fixture-key",
	})
	assert.Equal(t, xiaoxiaoBaseURL+"/v1/videos/vid_1", query["url"])
	assert.Equal(t, http.MethodGet, query["method"])

	for _, tc := range []struct {
		status string
		want   string
	}{
		{"queued", "QUEUED"},
		{"pending", "QUEUED"},
		{"in_progress", "IN_PROGRESS"},
		{"processing", "IN_PROGRESS"},
		{"completed", "SUCCESS"},
		{"succeeded", "SUCCESS"},
		{"SUCCESS", "SUCCESS"},
		{"failed", "FAILURE"},
		{"FAILURE", "FAILURE"},
		{"mystery_state", "UNKNOWN"},
	} {
		res := xiaoxiaoCallObject(t, plugin, "parseTaskResult", ctx, map[string]any{
			"status":    tc.status,
			"progress":  55,
			"video_url": "https://r2.example.com/out.mp4",
			"error":     "bad Bearer sk-secret-fixture-key token",
		})
		if tc.status == "mystery_state" {
			res = xiaoxiaoCallObject(t, plugin, "parseTaskResult", ctx, map[string]any{"status": tc.status})
		}
		assert.Equal(t, tc.want, res["status"], tc.status)
		if tc.want == "SUCCESS" {
			assert.Equal(t, "https://r2.example.com/out.mp4", res["url"])
		}
		if tc.want == "FAILURE" {
			assert.NotContains(t, res["reason"], "sk-secret-fixture-key")
			assert.Contains(t, res["reason"], "[redacted]")
		}
	}

	extContent := xiaoxiaoCallObject(t, plugin, "buildContentRequest", map[string]any{
		"artifactKey": "video", "upstreamTaskId": "vid_1", "baseUrl": xiaoxiaoBaseURL,
		"apiKey": "sk-secret-fixture-key", "data": map[string]any{"video_url": "https://r2.example.com/signed.mp4?sig=1"},
		"clientRequest": map[string]any{"method": "HEAD"},
	})
	assert.Equal(t, "https://r2.example.com/signed.mp4?sig=1", extContent["url"])
	assert.Equal(t, http.MethodGet, extContent["method"])
	assert.Equal(t, true, extContent["credentialless"])

	sameOriginContent := xiaoxiaoCallObject(t, plugin, "buildContentRequest", map[string]any{
		"artifactKey": "video", "upstreamTaskId": "vid_1", "baseUrl": xiaoxiaoBaseURL,
		"apiKey": "sk-secret-fixture-key", "data": map[string]any{"video_url": "https://xiaoxiao.lat/v1/videos/vid_1/content"},
		"clientRequest": map[string]any{"method": "GET"},
	})
	assert.Equal(t, "https://xiaoxiao.lat/v1/videos/vid_1/content", sameOriginContent["url"])
	assert.Equal(t, "Bearer sk-secret-fixture-key", sameOriginContent["headers"].(map[string]any)["Authorization"])

	fallbackContent := xiaoxiaoCallObject(t, plugin, "buildContentRequest", map[string]any{
		"artifactKey": "video", "upstreamTaskId": "vid_1", "baseUrl": xiaoxiaoBaseURL,
		"apiKey": "sk-secret-fixture-key", "data": map[string]any{},
		"clientRequest": map[string]any{"method": "GET"},
	})
	assert.Equal(t, "https://xiaoxiao.lat/v1/videos/vid_1/content", fallbackContent["url"])
	assert.Equal(t, "Bearer sk-secret-fixture-key", fallbackContent["headers"].(map[string]any)["Authorization"])

	renderedVal, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "render"},
		map[string]any{"model": "H3满血版", "serverAddress": "https://gateway.example"},
		map[string]any{"task_id": "pub_1", "status": "SUCCESS", "data": map[string]any{"seconds": 5, "resolution": "720p"}},
	)
	require.NoError(t, err)
	rendered := xiaoxiaoObject(t, renderedVal)
	assert.Equal(t, "completed", rendered["status"])
	assert.Equal(t, "https://gateway.example/v1/videos/pub_1/content", rendered["url"])
	assert.Equal(t, "https://gateway.example/v1/videos/pub_1/content", rendered["video_url"])
}
