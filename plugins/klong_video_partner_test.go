package plugins_test

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	adaptors "github.com/QuantumNous/new-api/relay/channel/task/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadKlongPartnerPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("klong-video-partner")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "klong-video-partner"})
	require.NoError(t, err)
	return plugin
}

func klongCallObject(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) map[string]any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), name, args...)
	require.NoError(t, err)
	return klongObject(t, value)
}

func klongObject(t *testing.T, value any) map[string]any {
	t.Helper()
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, common.Unmarshal(encoded, &out))
	return out
}

type klongCatalogTransport struct{ t *testing.T }

func (transport klongCatalogTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	assert.Equal(transport.t, http.MethodGet, req.Method)
	assert.Equal(transport.t, "https://klong.invalid/v1/models", req.URL.String())
	const catalog = `{"data":[{"id":"Future-MiX","metadata":{"type":"video"}},{"id":"future-mix","metadata":{"type":"image"}},{"id":"Opaque-V2"},{"id":"happywan-fixed"},{"id":""},{"id":"Future-MiX"}]}`
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(catalog))}, nil
}

func TestKlongPartnerChannelDiscovery(t *testing.T) {
	// Exercise the channel preview without opening a socket or persisting a channel.
	registry := jsplugin.NewRegistry()
	source, err := plugins.Source("klong-video-partner")
	require.NoError(t, err)
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: "klong-video-partner"})
	require.NoError(t, err)
	assert.Empty(t, plugin.Meta.Models)
	assert.Equal(t, "channel", plugin.Meta.ModelRouting)
	require.NotNil(t, plugin.Meta.ModelDiscovery)
	assert.Equal(t, "openai", plugin.Meta.ModelDiscovery.Protocol)
	assert.Equal(t, "/v1/models", plugin.Meta.ModelDiscovery.Path)
	assert.Nil(t, plugin.Meta.ModelDiscovery.ModelTypes)
	binding, ok := registry.Generation().LookupPluginEndpoint(http.MethodPost, "/v1/videos", plugin.Meta.Key)
	require.True(t, ok)
	assert.Same(t, plugin, binding.Plugin)

	client, err := service.GetHttpClientWithProxy("")
	require.NoError(t, err)
	oldRegistry, oldTransport := jsplugin.DefaultRegistry, client.Transport
	t.Cleanup(func() { jsplugin.DefaultRegistry, client.Transport = oldRegistry, oldTransport })
	jsplugin.DefaultRegistry, client.Transport = registry, klongCatalogTransport{t}
	body, err := common.Marshal(map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": plugin.Meta.Key,
		"base_url": "https://klong.invalid/v1", "key": "fixture-only",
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
	assert.Equal(t, []string{"Future-MiX", "future-mix", "Opaque-V2", "happywan-fixed"}, response.Data)
	assert.Equal(t, []string{}, response.Unsupported)
}

func TestKlongPartnerExactUpstreamModel(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	for _, tc := range []struct{ model, mapped, want string }{
		{"Future-MiX", "", "Future-MiX"},
		{"Alias", "New-VidEO-X", "New-VidEO-X"},
		{"Alias", "MiniMax-H3", "MiniMax-H3"},
	} {
		ctx := map[string]any{"operation": "create", "model": tc.model, "upstreamModel": tc.mapped,
			"body": map[string]any{"kind": "json", "value": map[string]any{
				"model": tc.model, "prompt": "sunrise", "duration": "6", "resolution": "1440p", "enable_audio": false,
			}}}
		value, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, ctx)
		require.NoError(t, err)
		intent := klongObject(t, value)
		assert.Equal(t, tc.model, intent["model"])
		ctx["requestBody"] = intent["requestBody"]
		ctx["apiKey"] = "fixture-only"
		ctx["baseUrl"] = "https://klong.invalid/v1"
		request := klongCallObject(t, plugin, "buildSubmitRequest", ctx)
		assert.Equal(t, "https://klong.invalid/v1/videos", request["url"])
		assert.Equal(t, true, request["noRetry"])
		assert.Equal(t, map[string]any{"model": tc.want, "prompt": "sunrise", "duration": "6", "seconds": float64(6), "resolution": "1440p", "enable_audio": false}, request["body"])
		usage := klongCallObject(t, plugin, "extractUsage", ctx)
		assert.Equal(t, "2K", usage["resolution"])
		assert.Equal(t, float64(6), usage["seconds"])
	}
	for _, tc := range []struct {
		model   string
		seconds int
		wantErr string
	}{
		{"MiniMax-H3", 0, "positive integer"}, {"Future-MiX", 3601, "seconds must be between"},
	} {
		_, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{"model": "alias", "upstreamModel": tc.model, "requestBody": map[string]any{"seconds": tc.seconds}})
		require.ErrorContains(t, err, tc.wantErr)
	}
}

