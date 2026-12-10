package plugins_test

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const image2ProBaseURL = "https://api.image2pro.top/v1"

func loadImage2ProVideoPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("image2pro-video")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "image2pro-video"})
	require.NoError(t, err)
	return plugin
}

func image2ProCallObject(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) map[string]any {
	t.Helper()
	value := image2ProCall(t, plugin, name, args...)
	var object map[string]any
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	require.NoError(t, common.Unmarshal(encoded, &object))
	return object
}

func image2ProCall(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), name, args...)
	require.NoError(t, err)
	return value
}

func image2ProSubmitContext(model string, body map[string]any) map[string]any {
	return map[string]any{
		"model": model, "upstreamModel": model, "baseUrl": image2ProBaseURL,
		"apiKey": "fixture-only", "publicTaskId": "abcdef0123456789",
		"requestBody": body,
	}
}

func TestImage2ProVideoPluginContract(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	assert.Equal(t, []string{"Seedance2.0", "无限制-MAX-Video"}, plugin.Meta.Models)
	assert.Equal(t, "channel", plugin.Meta.ModelRouting)
	assert.Equal(t, []jsplugin.ProtocolClaim{{Name: "openai_video"}}, plugin.Meta.Protocols)
	require.NotNil(t, plugin.Meta.ModelDiscovery)
	assert.Empty(t, plugin.Meta.ModelDiscovery.ModelTypes)
	assert.Equal(t, "Video generation unit price", plugin.Meta.UsageSchema["count"].Description["en"])
	assert.Equal(t, "second", plugin.Meta.UsageSchema["seconds"].Unit)
	assert.Equal(t, []string{"480P", "720P", "768P", "1080P", "2K", "4K"}, plugin.Meta.UsageSchema["resolution"].Enum)
	assert.Equal(t, "Input image unit price", plugin.Meta.UsageSchema["input_images"].Description["en"])
	assert.Equal(t, "count", plugin.Meta.UsageSchema["input_audios"].Unit)
	assert.Empty(t, plugin.Meta.UsageProfiles)
	require.NotEmpty(t, plugin.Meta.UsageExamples)
	for _, example := range plugin.Meta.UsageExamples {
		assert.Len(t, example.Facts, len(plugin.Meta.UsageSchema))
	}

	registry := jsplugin.NewRegistry()
	source, err := plugins.Source("image2pro-video")
	require.NoError(t, err)
	registered, err := registry.RegisterFactory(source, jsplugin.Options{Key: "image2pro-video"})
	require.NoError(t, err)
	assert.NotNil(t, registered)
	binding, found := registry.Generation().LookupPluginEndpoint("POST", "/v1/videos", "image2pro-video")
	require.True(t, found)
	assert.NotNil(t, binding)
	for _, model := range plugin.Meta.Models {
		_, globallyBound := registry.Generation().LookupEndpoint("POST", "/v1/videos", model)
		assert.False(t, globallyBound, model)
	}
	_, found = registry.Generation().LookupPluginEndpoint("POST", "/v1/responses", "image2pro-video")
	assert.False(t, found)
}

func TestImage2ProVideoBuildRequests(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	maxBody := map[string]any{
		"prompt": "a slow camera move", "duration": 8, "ratio": "16:9", "size": "720P",
		"first_frame": "https://cdn.example/start.png", "last_frame": "https://cdn.example/end.png", "seed": 7,
	}
	request := image2ProCallObject(t, plugin, "buildSubmitRequest", image2ProSubmitContext("无限制-MAX-Video", maxBody))
	assert.Equal(t, image2ProBaseURL+"/videos", request["url"])
	assert.Equal(t, true, request["noRetry"])
	headers := request["headers"].(map[string]any)
	assert.Equal(t, "Bearer fixture-only", headers["Authorization"])
	assert.Equal(t, "abcdef0123456789", headers["Idempotency-Key"])
	assert.JSONEq(t, `{"model":"无限制-MAX-Video","prompt":"a slow camera move","duration":8,"ratio":"16:9","mode":"keyframe","first_frame":"https://cdn.example/start.png","last_frame":"https://cdn.example/end.png","seed":7,"size":"720P","client_request_id":"abcdef0123456789"}`, mustJSON(t, request["body"]))

	seedanceBody := map[string]any{"prompt": "a city at night", "duration": 6, "first_frame": "https://cdn.example/start.png"}
	seedance := image2ProCallObject(t, plugin, "buildSubmitRequest", image2ProSubmitContext("Seedance2.0", seedanceBody))
	assert.JSONEq(t, `{"model":"Seedance2.0","prompt":"a city at night","duration":6,"images":["https://cdn.example/start.png"],"client_request_id":"abcdef0123456789"}`, mustJSON(t, seedance["body"]))

	_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", image2ProSubmitContext("无限制-MAX-Video", map[string]any{"prompt": "x", "duration": 8, "first_frame": "https://cdn.example/a.png", "images": []any{"https://cdn.example/b.png"}}))
	require.ErrorContains(t, err, "cannot be mixed")
	_, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", image2ProSubmitContext("Seedance2.0", map[string]any{"prompt": "x", "last_frame": "https://cdn.example/a.png"}))
	require.ErrorContains(t, err, "last_frame")
	for _, n := range []any{true, []any{1}, 0, 2, 1.5, 1e20} {
		_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", image2ProSubmitContext("Seedance2.0", map[string]any{"prompt": "x", "n": n}))
		require.ErrorContains(t, err, "n only supports")
	}
}

