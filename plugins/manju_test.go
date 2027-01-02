package plugins_test

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func manjuObject(t *testing.T, value any) map[string]any {
	t.Helper()
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var object map[string]any
	require.NoError(t, common.Unmarshal(encoded, &object))
	return object
}

func TestManjuVideo(t *testing.T) {
	const model = "seedance-2.5"
	const baseURL = "https://manju.example"
	source, err := plugins.Source("manju")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: "manju"})
	require.NoError(t, err)

	t.Run("channel routing and unfiltered discovery", func(t *testing.T) {
		assert.Equal(t, "1.3.1", plugin.Meta.Version)
		assert.Equal(t, "channel", plugin.Meta.ModelRouting)
		assert.Empty(t, plugin.Meta.Models)
		binding, found := registry.Generation().LookupPluginEndpoint("POST", "/v1/videos", "manju")
		require.True(t, found)
		assert.Same(t, plugin, binding.Plugin)
		assert.Equal(t, "openai_video", binding.Protocol)
		require.NotNil(t, plugin.Meta.ModelDiscovery)
		assert.Nil(t, plugin.Meta.ModelDiscovery.ModelTypes)
		assert.Equal(t, "openai", plugin.Meta.ModelDiscovery.Protocol)
		assert.Equal(t, "/v1/models", plugin.Meta.ModelDiscovery.Path)
		assert.Len(t, plugin.Meta.UsageSchema, 7)
		assert.Empty(t, plugin.Meta.UsageProfiles)
		assert.Equal(t, []string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"}, plugin.Meta.UsageSchema["resolution"].Enum)
	})

	decodeModel := func(t *testing.T, model, upstream string, fields map[string]any) (map[string]any, error) {
		t.Helper()
		body := map[string]any{"model": model, "prompt": "海边的日落"}
		maps.Copy(body, fields)
		value, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
			"operation": "create", "model": model, "upstreamModel": upstream, "body": map[string]any{"kind": "json", "value": body},
		})
		if err != nil {
			return nil, err
		}
		intent := manjuObject(t, value)
		require.Equal(t, "submit", intent["kind"])
		require.Equal(t, model, intent["model"])
		return map[string]any{
			"model": model, "upstreamModel": upstream, "baseUrl": baseURL, "publicTaskId": "public-1",
			"apiKey": "fixture-only", "authHeader": "Bearer fixture-only", "usagePurpose": "facts",
			"requestBody": intent["requestBody"], "action": intent["action"],
		}, nil
	}
	decode := func(t *testing.T, fields map[string]any) (map[string]any, error) {
		t.Helper()
		return decodeModel(t, model, model, fields)
	}
	call := func(t *testing.T, hook string, args ...any) map[string]any {
		t.Helper()
		value, err := plugin.Engine.Call(t.Context(), hook, args...)
		require.NoError(t, err, hook)
		return manjuObject(t, value)
	}

	t.Run("new catalog IDs and mapped aliases", func(t *testing.T) {
		const id = "Studio/Video.Next-V3"
		for _, tc := range []struct{ public, upstream string }{{id, ""}, {id, id}, {"my-alias", id}} {
			ctx, err := decodeModel(t, tc.public, tc.upstream, map[string]any{"duration": 9})
			require.NoError(t, err)
			request := call(t, "buildSubmitRequest", ctx)
			assert.NotContains(t, request, "model")
			body := manjuObject(t, request["body"])
			assert.Equal(t, id, body["model"])
			assert.Equal(t, 9.0, body["seconds"])
			assert.Equal(t, body["seconds"], call(t, "extractUsage", ctx)["seconds"])
		}
		for _, invalid := range []string{"", "   ", "video\nother"} {
			_, err := decodeModel(t, invalid, "", map[string]any{"model": id})
			require.ErrorContains(t, err, "Invalid Manju model ID")
		}
	})

	t.Run("passes nonempty prompts through verbatim", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			model  string
			prompt string
		}{
			{"one character", "Studio/Video.Next-V3", "字"},
			{"over eight thousand with surrounding whitespace", model, " \t" + strings.Repeat("字", 8001) + "\r\n "},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx, err := decodeModel(t, tc.model, "", map[string]any{"prompt": tc.prompt})
				require.NoError(t, err)
				assert.Equal(t, "text_to_video", ctx["action"])

				request, err := plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", ctx)
				require.NoError(t, err)
				assert.Equal(t, baseURL+"/v1/videos", request.URL)
				assert.Equal(t, "POST", request.Method)
				assert.True(t, request.NoRetry)
				assert.Equal(t, map[string]any{
					"model": tc.model, "prompt": tc.prompt, "seconds": 5.0, "ratio": "16:9", "resolution": "720p",
				}, manjuObject(t, request.Body))
				assert.Equal(t, map[string]any{
					"count": 1.0, "seconds": 5.0, "resolution": "720P",
					"input_images": 0.0, "input_videos": 0.0, "input_audios": 0.0, "input_video_seconds": 0.0,
				}, call(t, "extractUsage", ctx))
			})
		}
	})

	t.Run("rejects empty and non-string prompts", func(t *testing.T) {
		for _, prompt := range []any{"", " \t\r\n\u3000", 123, nil} {
			_, err := decode(t, map[string]any{"prompt": prompt})
			require.ErrorContains(t, err, "Prompt must be a non-empty string")
		}
	})

	for _, tc := range []struct {
		name    string
		fields  map[string]any
		seconds float64
	}{
		{"defaults", nil, 5},
		{"minimum", map[string]any{"seconds": 1}, 1},
		{"happywan 38s via duration", map[string]any{"duration": 38}, 38},
		{"happywan 45s via string seconds", map[string]any{"seconds": "45"}, 45},
		{"host maximum via duration", map[string]any{"duration": 3600}, 3600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, err := decode(t, tc.fields)
			require.NoError(t, err)
			request := call(t, "buildSubmitRequest", ctx)
			body, ok := request["body"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, tc.seconds, body["seconds"])
			assert.Equal(t, "720p", body["resolution"])
			assert.Equal(t, map[string]any{
				"count": 1.0, "seconds": tc.seconds, "resolution": "720P",
				"input_images": 0.0, "input_videos": 0.0, "input_audios": 0.0, "input_video_seconds": 0.0,
			}, call(t, "extractUsage", ctx))
		})
	}

	for _, tc := range []struct {
		name   string
		fields map[string]any
	}{
		{"negative duration", map[string]any{"seconds": -1}},
		{"above host maximum", map[string]any{"duration": 3601}},
		{"fractional duration", map[string]any{"duration": 5.5}},
		{"explicit zero", map[string]any{"seconds": 0}},
		{"unsupported resolution", map[string]any{"resolution": "4k"}},
		{"conflicting ratio", map[string]any{"ratio": "1:1", "size": "720x1280"}},
		{"oversized metadata in UTF-8", map[string]any{"metadata": map[string]any{"label": strings.Repeat("字", 700)}}},
		{"conflicting image aliases", map[string]any{"image_refs": []string{}, "input_reference": "https://cdn.example/a.png"}},
		{"too many video references", map[string]any{"video_refs": strings.Fields(strings.Repeat("https://cdn.example/v.mp4 ", 11))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, err := decode(t, tc.fields)
			if err == nil {
				_, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
			}
			require.Error(t, err)
		})
	}

	images := []any{"https://cdn.example/a.png", "https://cdn.example/b.png"}
	videos := []any{"https://cdn.example/ref.mp4"}
	audios := []any{"https://cdn.example/ref.wav"}
	metadata := map[string]any{"label": "fixture", "options": map[string]any{"enabled": false}, "reference_video_seconds": 19.0}
	ctx, err := decode(t, map[string]any{
		"duration": 8, "aspect_ratio": "9:16", "image_refs": images, "video_refs": videos, "audio_refs": audios, "metadata": metadata,
	})
	require.NoError(t, err)
	request := call(t, "buildSubmitRequest", ctx)
	assert.Equal(t, "POST", request["method"])
	assert.Equal(t, true, request["noRetry"])
	assert.Equal(t, baseURL+"/v1/videos", request["url"])
	if kind, ok := request["bodyType"]; ok {
		assert.Equal(t, "json", kind)
	}
	body, ok := request["body"].(map[string]any)
	require.True(t, ok)
	assert.Subset(t, body, map[string]any{
		"model": model, "prompt": "海边的日落", "seconds": 8.0, "ratio": "9:16", "resolution": "720p",
		"reference_images": images, "reference_videos": videos, "reference_audios": audios, "metadata": metadata,
	})
	for _, alias := range []string{"duration", "aspect_ratio", "image_refs", "video_refs", "audio_refs"} {
		assert.NotContains(t, body, alias)
	}
	reserved := call(t, "extractUsage", ctx)
	require.Equal(t, map[string]any{
		"count": 1.0, "seconds": 8.0, "resolution": "720P",
		"input_images": 2.0, "input_videos": 1.0, "input_audios": 1.0, "input_video_seconds": 0.0,
	}, reserved)

	submitted := call(t, "parseSubmitResponse", ctx, map[string]any{
		"statusCode": 200, "body": map[string]any{"id": "video-1", "status": "queued"},
	})
	require.Equal(t, "video-1", submitted["taskId"])
	poll := maps.Clone(ctx)
	delete(poll, "requestBody")
	poll["taskId"], poll["data"], poll["state"] = submitted["taskId"], submitted["taskData"], submitted["state"]
	query := call(t, "buildQueryRequest", poll)
	assert.Equal(t, "GET", query["method"])
	assert.Equal(t, baseURL+"/v1/videos/video-1", query["url"])
	httpOK := map[string]any{"status": 200, "headers": map[string]any{}}
	for _, tc := range []struct{ status, want string }{
		{"queued", "QUEUED"}, {"in_progress", "IN_PROGRESS"}, {"failed", "FAILURE"}, {"cancelled", "FAILURE"}, {"canceled", "FAILURE"}, {"unrecognized", "UNKNOWN"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			data := map[string]any{"id": "video-1", "status": tc.status}
			if tc.status == "failed" {
				data["error"] = map[string]any{"message": "fixture scene rejected"}
			}
			result := call(t, "parseTaskResult", poll, data, httpOK)
			assert.Equal(t, tc.want, result["status"])
			if tc.status == "failed" {
				assert.Contains(t, result["reason"], "fixture scene rejected")
			}
		})
	}

	completed := map[string]any{
		"id": "video-1", "status": "completed", "url": "https://cdn.example/out.mp4", "poster_url": "https://cdn.example/poster.png",
	}
	t.Run("video and poster", func(t *testing.T) {
		value, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "render"}, map[string]any{"model": model}, map[string]any{
			"task_id": "public-1", "status": "SUCCESS", "data": completed,
		})
		require.NoError(t, err)
		rendered := manjuObject(t, value)
		assert.Equal(t, completed["url"], rendered["url"])
		assert.Equal(t, completed["poster_url"], rendered["poster_url"])
		assert.Equal(t, "/v1/videos/public-1/content", rendered["content_url"])
	})
	t.Run("signed media refresh", func(t *testing.T) {
		for key, want := range map[string]string{"video": "https://cdn.example/new.mp4", "poster": "https://cdn.example/new.jpg"} {
			content := map[string]any{
				"artifactKey": key, "upstreamTaskId": "video-1", "data": completed,
				"baseUrl": baseURL + "/v1/", "apiKey": "fixture-only",
			}
			fetch := jsplugin.WithFetcher(t.Context(), func(_ context.Context, req jsplugin.FetchRequest) (jsplugin.FetchResponse, error) {
				assert.Equal(t, "GET", req.Method)
				assert.Equal(t, baseURL+"/v1/videos/video-1", req.URL)
				assert.NotEmpty(t, req.Headers["Authorization"])
				return jsplugin.FetchResponse{Status: 200, Body: []byte(`{"id":"video-1","status":"completed","url":"https://cdn.example/new.mp4","poster_url":"https://cdn.example/new.jpg"}`)}, nil
			})
			descriptor, err := plugin.CallRequestDescriptor(fetch, "buildContentRequest", content)
			require.NoError(t, err)
			assert.Equal(t, want, descriptor.URL)
			assert.True(t, descriptor.Credentialless)
			assert.Empty(t, descriptor.Headers)

			gone := jsplugin.WithFetcher(t.Context(), func(context.Context, jsplugin.FetchRequest) (jsplugin.FetchResponse, error) {
				return jsplugin.FetchResponse{Status: 404}, nil
			})
			_, err = plugin.CallRequestDescriptor(gone, "buildContentRequest", content)
			require.ErrorContains(t, err, "artifact_not_found")
		}
	})
	for _, tc := range []struct {
		name     string
		measured any
		want     float64
	}{
		{"measured", 6, 6}, {"missing", nil, 0}, {"negative", -1, 0}, {"oversized", 3601, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := maps.Clone(completed)
			if tc.measured != nil {
				data["usage"] = map[string]any{"reference_video_seconds": tc.measured}
			}
			result := call(t, "parseTaskResult", poll, data, httpOK)
			require.Equal(t, "SUCCESS", result["status"])
			settled := maps.Clone(reserved)
			maps.Copy(settled, call(t, "extractUsageOnComplete", poll, result, data))
			want := maps.Clone(reserved)
			want["input_video_seconds"] = tc.want
			assert.Equal(t, want, settled)
		})
	}

	t.Run("canvas 4395 character prompt with three reference images", func(t *testing.T) {
		prompt := strings.Repeat("字", 4395)
		longURL := "https://cdn.example/very/long/path/" + strings.Repeat("a", 2100) + ".png"
		ctx, err := decodeModel(t, "seedance-2.0-fast", "seedance-2.0-fast", map[string]any{
			"duration": 10,
			"prompt":   prompt,
			"metadata": map[string]any{
				"ratio":                    "adaptive",
				"resolution":               "720p",
				"omni_reference_task_type": "reference",
				"content": []any{
					map[string]any{"type": "text", "text": prompt},
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": longURL}},
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://cdn.example/c2.png"}},
					map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://cdn.example/c3.png"}},
					map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]any{"url": "https://cdn.example/v1.mp4"}},
					map[string]any{"type": "audio_url", "role": "reference_audio", "audio_url": map[string]any{"url": "https://cdn.example/a1.mp3"}},
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, "reference_to_video", ctx["action"])

		request, err := plugin.CallRequestDescriptor(t.Context(), "buildSubmitRequest", ctx)
		require.NoError(t, err)
		body := manjuObject(t, request.Body)
		assert.Equal(t, "seedance-2.0-fast", body["model"])
		assert.Equal(t, prompt, body["prompt"])
		assert.Equal(t, "16:9", body["ratio"])
		assert.Equal(t, "720p", body["resolution"])
		assert.Equal(t, 10.0, body["seconds"])
		assert.Equal(t, []any{longURL, "https://cdn.example/c2.png", "https://cdn.example/c3.png"}, body["reference_images"])
		assert.Equal(t, []any{"https://cdn.example/v1.mp4"}, body["reference_videos"])
		assert.Equal(t, []any{"https://cdn.example/a1.mp3"}, body["reference_audios"])
		assert.NotContains(t, body, "metadata")

		usage := call(t, "extractUsage", ctx)
		assert.Equal(t, map[string]any{
			"count": 1.0, "seconds": 10.0, "resolution": "720P",
			"input_images": 3.0, "input_videos": 1.0, "input_audios": 1.0, "input_video_seconds": 0.0,
		}, usage)
	})

	t.Run("unified top-level media aliases and frames", func(t *testing.T) {
		ctx, err := decodeModel(t, "seedance-2.0-fast", "seedance-2.0-fast", map[string]any{
			"ratio":       "adaptive",
			"first_frame": "https://cdn.example/first.png",
			"images":      []string{"https://cdn.example/ref.png"},
			"last_frame":  "https://cdn.example/last.png",
			"videos":      []string{"https://cdn.example/ref.mp4"},
			"audios":      []string{"https://cdn.example/ref.mp3"},
		})
		require.NoError(t, err)
		assert.Equal(t, "reference_to_video", ctx["action"])

		request := call(t, "buildSubmitRequest", ctx)
		body := manjuObject(t, request["body"])
		assert.Equal(t, "16:9", body["ratio"])
		assert.Equal(t, []any{
			"https://cdn.example/first.png",
			"https://cdn.example/ref.png",
			"https://cdn.example/last.png",
		}, body["reference_images"])
		assert.Equal(t, []any{"https://cdn.example/ref.mp4"}, body["reference_videos"])
		assert.Equal(t, []any{"https://cdn.example/ref.mp3"}, body["reference_audios"])
	})

	t.Run("1080p resolution and size support", func(t *testing.T) {
		ctx, err := decode(t, map[string]any{"resolution": "1080p", "size": "1920x1080"})
		require.NoError(t, err)
		request := call(t, "buildSubmitRequest", ctx)
		body := manjuObject(t, request["body"])
		assert.Equal(t, "1080p", body["resolution"])
		assert.Equal(t, "16:9", body["ratio"])
		usage := call(t, "extractUsage", ctx)
		assert.Equal(t, "1080P", usage["resolution"])
	})
}