func TestKlongChannelBillingFallback(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	ctx := map[string]any{"model": "Alias", "upstreamModel": "Future-MiX", "requestBody": map[string]any{
		"seconds": 7, "resolution": "1088p", "first_frame": "start", "last_frame": "end",
		"references": []any{
			map[string]any{"type": "image", "role": "first_frame"},
			map[string]any{"type": "audio", "role": "control_audio"},
			map[string]any{"type": "video", "duration": 4},
		},
	}}
	facts := klongCallObject(t, plugin, "extractUsage", ctx)
	assert.Equal(t, map[string]any{"count": float64(1), "seconds": float64(7), "resolution": "1080P", "input_images": float64(0), "input_audios": float64(0), "input_videos": float64(1), "input_video_seconds": float64(4)}, facts)
	submit := klongCallObject(t, plugin, "parseSubmitResponse", ctx, map[string]any{"body": map[string]any{"id": "job"}})
	task := map[string]any{"state": submit["state"]}
	success := map[string]any{"status": "SUCCESS"}
	invalid := map[string]any{"resolution": "invalid", "usage": map[string]any{"seconds": 3601, "input_video_seconds": 3601, "input_videos": 129}}
	assert.Equal(t, facts, klongCallObject(t, plugin, "extractUsageOnComplete", task, success, invalid))
	final := map[string]any{"usage": map[string]any{"resolution": "2160p", "seconds": 8, "input_seconds": 3}}
	completed := klongCallObject(t, plugin, "extractUsageOnComplete", task, success, final)
	assert.Equal(t, "4K", completed["resolution"])
	assert.Equal(t, float64(8), completed["seconds"])
	assert.Equal(t, float64(3), completed["input_video_seconds"])
}