func TestImage2ProVideoProtocolAndTaskResults(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	decodedValue, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"model": "Seedance2.0", "upstreamModel": "Seedance2.0",
		"body": map[string]any{"kind": "json", "value": map[string]any{"prompt": "a cat", "duration": 5}},
	})
	require.NoError(t, err)
	decodedJSON, err := common.Marshal(decodedValue)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, common.Unmarshal(decodedJSON, &decoded))
	assert.Equal(t, "submit", decoded["kind"])
	assert.Equal(t, "text_to_video", decoded["action"])

	for _, status := range []string{"queued", "in_progress", "processing", "completed", "failed"} {
		body := map[string]any{"id": "abcdef0123456789", "status": status}
		if status == "completed" {
			body["url"] = "https://cdn.example/video.mp4"
		}
		if status == "failed" {
			body["error"] = map[string]any{"message": "Bearer sk-secret-value"}
		}
		result := image2ProCallObject(t, plugin, "parseTaskResult", map[string]any{"apiKey": "sk-secret-value"}, body)
		want := map[string]string{"queued": "QUEUED", "in_progress": "IN_PROGRESS", "processing": "IN_PROGRESS", "completed": "SUCCESS", "failed": "FAILURE"}[status]
		assert.Equal(t, want, result["status"])
		if reason, ok := result["reason"].(string); ok {
			assert.NotContains(t, reason, "sk-secret-value")
		}
	}
	_, err = plugin.Engine.Call(t.Context(), "parseSubmitResponse", map[string]any{}, map[string]any{"statusCode": 202, "body": map[string]any{"id": "short", "status": "processing"}})
	require.Error(t, err)
	_, err = plugin.Engine.Call(t.Context(), "parseSubmitResponse", map[string]any{}, map[string]any{"statusCode": 202, "body": map[string]any{"id": "abcdef0123456789", "status": "completed"}})
	require.ErrorContains(t, err, "completed video URL")

	query := image2ProCallObject(t, plugin, "buildQueryRequest", map[string]any{"baseUrl": image2ProBaseURL, "taskId": "abcdef0123456789"})
	assert.Equal(t, image2ProBaseURL+"/videos/abcdef0123456789", query["url"])
	artifact := image2ProCall(t, plugin, "listArtifacts", map[string]any{"status": "SUCCESS", "data": map[string]any{"url": "https://cdn.example/video.mp4"}})
	assert.JSONEq(t, `[{"key":"video","type":"video","mimeType":"video/mp4"}]`, mustJSON(t, artifact))
	content := image2ProCallObject(t, plugin, "buildContentRequest", map[string]any{"artifactKey": "video", "data": map[string]any{"url": "https://cdn.example/video.mp4"}, "clientRequest": map[string]any{"method": "GET"}, "apiKey": "fixture-only"})
	assert.Equal(t, true, content["credentialless"])
	assert.NotContains(t, content, "headers")
	for _, url := range []string{"http://cdn.example/video.mp4", "https://", "https://user:password@cdn.example/video.mp4", "https://cdn.example/video.mp4 bad"} {
		result := image2ProCallObject(t, plugin, "parseTaskResult", map[string]any{}, map[string]any{"status": "completed", "url": url})
		assert.Equal(t, "UNKNOWN", result["status"])
	}
	for _, body := range []map[string]any{
		{"status": "completed", "output": []any{map[string]any{"url": "https://cdn.example/output.mp4"}}},
		{"status": "completed", "metadata": map[string]any{"url": "https://cdn.example/output.mp4"}},
	} {
		result := image2ProCallObject(t, plugin, "parseTaskResult", map[string]any{}, body)
		assert.Equal(t, "SUCCESS", result["status"])
		assert.Equal(t, "https://cdn.example/output.mp4", result["url"])
		content := image2ProCallObject(t, plugin, "buildContentRequest", map[string]any{"artifactKey": "video", "data": body, "clientRequest": map[string]any{"method": "GET"}})
		assert.Equal(t, "https://cdn.example/output.mp4", content["url"])
		assert.Equal(t, true, content["credentialless"])
	}
}

