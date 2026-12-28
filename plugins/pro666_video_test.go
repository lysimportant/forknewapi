package plugins_test

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/pluginkit"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	pro666Key     = "pro666-video"
	pro666BaseURL = "https://api.pro666.top"
	pro666APIKey  = "pro666-fixture-only"
	pro666Model   = "Future-MiXeD-ViDeO.v3"
)

func pro666Plugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get(pro666Key)
	require.True(t, ok)
	return plugin
}

func pro666Driver(t *testing.T, plugin *jsplugin.LoadedPlugin, model, upstream string, body map[string]any) map[string]any {
	t.Helper()
	var intent struct {
		Kind        string         `json:"kind"`
		Model       string         `json:"model"`
		Action      string         `json:"action"`
		RequestBody map[string]any `json:"requestBody"`
	}
	err := plugin.Engine.CallPathInto(t.Context(), &intent, "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"model": model, "upstreamModel": upstream, "body": map[string]any{"kind": "json", "value": body},
	})
	require.NoError(t, err)
	require.Equal(t, "submit", intent.Kind)
	assert.Equal(t, model, intent.Model)
	return map[string]any{
		"baseUrl": plugin.Meta.BaseURL, "apiKey": pro666APIKey, "publicTaskId": "task_gateway_fixture",
		"model": model, "upstreamModel": upstream, "requestBody": intent.RequestBody, "action": intent.Action,
	}
}

func TestPro666VideoChannelDiscovery(t *testing.T) {
	plugin := pro666Plugin(t)
	assert.Equal(t, pro666BaseURL, plugin.Meta.BaseURL)
	assert.Equal(t, "channel", plugin.Meta.ModelRouting)
	assert.Empty(t, plugin.Meta.Models)
	require.NotNil(t, plugin.Meta.ModelDiscovery)
	assert.Equal(t, "openai", plugin.Meta.ModelDiscovery.Protocol)
	assert.Equal(t, "/v1/models", plugin.Meta.ModelDiscovery.Path)
	assert.Empty(t, plugin.Meta.ModelDiscovery.ModelTypes)

	ids := []string{pro666Model, "future-mixed-video.v3", "Video/New-A", "UnTyped-2K", "constructor", "__proto__"}
	for _, id := range ids {
		for _, model := range []string{id, "Local-Alias"} {
			upstream := ""
			if model != id {
				upstream = id
			}
			driver := pro666Driver(t, plugin, model, upstream, map[string]any{"model": model, "prompt": "x"})
			request, err := plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", driver)
			require.NoError(t, err, id)
			assert.Empty(t, request.Model, id)
			assert.Equal(t, id, request.Body.(map[string]any)["model"])
		}
	}
}