func TestKlongPartnerPluginUnifiedSchemaAndBilling(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	require.Len(t, plugin.Meta.UsageSchema, 7)
	assert.Equal(t, []string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"}, plugin.Meta.UsageSchema["resolution"].Enum)
	assert.Equal(t, "条", plugin.Meta.UsageSchema["count"].UnitLabel["zh"])
	assert.Equal(t, "张", plugin.Meta.UsageSchema["input_images"].UnitLabel["zh"])
	assert.Equal(t, "段", plugin.Meta.UsageSchema["input_videos"].UnitLabel["zh"])
	assert.Equal(t, "second", plugin.Meta.UsageSchema["input_video_seconds"].Unit)
	assert.Equal(t, "段", plugin.Meta.UsageSchema["input_audios"].UnitLabel["zh"])
	assert.Empty(t, plugin.Meta.UsageProfiles)

	require.Len(t, plugin.Meta.UsageExamples, 7)
	for _, example := range plugin.Meta.UsageExamples {
		assert.Len(t, example.Facts, len(plugin.Meta.UsageSchema))
	}

	reqBody := map[string]any{
		"model":            "happywan-fixed",
		"prompt":           "a dog running",
		"resolution":       "1080p",
		"seconds":          8,
		"reference_images": []string{"https://cdn.example/a.png"},
		"reference_videos": []string{"https://cdn.example/b.mp4"},
	}

	usage := klongCallObject(t, plugin, "extractUsage", map[string]any{
		"model":         "happywan-fixed",
		"upstreamModel": "happywan-fixed",
		"requestBody":   reqBody,
	})
	assert.Equal(t, float64(1), usage["count"])
	assert.Equal(t, float64(8), usage["seconds"])
	assert.Equal(t, "1080P", usage["resolution"])
	assert.Equal(t, float64(1), usage["input_images"])
	assert.Equal(t, float64(1), usage["input_videos"])
	assert.Equal(t, float64(0), usage["input_video_seconds"])
	assert.Equal(t, float64(0), usage["input_audios"])

	submitted := klongCallObject(t, plugin, "parseSubmitResponse",
		map[string]any{
			"model":         "happywan-fixed",
			"upstreamModel": "happywan-fixed",
			"requestBody":   reqBody,
		},
		map[string]any{
			"statusCode": 200,
			"body":       map[string]any{"id": "task-kl-1", "status": "queued"},
		},
	)
	completed := klongCallObject(t, plugin, "extractUsageOnComplete",
		map[string]any{"state": submitted["state"]},
		map[string]any{"status": "SUCCESS"},
		map[string]any{"id": "task-kl-1", "status": "completed", "usage": map[string]any{"state": "final", "seconds": 8, "reference_video_seconds": 6.4}},
	)
	assert.Equal(t, float64(1), completed["count"])
	assert.Equal(t, float64(8), completed["seconds"])
	assert.Equal(t, "1080P", completed["resolution"])
	assert.Equal(t, float64(1), completed["input_images"])
	assert.Equal(t, float64(1), completed["input_videos"])
	assert.Equal(t, float64(6), completed["input_video_seconds"])
	assert.Equal(t, float64(0), completed["input_audios"])
}

func TestKlongPartnerCanvasOmniReferenceMetadata(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	rawBody := map[string]any{
		"model":  "seedance2.5-fast",
		"prompt": "omni reference showcase",
		"metadata": map[string]any{
			"omni_reference_task_type": "omni_reference",
			"ratio":                    "16:9",
			"resolution":               "720p",
			"seconds":                  6,
			"content": []any{
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/first.png"}, "role": "first_frame"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/ref1.png"}, "role": "reference_image"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/ref2.png"}, "role": "reference_image"},
				map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example/ref.mp4", "duration_seconds": 6}, "role": "reference_video"},
				map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": "https://cdn.example/ref.mp3"}, "role": "reference_audio"},
			},
		},
	}

	decodedVal, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"operation":     "create",
		"model":         "seedance2.5-fast",
		"upstreamModel": "seedance2.5-fast",
		"body":          map[string]any{"kind": "json", "value": rawBody},
	})
	require.NoError(t, err)
	decoded := klongObject(t, decodedVal)
	assert.Equal(t, "reference_to_video", decoded["action"])

	submit := klongCallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://klong.invalid/v1",
		"apiKey":        "fixture-only",
		"model":         "seedance2.5-fast",
		"upstreamModel": "seedance2.5-fast",
		"requestBody":   decoded["requestBody"],
	})
	body, ok := submit["body"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "https://cdn.example/first.png", body["first_frame"])
	assert.Equal(t, []any{"https://cdn.example/ref1.png", "https://cdn.example/ref2.png"}, body["reference_images"])
	assert.Equal(t, []any{map[string]any{"url": "https://cdn.example/ref.mp4", "duration_seconds": float64(6)}}, body["reference_videos"])
	assert.Equal(t, []any{"https://cdn.example/ref.mp3"}, body["reference_audios"])
	assert.Equal(t, "16:9", body["ratio"])
	assert.Equal(t, "720p", body["resolution"])
	assert.Equal(t, float64(6), body["seconds"])
	assert.NotContains(t, body, "metadata")

	usage := klongCallObject(t, plugin, "extractUsage", map[string]any{
		"model":         "seedance2.5-fast",
		"upstreamModel": "seedance2.5-fast",
		"requestBody":   decoded["requestBody"],
	})
	assert.Equal(t, float64(1), usage["count"])
	assert.Equal(t, float64(6), usage["seconds"])
	assert.Equal(t, "720P", usage["resolution"])
	assert.Equal(t, float64(2), usage["input_images"])
	assert.Equal(t, float64(1), usage["input_videos"])
	assert.Equal(t, float64(6), usage["input_video_seconds"])
	assert.Equal(t, float64(1), usage["input_audios"])
}