func TestImage2ProChannelVideoRequests(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	for _, tc := range []struct {
		name, model, body, want string
	}{
		{"opaque model without defaults", "catalog-video-2027", `{"prompt":"animate"}`, `{"model":"catalog-video-2027","prompt":"animate","client_request_id":"abcdef0123456789"}`},
		{"Veo native frame roles", "Veo-3.1-Quality", `{"prompt":"animate","duration":"8s","aspect_ratio":"16:9","resolution":"1080p","seed":0,"reference_images":[{"url":"https://cdn.example/first.png","role":"first_frame"},{"url":"https://cdn.example/last.png","role":"last_frame"}]}`, `{"model":"Veo-3.1-Quality","prompt":"animate","duration":8,"aspect_ratio":"16:9","resolution":"1080p","seed":0,"reference_images":[{"url":"https://cdn.example/first.png","role":"first_frame"},{"url":"https://cdn.example/last.png","role":"last_frame"}],"client_request_id":"abcdef0123456789"}`},
		{"Omni native size", "Omni-1.2-flash", `{"prompt":"animate","seconds":"8","ratio":"16:9","size":"1280x720","images":["https://cdn.example/image.png"]}`, `{"model":"Omni-1.2-flash","prompt":"animate","duration":8,"ratio":"16:9","size":"1280x720","images":["https://cdn.example/image.png"],"client_request_id":"abcdef0123456789"}`},
		{"native video object", "无限制-MiniMax-H3-特惠", `{"prompt":"animate","videos":[{"url":"https://cdn.example/reference.mp4","start_seconds":0,"require_audio":false}]}`, `{"model":"无限制-MiniMax-H3-特惠","prompt":"animate","videos":[{"url":"https://cdn.example/reference.mp4","start_seconds":0,"require_audio":false}],"client_request_id":"abcdef0123456789"}`},
		{"Veo native extension", "Veo-3.1-Fast", `{"prompt":"animate","duration":8,"resolution":"720p","reference_videos":["extend://fixture-media-id"]}`, `{"model":"Veo-3.1-Fast","prompt":"animate","duration":8,"resolution":"720p","reference_videos":["extend://fixture-media-id"],"client_request_id":"abcdef0123456789"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			require.NoError(t, common.UnmarshalJsonStr(tc.body, &body))
			decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"model": "local-video-alias", "upstreamModel": tc.model,
				"body": map[string]any{"kind": "json", "value": body},
			})
			require.NoError(t, err)
			var intent map[string]any
			require.NoError(t, common.UnmarshalJsonStr(mustJSON(t, decoded), &intent))
			assert.Equal(t, "local-video-alias", intent["model"])
			ctx := image2ProSubmitContext(tc.model, intent["requestBody"].(map[string]any))
			ctx["model"] = "local-video-alias"
			request := image2ProCallObject(t, plugin, "buildSubmitRequest", ctx)
			assert.JSONEq(t, tc.want, mustJSON(t, request["body"]))
		})
	}
	decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"model": "catalog-video-2027", "body": map[string]any{
			"kind": "form", "fields": map[string]any{
				"prompt": []string{"animate"}, "reference_videos": []string{`["extend://fixture-media-id"]`},
			},
		},
	})
	require.NoError(t, err)
	var intent map[string]any
	require.NoError(t, common.UnmarshalJsonStr(mustJSON(t, decoded), &intent))
	request := image2ProCallObject(t, plugin, "buildSubmitRequest", image2ProSubmitContext("catalog-video-2027", intent["requestBody"].(map[string]any)))
	assert.JSONEq(t, `{"model":"catalog-video-2027","prompt":"animate","reference_videos":["extend://fixture-media-id"],"client_request_id":"abcdef0123456789"}`, mustJSON(t, request["body"]))
}

func TestImage2ProChannelVideoValidation(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	for _, body := range []map[string]any{
		{"duration": 0}, {"duration": -1}, {"duration": 3601}, {"duration": 8.5}, {"duration": "8x"}, {"duration": true},
		{"duration": 8, "seconds": 9}, {"metadata": map[string]any{"duration": 3601}},
		{"n": 0}, {"n": 2}, {"n": 1.5}, {"n": true}, {"unrecognized_field": "value"},
	} {
		t.Run(mustJSON(t, body), func(t *testing.T) {
			body["prompt"] = "animate"
			_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", image2ProSubmitContext("catalog-video-2027", body))
			require.Error(t, err)
		})
	}
	images := make([]any, 129)
	for i := range images {
		images[i] = "https://cdn.example/reference.png"
	}
	_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", image2ProSubmitContext("catalog-video-2027", map[string]any{"prompt": "animate", "images": images}))
	require.Error(t, err)
	request := image2ProCallObject(t, plugin, "buildSubmitRequest", image2ProSubmitContext("catalog-video-2027", map[string]any{"prompt": "animate", "duration": 3600, "n": 1, "seed": 0, "images": images[:128]}))
	assert.Equal(t, float64(3600), request["body"].(map[string]any)["duration"])
	assert.Equal(t, float64(0), request["body"].(map[string]any)["seed"])
}

func TestImage2ProChannelVideoUsage(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	for _, tc := range []struct {
		name, body string
		want       map[string]any
	}{
		{"without duration", `{"prompt":"animate"}`, map[string]any{"count": float64(1), "input_images": float64(0), "input_videos": float64(0), "input_audios": float64(0), "input_video_seconds": float64(0)}},
		{"requested duration and resolution", `{"prompt":"animate","duration":8,"size":"1280x720"}`, map[string]any{"count": float64(1), "seconds": float64(8), "resolution": "720P", "input_images": float64(0), "input_videos": float64(0), "input_audios": float64(0), "input_video_seconds": float64(0)}},
		{"frame roles are not references", `{"prompt":"animate","reference_images":[{"url":"https://cdn.example/first.png","role":"first_frame"},{"url":"https://cdn.example/last.png","role":"last_frame"}]}`, map[string]any{"count": float64(1), "input_images": float64(0), "input_videos": float64(0), "input_audios": float64(0), "input_video_seconds": float64(0)}},
		{"submitted reference counts", `{"prompt":"animate","reference_images":["https://cdn.example/reference.png"],"audios":["https://cdn.example/reference.mp3"],"videos":[{"url":"https://cdn.example/reference.mp4","start_seconds":0,"require_audio":false}]}`, map[string]any{"count": float64(1), "input_images": float64(1), "input_videos": float64(1), "input_audios": float64(1), "input_video_seconds": float64(0)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			require.NoError(t, common.UnmarshalJsonStr(tc.body, &body))
			usage := image2ProCallObject(t, plugin, "extractUsage", image2ProSubmitContext("catalog-video-2027", body))
			assert.Equal(t, tc.want, usage)
		})
	}
	assert.Nil(t, image2ProCall(t, plugin, "extractUsageOnComplete", map[string]any{"state": map[string]any{"model": "Omni-1.2-flash"}}, map[string]any{"status": "SUCCESS"}, map[string]any{"duration": 15}))
	for _, tc := range []struct {
		name, body, want string
	}{
		{"bounded reference usage", `{"duration":15,"usage":{"reference_image_count":2,"reference_video_count":1,"reference_audio_count":0,"reference_video_seconds":"8.5","input_seconds":99}}`, `{"input_images":2,"input_videos":1,"input_audios":0,"input_video_seconds":8.5}`},
		{"invalid values retain submitted facts", `{"usage":{"reference_image_count":129,"reference_video_count":1.5,"reference_audio_count":false,"reference_video_seconds":3601,"input_seconds":-1}}`, `null`},
		{"valid duration fallback", `{"usage":{"reference_video_seconds":"invalid","input_seconds":"9.5","input_images":10}}`, `{"input_video_seconds":9.5}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			require.NoError(t, common.UnmarshalJsonStr(tc.body, &body))
			usage := image2ProCall(t, plugin, "extractUsageOnComplete", map[string]any{"state": map[string]any{"model": "catalog-video-2027"}}, map[string]any{"status": "SUCCESS"}, body)
			assert.JSONEq(t, tc.want, mustJSON(t, usage))
		})
	}
}