func TestPro666VideoRequestsAndBilling(t *testing.T) {
	plugin := pro666Plugin(t)
	const first = "https://media.example/first.png"
	const last = "https://media.example/last.png"
	const image = "https://media.example/reference.png"
	const video = "https://media.example/reference.mp4"
	const audio = "https://media.example/reference.wav"
	const controlAudio = "https://media.example/control.wav"

	schema := plugin.Meta.UsageSchema
	require.True(t, billing_setting.IsUnifiedVideoUsageSchema(schema))
	require.Len(t, schema, 7)
	assert.Empty(t, plugin.Meta.UsageProfiles)
	assert.Equal(t, []string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"}, schema["resolution"].Enum)
	var exampleTiers []any
	for _, example := range plugin.Meta.UsageExamples {
		assert.Len(t, example.Facts, len(schema))
		exampleTiers = append(exampleTiers, example.Facts["resolution"])
	}
	assert.ElementsMatch(t, schema["resolution"].Enum, exampleTiers)

	for _, tc := range []struct {
		name, model, upstream, prompt string
		fields                        map[string]any
		wantAction                    string
		wantBody                      map[string]any
		wantFacts                     string
	}{
		{
			name: "single-character prompt with generic defaults", model: pro666Model, prompt: "光",
			wantAction: "text_to_video", wantBody: map[string]any{"duration": 5, "resolution": "720p"},
			wantFacts: `{"count":1,"seconds":5,"resolution":"720P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
		},
		{
			name: "long verbatim prompt and vendor duration range", model: "sd2.5-720p", prompt: "  " + strings.Repeat("海面微光", 2500) + "  ",
			fields: map[string]any{"duration": 10}, wantAction: "text_to_video", wantBody: map[string]any{"duration": 10},
			wantFacts: `{"count":1,"seconds":10,"resolution":"720P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
		},
		{
			name: "frame aliases with the documented five-second variant", model: "sd2.5-720p", prompt: "过渡",
			fields:     map[string]any{"seconds": "5", "ratio": "9:16", "first_frame": first, "lastFrameUrl": last, "generate_audio": false},
			wantAction: "image_to_video", wantBody: map[string]any{"duration": 5, "aspect_ratio": "9:16", "first_image": first, "last_image": last, "generateAudio": false},
			wantFacts: `{"count":1,"seconds":5,"resolution":"720P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
		},
		{
			name: "Canvas references and upstream aliases", model: pro666Model, prompt: "参考 @Image1 和 @Video1，配合 @Audio1",
			fields: map[string]any{"metadata": map[string]any{
				"ratio": "adaptive", "duration": "8", "resolution": "1440p", "omni_reference_task_type": "reference",
				"content": []any{
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": image}},
					map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]any{"url": video}},
					map[string]any{"type": "audio_url", "role": "reference_audio", "audio_url": map[string]any{"url": audio}},
					map[string]any{"type": "audio_url", "role": "control_audio", "audio_url": map[string]any{"url": controlAudio}},
				},
			}},
			wantAction: "reference_to_video", wantBody: map[string]any{"duration": 8, "resolution": "2k", "images": []any{image}, "videos": []any{video}, "audios": []any{audio}},
			wantFacts: `{"count":1,"seconds":8,"resolution":"2K","input_images":1,"input_videos":1,"input_audios":1,"input_video_seconds":0}`,
		},
		{
			name: "top-level reference aliases", model: pro666Model, prompt: "参考 @Image1",
			fields:     map[string]any{"reference_image_urls": []any{image}, "video_refs": []any{video}, "audio_urls": []any{audio}},
			wantAction: "reference_to_video", wantBody: map[string]any{"images": []any{image}, "videos": []any{video}, "audios": []any{audio}},
			wantFacts: `{"count":1,"seconds":5,"resolution":"720P","input_images":1,"input_videos":1,"input_audios":1,"input_video_seconds":0}`,
		},
		{
			name: "documented fixed duration after channel mapping", model: "Local-Fixed-Alias", upstream: "sd2-903-720p", prompt: "镜头平移",
			wantAction: "text_to_video", wantBody: map[string]any{"duration": 15},
			wantFacts: `{"count":1,"seconds":15,"resolution":"720P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
		},
		{
			name: "documented default resolution after channel mapping", model: "Local-Alias", upstream: "seedance-2.5-gz", prompt: "镜头平移",
			wantAction: "text_to_video", wantBody: map[string]any{"duration": 5, "resolution": "480p"},
			wantFacts: `{"count":1,"seconds":5,"resolution":"480P","input_images":0,"input_videos":0,"input_audios":0,"input_video_seconds":0}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{"model": tc.model, "prompt": tc.prompt}
			maps.Copy(body, tc.fields)
			driver := pro666Driver(t, plugin, tc.model, "", body)
			driver["upstreamModel"] = tc.upstream
			assert.Equal(t, tc.wantAction, driver["action"])
			request, err := plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", driver)
			require.NoError(t, err)
			assert.Equal(t, http.MethodPost, request.Method)
			assert.Equal(t, pro666BaseURL+"/v1/videos", request.URL)
			assert.Equal(t, "Bearer "+pro666APIKey, request.Headers["Authorization"])
			assert.Equal(t, "application/json; charset=utf-8", request.Headers["Content-Type"])
			assert.Equal(t, driver["publicTaskId"], request.Headers["Idempotency-Key"])
			assert.True(t, request.NoRetry)
			payload, ok := request.Body.(map[string]any)
			require.True(t, ok)
			wantModel := tc.model
			if tc.upstream != "" {
				wantModel = tc.upstream
			}
			assert.Equal(t, wantModel, payload["model"])
			assert.True(t, tc.prompt == payload["prompt"], "upstream prompt changed")
			for key, want := range tc.wantBody {
				assert.JSONEq(t, mustJSON(t, want), mustJSON(t, payload[key]), key)
			}
			assert.NotEqual(t, "adaptive", payload["aspect_ratio"])
			assert.NotContains(t, payload, "metadata")
			facts, err := plugin.CallUsage(t.Context(), "extractUsage", driver)
			require.NoError(t, err)
			assert.JSONEq(t, tc.wantFacts, mustJSON(t, facts))
		})
	}

	tooMany := make([]any, 129)
	for i := range tooMany {
		tooMany[i] = image
	}
	for _, tc := range []struct {
		name, model string
		fields      map[string]any
	}{
		{"negative duration", pro666Model, map[string]any{"duration": -1}},
		{"duration beyond host limit in metadata", pro666Model, map[string]any{"metadata": map[string]any{"seconds": 3601}}},
		{"duration beyond the provider range", "sd2.5-720p", map[string]any{"duration": 31}},
		{"duration outside the provider fixed value", "sd2-903-720p", map[string]any{"seconds": 5}},
		{"reference count beyond host limit", pro666Model, map[string]any{"reference_images": tooMany}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.fields["model"], tc.fields["prompt"] = tc.model, "光"
			var intent map[string]any
			err := plugin.Engine.CallPathInto(t.Context(), &intent, "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
				"model": tc.model, "upstreamModel": tc.model, "body": map[string]any{"kind": "json", "value": tc.fields},
			})
			if err == nil {
				_, err = plugin.CallUsage(t.Context(), "extractUsage", map[string]any{
					"model": tc.model, "upstreamModel": tc.model, "requestBody": intent["requestBody"], "usagePurpose": "facts",
				})
			}
			require.Error(t, err)
		})
	}
}

func TestPro666VideoTaskLifecycle(t *testing.T) {
	plugin := pro666Plugin(t)
	const id = "task_upstream_fixture"
	const publicID = "task_gateway_fixture"
	const signedURL = "https://media.pro666.top/generated/fixture.mp4?signature=fixture-only"
	driver := map[string]any{"apiKey": pro666APIKey, "baseUrl": pro666BaseURL, "model": pro666Model, "publicTaskId": publicID}
	accepted, err := plugin.CallParseSubmitResponse(t.Context(), driver, pluginkit.SubmitResponse{
		StatusCode: http.StatusOK, Body: map[string]any{"id": id, "task_id": id, "status": "queued", "progress": 0},
	})
	require.NoError(t, err)
	require.Equal(t, id, accepted.TaskID)
	assert.Nil(t, accepted.Immediate)

	query := map[string]any{"baseUrl": pro666BaseURL, "apiKey": pro666APIKey, "model": pro666Model, "taskId": accepted.TaskID, "publicTaskId": publicID}
	request, err := plugin.CallRequestDescriptor(t.Context(), "buildQueryRequest", query)
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, request.Method)
	assert.Equal(t, pro666BaseURL+"/v1/videos/"+id, request.URL)
	assert.Equal(t, "Bearer "+pro666APIKey, request.Headers["Authorization"])
	for _, tc := range []struct{ upstream, status string }{{"processing", "IN_PROGRESS"}, {"not-a-real-status", "UNKNOWN"}} {
		result, err := plugin.CallParseTaskResult(t.Context(), query, map[string]any{
			"id": id, "task_id": "vid_internal_fixture", "status": tc.upstream, "progress": 67,
		}, map[string]any{"status": http.StatusOK})
		require.NoError(t, err)
		assert.Equal(t, tc.status, result.Status)
		if tc.upstream == "processing" {
			assert.Equal(t, "67%", result.Progress)
		}
	}

	completed := map[string]any{
		"id": id, "task_id": "vid_internal_fixture", "status": "completed", "progress": 100, "duration": 12, "resolution": "1088p",
		"data": []any{map[string]any{"url": signedURL}}, "usage": map[string]any{"reference_video_seconds": 3.5},
	}
	result, err := plugin.CallParseTaskResult(t.Context(), query, completed, map[string]any{"status": http.StatusOK})
	require.NoError(t, err)
	require.Equal(t, "SUCCESS", result.Status)
	assert.Equal(t, "100%", result.Progress)
	settlement, err := plugin.CallUsage(t.Context(), "extractUsageOnComplete", query, map[string]any{"status": result.Status}, completed)
	require.NoError(t, err)
	assert.EqualValues(t, 12, settlement["seconds"])
	assert.Equal(t, "1080P", settlement["resolution"])
	assert.EqualValues(t, 3.5, settlement["input_video_seconds"])
	invalid := map[string]any{"duration": 3601, "resolution": "unrecognized", "usage": map[string]any{"reference_video_seconds": -1}}
	settlement, err = plugin.CallUsage(t.Context(), "extractUsageOnComplete", query, map[string]any{"status": result.Status}, invalid)
	require.NoError(t, err)
	for _, field := range []string{"seconds", "resolution", "input_video_seconds"} {
		assert.NotContains(t, settlement, field, "the host retains the reserved value for invalid usage")
	}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		content, err := plugin.CallRequestDescriptor(t.Context(), "buildContentRequest", map[string]any{
			"baseUrl": pro666BaseURL, "apiKey": pro666APIKey, "taskId": publicID, "upstreamTaskId": id, "artifactKey": "video", "data": completed,
			"clientRequest": map[string]any{"method": method},
		})
		require.NoError(t, err)
		assert.Equal(t, method, content.Method)
		assert.Equal(t, pro666BaseURL+"/v1/videos/"+id+"/content", content.URL)
		assert.Equal(t, "Bearer "+pro666APIKey, content.Headers["Authorization"])
		assert.False(t, content.Credentialless)
	}
	var rendered map[string]any
	presenter := map[string]any{"model": pro666Model}
	err = plugin.Engine.CallPathInto(t.Context(), &rendered, "protocols", []string{"openai_video", "render"}, presenter, map[string]any{
		"task_id": publicID, "status": "SUCCESS", "data": completed,
	})
	require.NoError(t, err)
	assert.Equal(t, "/v1/videos/"+publicID+"/content", rendered["url"])
	assert.NotContains(t, mustJSON(t, rendered), signedURL)

	const rejection = "参考视频格式不支持"
	const rawReason = rejection + " http://media.example/a " + signedURL + " Bearer fixture-bearer sk-fixture-secret"
	failure := map[string]any{"status": "failed", "error": map[string]any{
		"message": rawReason + " " + pro666APIKey,
	}}
	result, err = plugin.CallParseTaskResult(t.Context(), query, failure, map[string]any{"status": http.StatusOK})
	require.NoError(t, err)
	assert.Equal(t, "FAILURE", result.Status)
	assert.Contains(t, result.Reason, rejection)
	var renderedFailure map[string]any
	err = plugin.Engine.CallPathInto(t.Context(), &renderedFailure, "protocols", []string{"openai_video", "render"}, presenter, map[string]any{
		"task_id": publicID, "status": "FAILURE", "fail_reason": rawReason,
	})
	require.NoError(t, err)
	publicFailure := mustJSON(t, renderedFailure)
	assert.Contains(t, publicFailure, rejection)
	_, err = plugin.CallParseSubmitResponse(t.Context(), driver, pluginkit.SubmitResponse{StatusCode: http.StatusOK, Body: failure})
	require.ErrorContains(t, err, rejection)
	for _, token := range []string{"http://", "https://", "fixture-bearer", "sk-fixture-secret", pro666APIKey} {
		assert.NotContains(t, result.Reason, token)
		assert.NotContains(t, publicFailure, token)
		assert.NotContains(t, err.Error(), token)
	}
}