func TestKlongPartnerV112NewModelsAndFields(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)

	for _, tc := range []struct {
		name           string
		model          string
		body           map[string]any
		wantRes        string
		wantSec        float64
		wantImages     float64
		wantBodyField  string
		wantFieldValue any
	}{
		{
			name:  "seedance2.6",
			model: "seedance2.6",
			body: map[string]any{
				"model": "seedance2.6", "prompt": "smooth orbit", "seconds": 10, "resolution": "4k", "generate_audio": true,
			},
			wantRes: "4K", wantSec: 10, wantBodyField: "generate_audio", wantFieldValue: true,
		},
		{
			name:  "seedance2.6-flash",
			model: "seedance2.6-flash",
			body: map[string]any{
				"model": "seedance2.6-flash", "prompt": "fast pan", "seconds": 8, "resolution": "1080p",
			},
			wantRes: "1080P", wantSec: 8, wantBodyField: "resolution", wantFieldValue: "1080p",
		},
		{
			name:  "kling-4.5 draft conversion",
			model: "kling-4.5",
			body: map[string]any{
				"model": "kling-4.5", "prompt": "draft to 1080p", "seconds": 45, "resolution": "1080p",
				"draft_task_id": "task_draft_1", "return_last_frame": true, "negative_prompt": "blur",
			},
			wantRes: "1080P", wantSec: 45, wantBodyField: "draft_task_id", wantFieldValue: "task_draft_1",
		},
		{
			name:  "pixverse-v7 60s 2k",
			model: "pixverse-v7",
			body: map[string]any{
				"model": "pixverse-v7", "prompt": "long take", "seconds": 60, "resolution": "2k",
			},
			wantRes: "2K", wantSec: 60, wantBodyField: "resolution", wantFieldValue: "2k",
		},
		{
			name:  "gemini-omni-1.2-flash 360p maps to 360P billing",
			model: "gemini-omni-1.2-flash",
			body: map[string]any{
				"model": "gemini-omni-1.2-flash", "prompt": "audio sync", "seconds": 5, "resolution": "360p",
			},
			wantRes: "360P", wantSec: 5, wantBodyField: "resolution", wantFieldValue: "360p",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			submit := klongCallObject(t, plugin, "buildSubmitRequest", map[string]any{
				"baseUrl":       "https://klong.invalid/v1",
				"apiKey":        "fixture-only",
				"model":         tc.model,
				"upstreamModel": tc.model,
				"requestBody":   tc.body,
			})
			reqBody := submit["body"].(map[string]any)
			assert.Equal(t, tc.wantFieldValue, reqBody[tc.wantBodyField])
			usage := klongCallObject(t, plugin, "extractUsage", map[string]any{
				"model":         tc.model,
				"upstreamModel": tc.model,
				"requestBody":   tc.body,
			})
			assert.Equal(t, tc.wantSec, usage["seconds"])
			assert.Equal(t, float64(0), usage["input_videos"])
			assert.Equal(t, tc.wantRes, usage["resolution"])
		})
	}
}