func TestImage2ProVideoUsage(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	max := image2ProCallObject(t, plugin, "extractUsage", image2ProSubmitContext("无限制-MAX-Video", map[string]any{"prompt": "x", "duration": 8}))
	assert.Equal(t, map[string]any{"count": float64(1), "seconds": float64(8), "resolution": "720P", "input_images": float64(0), "input_videos": float64(0), "input_video_seconds": float64(0), "input_audios": float64(0)}, max)
	seedance := image2ProCallObject(t, plugin, "extractUsage", image2ProSubmitContext("Seedance2.0", map[string]any{"prompt": "x"}))
	assert.Equal(t, map[string]any{"count": float64(1), "input_images": float64(0), "input_videos": float64(0), "input_video_seconds": float64(0), "input_audios": float64(0)}, seedance)
	references := image2ProCallObject(t, plugin, "extractUsage", image2ProSubmitContext("无限制-MAX-Video", map[string]any{
		"prompt": "x", "duration": 8,
		"reference_images": []any{"https://cdn.example/a.png", "https://cdn.example/b.png"},
		"reference_audios": []any{"https://cdn.example/a.mp3"},
	}))
	assert.Equal(t, map[string]any{"count": float64(1), "seconds": float64(8), "resolution": "720P", "input_images": float64(2), "input_videos": float64(0), "input_video_seconds": float64(0), "input_audios": float64(1)}, references)
	ratioContext := image2ProSubmitContext("Seedance2.0", map[string]any{"prompt": "x"})
	ratioContext["usagePurpose"] = "billing_ratios"
	assert.Empty(t, image2ProCallObject(t, plugin, "extractUsage", ratioContext))
	for _, duration := range []any{nil, true, []any{8}, "", 0, 3, 13, 8.5, 1e20} {
		_, err := plugin.Engine.Call(t.Context(), "extractUsage", image2ProSubmitContext("无限制-MAX-Video", map[string]any{"prompt": "x", "duration": duration}))
		require.Error(t, err, "duration: %v", duration)
	}
	_, err := plugin.Engine.Call(t.Context(), "extractUsage", image2ProSubmitContext("无限制-MAX-Video", map[string]any{"prompt": "x"}))
	require.Error(t, err)
	for _, duration := range []any{nil, true, false, []any{8}, map[string]any{"duration": 8}, "", " \t ", 0, -1, 3, 13, 8.5, 1e20} {
		assert.Nil(t, image2ProCall(t, plugin, "extractUsageOnComplete", map[string]any{"state": map[string]any{"model": "无限制-MAX-Video"}}, map[string]any{"status": "SUCCESS"}, map[string]any{"duration": duration}))
		rendered, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "render"}, map[string]any{}, map[string]any{"task_id": "task_fixture", "status": "SUCCESS", "data": map[string]any{"duration": duration}})
		require.NoError(t, err)
		var response map[string]any
		require.NoError(t, common.UnmarshalJsonStr(mustJSON(t, rendered), &response))
		assert.NotContains(t, response, "duration")
	}
	for _, duration := range []any{6, "6", " 6 "} {
		assert.Equal(t, map[string]any{"seconds": float64(6)}, image2ProCallObject(t, plugin, "extractUsageOnComplete", map[string]any{"state": map[string]any{"model": "无限制-MAX-Video"}}, map[string]any{"status": "SUCCESS"}, map[string]any{"duration": duration}))
		rendered, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "render"}, map[string]any{}, map[string]any{"task_id": "task_fixture", "status": "SUCCESS", "data": map[string]any{"duration": duration}})
		require.NoError(t, err)
		var response map[string]any
		require.NoError(t, common.UnmarshalJsonStr(mustJSON(t, rendered), &response))
		assert.Equal(t, float64(6), response["duration"])
	}
	assert.Nil(t, image2ProCall(t, plugin, "extractUsageOnComplete", map[string]any{"state": map[string]any{"model": "Seedance2.0"}}, map[string]any{"status": "FAILURE"}, map[string]any{}))
}