func TestKlongVideoUpscaleMultipart(t *testing.T) {
	const upstreamModel = "视频超分"
	const publicTaskID = "task_upscale"
	const baseURL = "https://klong.invalid/v1"
	videoBytes := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom\xff")
	registry := jsplugin.NewRegistry()
	source, err := plugins.Source("klong-video-partner")
	require.NoError(t, err)
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{})
	require.NoError(t, err)
	generation := registry.Generation()
	binding, ok := generation.LookupPluginEndpoint(http.MethodPost, "/v1/videos", plugin.Meta.Key)
	require.True(t, ok)

	for _, tc := range []struct{ field, model, mapped string }{
		{"video", upstreamModel, ""},
		{"file", upstreamModel, ""},
		{"input_reference", "Upscale-Alias", upstreamModel},
		{"input_video", upstreamModel, ""},
	} {
		t.Run(tc.field, func(t *testing.T) {
			var input bytes.Buffer
			writer := multipart.NewWriter(&input)
			require.NoError(t, writer.WriteField("model", tc.model))
			if tc.field == "input_video" {
				for name, value := range map[string]string{
					"prompt": "ignored prompt", "seconds": "9000", "resolution": "4K", "ratio": "16:9", "n": "2", "enhance": "true",
					"idempotency_key": "untrusted-form-key",
				} {
					require.NoError(t, writer.WriteField(name, value))
				}
			}
			mimeType := "video/mp4"
			if tc.field == "file" {
				mimeType = "application/octet-stream"
			}
			partHeaders := textproto.MIMEHeader{
				"Content-Disposition": {mime.FormatMediaType("form-data", map[string]string{"name": tc.field, "filename": "clip.mp4"})},
				"Content-Type":        {mimeType},
			}
			part, err := writer.CreatePart(partHeaders)
			require.NoError(t, err)
			_, err = part.Write(videoBytes)
			require.NoError(t, err)
			require.NoError(t, writer.Close())

			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(input.Bytes()))
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			c.Request.Header.Set("Idempotency-Key", "untrusted-header-key")
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			c.Set(jsplugin.ContextKeyPinnedEndpoint, jsplugin.PinnedEndpoint{
				Generation: generation, Plugin: plugin, Protocol: binding.Protocol, Operation: binding.Operation,
				Model: tc.model, MappedModel: tc.mapped, ChannelScoped: true,
			})
			middleware.PrepareTaskPluginEndpoint()(c)
			require.False(t, c.IsAborted(), recorder.Body.String())
			assert.Equal(t, "reference_to_video", c.GetString("task_action"))

			adaptor := adaptors.New(plugin)
			info := &relaycommon.RelayInfo{
				OriginModelName: tc.model,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: baseURL, UpstreamModelName: upstreamModel,
					ChannelType: constant.ChannelTypeTaskPlugin, ApiKey: "fixture-only"},
				TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: publicTaskID},
			}
			adaptor.Init(info)
			require.Nil(t, adaptor.ValidateRequestAndSetAction(c, info))
			facts, err := adaptor.ExtractUsageFactsValidated(c, info)
			require.NoError(t, err)
			assert.Equal(t, float64(1), facts["seconds"])
			assert.Equal(t, float64(1), facts["input_videos"])
			assert.Equal(t, float64(0), facts["input_video_seconds"])
			assert.NotContains(t, facts, "resolution")

			body, err := adaptor.BuildRequestBody(c, info)
			require.NoError(t, err)
			snapshot, err := adaptor.SubmissionSnapshot()
			require.NoError(t, err)
			assert.Equal(t, http.MethodPost, snapshot.Method)
			assert.Equal(t, baseURL+"/videos", snapshot.URL)
			assert.True(t, snapshot.NoRetry)
			request := httptest.NewRequest(snapshot.Method, snapshot.URL, body)
			require.NoError(t, adaptor.BuildRequestHeader(c, request, info))
			assert.Equal(t, "klong-partner-"+publicTaskID, request.Header.Get("Idempotency-Key"))
			assert.Equal(t, "Bearer fixture-only", request.Header.Get("Authorization"))
			assert.NotEqual(t, writer.FormDataContentType(), request.Header.Get("Content-Type"))
			require.NoError(t, request.ParseMultipartForm(1024))
			t.Cleanup(func() { require.NoError(t, request.MultipartForm.RemoveAll()) })
			assert.Equal(t, map[string][]string{
				"model":           {upstreamModel},
				"idempotency_key": {"klong-partner-" + publicTaskID},
			}, request.MultipartForm.Value)
			require.Len(t, request.MultipartForm.File, 1)
			require.Len(t, request.MultipartForm.File["video"], 1)
			header := request.MultipartForm.File["video"][0]
			assert.Equal(t, "clip.mp4", header.Filename)
			assert.Equal(t, mimeType, header.Header.Get("Content-Type"))
			video, err := header.Open()
			require.NoError(t, err)
			content, err := io.ReadAll(video)
			require.NoError(t, video.Close())
			require.NoError(t, err)
			assert.Equal(t, videoBytes, content)
		})
	}
}

func TestKlongVideoUpscaleUploadValidation(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	upload := func(field, mimeType string, size int) map[string]any {
		return map[string]any{"field": field, "ref": "request_file:" + field, "filename": "clip.mp4", "mimeType": mimeType, "size": size}
	}
	valid := upload("video", "video/mp4", 32)
	for _, tc := range []struct {
		name  string
		body  map[string]any
		error string
	}{
		{"JSON URL", map[string]any{"kind": "json", "value": map[string]any{"input_video": "https://cdn.example/in.mp4"}}, "multipart/form-data"},
		{"JSON file reference", map[string]any{"kind": "json", "value": map[string]any{"video": map[string]any{"__fileRef": "request_file:video"}}}, "multipart/form-data"},
		{"multipart URL", map[string]any{"kind": "multipart", "fields": map[string][]string{"video": {"https://cdn.example/in.mp4"}}}, "exactly one"},
		{"multiple uploads", map[string]any{"kind": "multipart", "fields": map[string][]string{}, "files": []any{valid, upload("file", "video/mp4", 32)}}, "exactly one"},
		{"upload and URL", map[string]any{"kind": "multipart", "fields": map[string][]string{"input_video": {"https://cdn.example/in.mp4"}}, "files": []any{valid}}, "no video text fields"},
		{"unsupported field", map[string]any{"kind": "multipart", "fields": map[string][]string{}, "files": []any{upload("image", "video/mp4", 32)}}, "using video"},
		{"non-video MIME", map[string]any{"kind": "multipart", "fields": map[string][]string{}, "files": []any{upload("file", "text/plain", 32)}}, "must be a video"},
		{"empty upload", map[string]any{"kind": "multipart", "fields": map[string][]string{}, "files": []any{upload("video", "video/mp4", 0)}}, "non-empty"},
		{"at plugin upload limit", map[string]any{"kind": "multipart", "fields": map[string][]string{}, "files": []any{upload("video", "video/mp4", 200<<20)}}, ""},
		{"oversized upload", map[string]any{"kind": "multipart", "fields": map[string][]string{}, "files": []any{upload("video", "video/mp4", (200<<20)+1)}}, "at most 200 MiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"operation": "create", "model": "视频超分", "body": tc.body,
			})
			if tc.error == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.error)
		})
	}
}

func TestKlongVideoUpscaleSettlesMeasuredSeconds(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	ctx := map[string]any{"model": "Upscale-Alias", "upstreamModel": "视频超分", "requestBody": map[string]any{"seconds": 55}}
	submit := klongCallObject(t, plugin, "parseSubmitResponse", ctx, map[string]any{"statusCode": 202, "body": map[string]any{"id": "upstream_job"}})
	task := map[string]any{"state": submit["state"]}
	for _, tc := range []struct {
		name string
		data map[string]any
		want float64
	}{
		{"round down", map[string]any{"duration_seconds": 4.49, "seconds": 20}, 4},
		{"round half up", map[string]any{"duration_seconds": 4.5, "usage": map[string]any{"seconds": 20}}, 5},
		{"minimum billable second", map[string]any{"duration_seconds": 0.25}, 1},
		{"numeric string", map[string]any{"duration_seconds": "19.7"}, 20},
		{"within host bound", map[string]any{"duration_seconds": 3600}, 3600},
		{"over host bound is rejected by host", map[string]any{"duration_seconds": 3600.1}, 3601},
		{"over host bound yields to valid usage", map[string]any{"duration_seconds": 3600.1, "usage": map[string]any{"duration_seconds": 7.2}}, 7},
		{"provisional usage does not replace over-limit duration", map[string]any{"duration_seconds": 3600.1, "usage": map[string]any{"state": "provisional", "duration_seconds": 7.2}}, 3601},
		{"absurd upstream number uses fixed rejected fact", map[string]any{"usage": map[string]any{"duration_seconds": 1e100}}, 3601},
		{"non-positive", map[string]any{"duration_seconds": -2}, 1},
		{"boolean", map[string]any{"duration_seconds": true}, 1},
		{"invalid", map[string]any{"duration_seconds": "NaN"}, 1},
		{"hexadecimal is not a duration", map[string]any{"duration_seconds": "0x100"}, 1},
		{"invalid but not final", map[string]any{"usage": map[string]any{"state": "provisional", "duration_seconds": 55}}, 1},
		{"valid duration in usage", map[string]any{"duration_seconds": "invalid", "usage": map[string]any{"duration_seconds": 2.5}}, 3},
		{"wrapped measured result", map[string]any{"data": map[string]any{"id": "upstream_job", "usage": map[string]any{"duration_seconds": 65.8}}}, 66},
		{"missing duration", map[string]any{"id": "upstream_job"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := klongCallObject(t, plugin, "extractUsageOnComplete", task, map[string]any{"status": "SUCCESS"}, tc.data)
			assert.Equal(t, map[string]any{"seconds": tc.want}, result)
		})
	}
	assert.Empty(t, klongCallObject(t, plugin, "extractUsageOnComplete", task, map[string]any{"status": "FAILURE"}, map[string]any{"duration_seconds": 9}))
}