func TestImage2ProCanvasVideoRequests(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{"canvas first frame", map[string]any{"prompt": "animate", "duration": 8, "seconds": "8", "resolution": "720p", "aspect_ratio": "16:9", "image": "https://cdn.example/start.png"}, `{"model":"无限制-MAX-Video","prompt":"animate","duration":8,"ratio":"16:9","size":"720P","mode":"keyframe","first_frame":"https://cdn.example/start.png","client_request_id":"abcdef0123456789"}`},
		{"metadata references", map[string]any{"prompt": "animate", "seconds": "8", "metadata": map[string]any{"content": []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/ref.png"}, "role": "reference_image"}, map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": "https://cdn.example/ref.mp3"}, "role": "reference_audio"}}}}, `{"model":"无限制-MAX-Video","prompt":"animate","duration":8,"mode":"reference","images":["https://cdn.example/ref.png"],"audios":["https://cdn.example/ref.mp3"],"client_request_id":"abcdef0123456789"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{"model": "canvas-alias", "upstreamModel": "无限制-MAX-Video", "body": map[string]any{"kind": "json", "value": tc.body}})
			require.NoError(t, err)
			encoded, err := common.Marshal(decoded)
			require.NoError(t, err)
			var intent map[string]any
			require.NoError(t, common.Unmarshal(encoded, &intent))
			assert.Equal(t, "canvas-alias", intent["model"])
			assert.Equal(t, "image_to_video", intent["action"])
			ctx := image2ProSubmitContext("无限制-MAX-Video", intent["requestBody"].(map[string]any))
			ctx["model"] = "canvas-alias"
			request := image2ProCallObject(t, plugin, "buildSubmitRequest", ctx)
			assert.JSONEq(t, tc.want, mustJSON(t, request["body"]))
		})
	}
	_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{"model": "Seedance2.0", "body": map[string]any{"kind": "multipart", "fields": map[string]any{"prompt": []string{"animate"}, "seconds": []string{"6"}}, "files": []any{map[string]any{"field": "image", "ref": "fixture"}}}})
	require.ErrorContains(t, err, "public HTTPS")
}

func TestImage2ProGatewayUpstreamLifecycle(t *testing.T) {
	plugin := loadImage2ProVideoPlugin(t)
	ctx := image2ProSubmitContext("无限制-MAX-Video", map[string]any{"prompt": "animate", "seconds": "8"})
	ctx["upstream"] = map[string]any{"kind": "new_api"}
	ctx["baseUrl"] = "https://gateway.example"
	request := image2ProCallObject(t, plugin, "buildSubmitRequest", ctx)
	assert.NotContains(t, request["body"].(map[string]any), "client_request_id")
	assert.Equal(t, "https://gateway.example/v1/videos", request["url"])
	for _, status := range []string{"queued", "in_progress", "completed", "failed"} {
		body := map[string]any{"id": "task_gateway_fixture", "status": status, "duration": 8}
		parsed := image2ProCallObject(t, plugin, "parseSubmitResponse", ctx, map[string]any{"statusCode": 202, "body": body})
		assert.Equal(t, "task_gateway_fixture", parsed["taskId"])
		if status == "completed" || status == "failed" {
			assert.Contains(t, parsed, "immediate")
		}
	}
	ctx["taskId"] = "task_gateway_fixture"
	query := image2ProCallObject(t, plugin, "buildQueryRequest", ctx)
	assert.Equal(t, "https://gateway.example/v1/videos/task_gateway_fixture", query["url"])
	ctx["upstreamTaskId"] = "task_gateway_fixture"
	ctx["artifactKey"] = "video"
	ctx["clientRequest"] = map[string]any{"method": "HEAD"}
	content := image2ProCallObject(t, plugin, "buildContentRequest", ctx)
	assert.Equal(t, "https://gateway.example/v1/videos/task_gateway_fixture/content", content["url"])
	assert.Equal(t, "HEAD", content["method"])
	assert.Equal(t, "Bearer fixture-only", content["headers"].(map[string]any)["Authorization"])
	assert.NotContains(t, content, "credentialless")
	ctx["upstreamTaskId"] = "../escape"
	_, err := plugin.Engine.Call(t.Context(), "buildContentRequest", ctx)
	require.Error(t, err)
	assert.Equal(t, "UNKNOWN", image2ProCallObject(t, plugin, "parseTaskResult", map[string]any{}, map[string]any{"status": "unrecognized"})["status"])
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}