func TestKlongVideoUpscaleHostRejectsOutOfRangeCompletionFacts(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	adaptor := adaptors.New(plugin)
	adaptor.Init(&relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://klong.invalid/v1"},
	})
	task := &model.Task{
		TaskID:     "public_upscale",
		Properties: model.Properties{OriginModelName: "Upscale-Alias", UpstreamModelName: "视频超分"},
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: "upstream_job",
			PluginState:    []byte(`{"klong_partner":{"usage":{"billing":"per_second_only","seconds":1}}}`),
		},
	}
	response := &http.Response{StatusCode: http.StatusOK}
	aboveLimit := []byte(`{"id":"upstream_job","status":"completed","duration_seconds":3600.1}`)
	completed, err := adaptor.ParseTaskResult(task, response, aboveLimit)
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusSuccess), completed.Status)
	assert.Empty(t, completed.UsageFacts, "host must retain frozen usage after rejecting the completion fact")

	validAlternative := []byte(`{"id":"upstream_job","status":"completed","duration_seconds":3600.1,"usage":{"duration_seconds":7.2}}`)
	completed, err = adaptor.ParseTaskResult(task, response, validAlternative)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"seconds": float64(7)}, completed.UsageFacts)
}

func TestKlongVideoUpscaleRendersMeasuredSeconds(t *testing.T) {
	const jobID = "upstream_job"
	plugin := loadKlongPartnerPlugin(t)
	for _, tc := range []struct {
		name, model        string
		duration, expected any
	}{
		{name: "unrounded upstream duration", model: "视频超分", duration: 4.75, expected: 4.75},
		{name: "missing duration", model: "视频超分"},
		{name: "invalid duration", model: "视频超分", duration: 3600.5},
		{name: "ordinary model", model: "Future-MiX", duration: 4.75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := map[string]any{"model": "Alias", "upstreamModel": tc.model, "requestBody": map[string]any{}}
			submit := klongCallObject(t, plugin, "parseSubmitResponse", ctx, map[string]any{"body": map[string]any{"id": jobID}})
			data := map[string]any{"id": jobID, "status": "completed"}
			if tc.duration != nil {
				data["duration_seconds"] = tc.duration
			}
			result := klongCallObject(t, plugin, "parseTaskResult", map[string]any{"taskId": jobID, "state": submit["state"]}, data)
			assert.Equal(t, "SUCCESS", result["status"])
			encoded, err := common.Marshal(result["taskData"])
			require.NoError(t, err)
			response, err := adaptors.New(plugin).ConvertToOpenAIVideo(&model.Task{
				TaskID: "task_public", Status: model.TaskStatusSuccess, Data: encoded,
				Properties: model.Properties{OriginModelName: "Alias", UpstreamModelName: tc.model},
			})
			require.NoError(t, err)
			var rendered map[string]any
			require.NoError(t, common.Unmarshal(response, &rendered))
			assert.Equal(t, "Alias", rendered["model"])
			assert.Equal(t, "/v1/videos/task_public/content", rendered["video_url"])
			if tc.expected == nil {
				assert.NotContains(t, rendered, "duration_seconds")
				return
			}
			assert.Equal(t, tc.expected, rendered["duration_seconds"])
			settled := klongCallObject(t, plugin, "extractUsageOnComplete", map[string]any{"state": submit["state"]}, result, rendered)
			assert.Equal(t, float64(5), settled["seconds"])
		})
	}
}

func TestKlongMuseVideoNeverRefundsOnHardcodedShortUpstreamSeconds(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	for _, requested := range []float64{15, 30} {
		t.Run(fmt.Sprintf("requested_%gs", requested), func(t *testing.T) {
			ctx := map[string]any{
				"model":         "muse-video",
				"upstreamModel": "muse-video",
				"requestBody": map[string]any{
					"model":      "muse-video",
					"prompt":     "test video",
					"seconds":    requested,
					"resolution": "720p",
				},
			}
			submit := klongCallObject(t, plugin, "parseSubmitResponse", ctx, map[string]any{
				"statusCode": 200,
				"body":       map[string]any{"id": "task_muse_upstream", "status": "queued"},
			})
			task := map[string]any{"state": submit["state"]}
			completed := map[string]any{
				"id":               "task_muse_upstream",
				"status":           "completed",
				"seconds":          "4",
				"duration_seconds": 4,
				"resolution":       "720p",
				"usage":            map[string]any{"seconds": 4, "state": "final", "version": 1},
			}
			settled := klongCallObject(t, plugin, "extractUsageOnComplete", task, map[string]any{"status": "SUCCESS"}, completed)
			assert.Equal(t, requested, settled["seconds"])
			assert.Equal(t, "720P", settled["resolution"])
			assert.Empty(t, klongCallObject(t, plugin, "extractUsageOnComplete", task, map[string]any{"status": "FAILURE"}, completed))
		})
	}
}
