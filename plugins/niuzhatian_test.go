package plugins

import (
	"testing"

	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNiuzhatianManifestAndContract(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("niuzhatian")
	require.True(t, ok)

	meta := plugin.Meta
	assert.Equal(t, "channel", meta.ModelRouting)
	assert.Empty(t, meta.Models)
	require.NotNil(t, meta.ModelDiscovery)
	assert.Equal(t, "openai", meta.ModelDiscovery.Protocol)
	assert.Equal(t, "/v1/models", meta.ModelDiscovery.Path)
	assert.Empty(t, meta.ModelDiscovery.ModelTypes)
	assert.Contains(t, meta.RequiredCapabilities, "task-submit-no-retry@1")
	assert.Equal(t, "per_task", meta.FetchMode)

	protocols := make([]string, 0, len(meta.Protocols))
	for _, p := range meta.Protocols {
		protocols = append(protocols, p.Name)
	}
	assert.ElementsMatch(t, []string{"openai_image", "openai_video"}, protocols)
	assert.Len(t, meta.UsageProfiles, 2)
}

func TestNiuzhatianMixedCaseExactIDs(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("niuzhatian")
	require.True(t, ok)

	for _, protocol := range []struct {
		name     string
		upstream string
		body     map[string]any
		action   string
	}{
		{
			name:     "openai_video",
			upstream: "Future-MiXeD-Video-v3",
			body:     map[string]any{"prompt": "A cat walking", "seconds": 8, "resolution": "720p"},
			action:   "text_to_video",
		},
		{
			name:     "openai_image",
			upstream: "Future-MiXeD-Image-v2",
			body:     map[string]any{"prompt": "A crisp skyline", "size": "2K"},
			action:   "image_generation",
		},
	} {
		for _, mapped := range []bool{false, true} {
			t.Run(protocol.name+"/mapped="+map[bool]string{false: "false", true: "true"}[mapped], func(t *testing.T) {
				model := protocol.upstream
				ctx := map[string]any{
					"baseUrl":      "https://niuzhatian.com",
					"apiKey":       "nzt-fixture-key",
					"publicTaskId": "task_nzt_123",
				}
				if mapped {
					model = "local-alias"
					ctx["upstreamModel"] = protocol.upstream
				}
				ctx["model"] = model
				req := make(map[string]any, len(protocol.body)+1)
				for k, v := range protocol.body {
					req[k] = v
				}
				req["model"] = model
				if protocol.name == "openai_image" {
					ctx["operation"] = "generate"
				}
				ctx["body"] = map[string]any{"kind": "json", "value": req}

				decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{protocol.name, "decodeRequest"}, ctx)
				require.NoError(t, err)
				intent := decoded.(map[string]any)
				assert.Equal(t, model, intent["model"])
				assert.Equal(t, protocol.action, intent["action"])

				ctx["requestBody"] = intent["requestBody"]
				ctx["action"] = intent["action"]
				submitVal, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
				require.NoError(t, err)
				submit := submitVal.(map[string]any)
				assert.Equal(t, "https://niuzhatian.com/v1/generations", submit["url"])
				assert.Equal(t, "POST", submit["method"])
				assert.Equal(t, true, submit["noRetry"])
				headers := submit["headers"].(map[string]any)
				assert.Equal(t, "Bearer nzt-fixture-key", headers["Authorization"])
				assert.Equal(t, "task_nzt_123", headers["Idempotency-Key"])

				body := submit["body"].(map[string]any)
				assert.Equal(t, protocol.upstream, body["model"])
			})
		}
	}
}

func TestNiuzhatianVideoMediaModesAndUploadPlaceholders(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("niuzhatian")
	require.True(t, ok)

	t.Run("first_frame mode", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com/v1",
			"apiKey":  "nzt-key",
			"model":   "m-3f8a1c92d4",
			"action":  "image_to_video",
			"requestBody": map[string]any{
				"model":       "m-3f8a1c92d4",
				"prompt":      "Slow zoom",
				"first_frame": "https://cdn.example/start.png",
				"seconds":     5,
				"resolution":  "720P",
			},
		})
		require.NoError(t, err)
		body := val.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "first_frame", body["generation_mode"])
		assert.Equal(t, "720p", body["resolution"])
		assert.EqualValues(t, 5, body["duration"])
		media := body["media"].([]any)
		require.Len(t, media, 1)
		upload := media[0].(map[string]any)["__mediaUpload"].(map[string]any)
		assert.Equal(t, "https://cdn.example/start.png", upload["sourceUrl"])
		assert.Equal(t, "image", upload["mediaType"])
	})

	t.Run("first_last_frame mode", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com",
			"apiKey":  "nzt-key",
			"model":   "m-3f8a1c92d4",
			"action":  "image_to_video",
			"requestBody": map[string]any{
				"model":       "m-3f8a1c92d4",
				"prompt":      "Transition",
				"first_frame": "https://cdn.example/first.png",
				"last_frame":  "https://cdn.example/last.png",
			},
		})
		require.NoError(t, err)
		body := val.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "first_last_frame", body["generation_mode"])
		assert.Len(t, body["media"].([]any), 2)
	})

	t.Run("canvas metadata.content omni-reference order", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com",
			"apiKey":  "nzt-key",
			"model":   "m-omni",
			"action":  "reference_to_video",
			"requestBody": map[string]any{
				"model": "m-omni",
				"metadata": map[string]any{
					"content": []any{
						map[string]any{"type": "text", "text": "@图片1 跟着 @视频1 走，背景 @音频1"},
						map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://cdn.example/a.png"}},
						map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]any{"url": "https://cdn.example/b.mp4"}},
						map[string]any{"type": "audio_url", "role": "reference_audio", "audio_url": map[string]any{"url": "https://cdn.example/c.mp3"}},
					},
				},
			},
		})
		require.NoError(t, err)
		body := val.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "reference", body["generation_mode"])
		assert.Equal(t, "@图片1 跟着 @视频1 走，背景 @音频1", body["prompt"])
		media := body["media"].([]any)
		require.Len(t, media, 3)
		assert.Equal(t, "image", media[0].(map[string]any)["__mediaUpload"].(map[string]any)["mediaType"])
		assert.Equal(t, "video", media[1].(map[string]any)["__mediaUpload"].(map[string]any)["mediaType"])
		assert.Equal(t, "audio", media[2].(map[string]any)["__mediaUpload"].(map[string]any)["mediaType"])
	})

	t.Run("direct pre-uploaded media IDs pass through", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com",
			"apiKey":  "nzt-key",
			"model":   "m-omni",
			"action":  "reference_to_video",
			"requestBody": map[string]any{
				"model":  "m-omni",
				"prompt": "@图片1 动起来",
				"media":  []any{map[string]any{"id": "abc:rXYZ", "type": "image"}},
			},
		})
		require.NoError(t, err)
		body := val.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "reference", body["generation_mode"])
		media := body["media"].([]any)
		require.Len(t, media, 1)
		assert.Equal(t, map[string]any{"id": "abc:rXYZ", "type": "image"}, media[0])
	})

	t.Run("multipart file upload uses __mediaUpload.fileRef", func(t *testing.T) {
		decodedVal, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
			"model": "m-omni",
			"body": map[string]any{
				"kind":   "multipart",
				"fields": map[string]any{"model": []any{"m-omni"}, "prompt": []any{"animate"}},
				"files":  []any{map[string]any{"ref": "request_file:input_reference", "field": "input_reference", "filename": "hero.png", "mimeType": "image/png", "size": 1024}},
			},
		})
		require.NoError(t, err)
		intent := decodedVal.(map[string]any)
		submitVal, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":     "https://niuzhatian.com",
			"apiKey":      "nzt-key",
			"model":       "m-omni",
			"action":      intent["action"],
			"requestBody": intent["requestBody"],
		})
		require.NoError(t, err)
		media := submitVal.(map[string]any)["body"].(map[string]any)["media"].([]any)
		require.Len(t, media, 1)
		upload := media[0].(map[string]any)["__mediaUpload"].(map[string]any)
		assert.Equal(t, "request_file:input_reference", upload["fileRef"])
		assert.Equal(t, "hero.png", upload["filename"])
		assert.Equal(t, "image", upload["mediaType"])
	})
}

func TestNiuzhatianImageReferences(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("niuzhatian")
	require.True(t, ok)

	t.Run("generic model converts https URL via __urlRef", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com",
			"apiKey":  "nzt-key",
			"model":   "m-img-2k",
			"action":  "image_generation",
			"requestBody": map[string]any{
				"model":            "m-img-2k",
				"prompt":           "restyle",
				"size":             "2K",
				"reference_images": []any{"https://cdn.example/in.png", "data:image/jpeg;base64,AA=="},
			},
		})
		require.NoError(t, err)
		body := val.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "2K", body["size"])
		refs := body["reference_images"].([]any)
		require.Len(t, refs, 2)
		urlRef := refs[0].(map[string]any)
		assert.Equal(t, "https://cdn.example/in.png", urlRef["__urlRef"])
		assert.Equal(t, "dataUrl", urlRef["encoding"])
		assert.Equal(t, "data:image/jpeg;base64,AA==", refs[1])
	})

	t.Run("yk: model passes https URL directly", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com",
			"apiKey":  "nzt-key",
			"model":   "yk:NanoBanana-Pro",
			"action":  "image_generation",
			"requestBody": map[string]any{
				"model":            "yk:NanoBanana-Pro",
				"prompt":           "restyle",
				"reference_images": []any{"https://cdn.example/in.png"},
			},
		})
		require.NoError(t, err)
		refs := val.(map[string]any)["body"].(map[string]any)["reference_images"].([]any)
		assert.Equal(t, []any{"https://cdn.example/in.png"}, refs)
	})
}

func TestNiuzhatianLifecycleUsageAndRendering(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("niuzhatian")
	require.True(t, ok)

	// Submit response parsing
	submitParsedVal, err := plugin.Engine.Call(t.Context(), "parseSubmitResponse", map[string]any{
		"baseUrl":     "https://niuzhatian.com",
		"apiKey":      "nzt-secret",
		"model":       "m-vid",
		"action":      "text_to_video",
		"requestBody": map[string]any{"model": "m-vid", "prompt": "hi", "seconds": 15},
	}, map[string]any{
		"statusCode": 200,
		"body":       map[string]any{"id": "tQ2x9vLm4kP7wZ", "type": "video", "status": "queued", "cost": 400},
	})
	require.NoError(t, err)
	submitParsed := submitParsedVal.(map[string]any)
	assert.Equal(t, "tQ2x9vLm4kP7wZ", submitParsed["taskId"])
	state := submitParsed["state"].(map[string]any)
	assert.Equal(t, "video", state["kind"])
	assert.EqualValues(t, 15, state["submittedSeconds"])

	// Usage extraction
	vidUsageVal, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
		"model":        "m-vid",
		"action":       "reference_to_video",
		"usagePurpose": "facts",
		"requestBody": map[string]any{
			"model":      "m-vid",
			"prompt":     "hi",
			"seconds":    15,
			"resolution": "720p",
			"images":     []any{"https://cdn.example/1.png"},
			"videos":     []any{"https://cdn.example/1.mp4"},
			"audios":     []any{"https://cdn.example/1.mp3"},
		},
	})
	require.NoError(t, err)
	vidUsage := vidUsageVal.(map[string]any)
	assert.EqualValues(t, 1, vidUsage["count"])
	assert.EqualValues(t, 15, vidUsage["seconds"])
	assert.Equal(t, "720P", vidUsage["resolution"])
	assert.EqualValues(t, 1, vidUsage["input_images"])
	assert.EqualValues(t, 1, vidUsage["input_videos"])
	assert.EqualValues(t, 0, vidUsage["input_video_seconds"])
	assert.EqualValues(t, 1, vidUsage["input_audios"])

	imgUsageVal, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
		"model":        "m-img",
		"action":       "image_generation",
		"usagePurpose": "facts",
		"requestBody":  map[string]any{"model": "m-img", "prompt": "hi", "size": "4K"},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 1, imgUsageVal.(map[string]any)["count"])
	assert.Equal(t, "4K", imgUsageVal.(map[string]any)["resolution_tier"])

	// Completion seconds floor: shorter upstream duration must never refund!
	settledShortVal, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete",
		map[string]any{"state": map[string]any{"kind": "video", "submittedSeconds": 15}},
		map[string]any{"status": "SUCCESS"},
		map[string]any{"type": "video", "duration": 4},
	)
	require.NoError(t, err)
	assert.EqualValues(t, 15, settledShortVal.(map[string]any)["seconds"])

	// Failure returns null for full refund
	settledFail, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete",
		map[string]any{"state": map[string]any{"kind": "video", "submittedSeconds": 15}},
		map[string]any{"status": "FAILURE"},
		map[string]any{"type": "video", "status": "canceled"},
	)
	require.NoError(t, err)
	assert.Nil(t, settledFail)

	// Query and result parsing + secret redaction
	queryVal, err := plugin.Engine.Call(t.Context(), "buildQueryRequest", map[string]any{
		"baseUrl": "https://niuzhatian.com",
		"apiKey":  "nzt-secret",
		"taskId":  "tQ2x9vLm4kP7wZ",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://niuzhatian.com/v1/generations/tQ2x9vLm4kP7wZ", queryVal.(map[string]any)["url"])

	res404, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{}, map[string]any{}, map[string]any{"statusCode": 404})
	require.NoError(t, err)
	assert.Equal(t, "FAILURE", res404.(map[string]any)["status"])

	_, err = plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{"apiKey": "nzt-secret123"}, map[string]any{"error": "upstream err"}, map[string]any{"statusCode": 502})
	require.ErrorContains(t, err, "HTTP 502")

	resFail, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{"apiKey": "nzt-secret123"}, map[string]any{
		"type":   "video",
		"status": "canceled",
		"error":  "bad key Bearer nzt-secret123 at https://secret.example/path",
	}, map[string]any{"statusCode": 200})
	require.NoError(t, err)
	reason := resFail.(map[string]any)["reason"].(string)
	assert.NotContains(t, reason, "nzt-secret123")
	assert.NotContains(t, reason, "secret.example")

	// Artifacts & authenticated content request
	artifactsVal, err := plugin.Engine.Call(t.Context(), "listArtifacts", map[string]any{
		"status": "SUCCESS",
		"state":  map[string]any{"kind": "video"},
		"data":   map[string]any{"id": "tQ2x9vLm4kP7wZ", "type": "video"},
	})
	require.NoError(t, err)
	assert.Len(t, artifactsVal.([]any), 1)

	contentVal, err := plugin.Engine.Call(t.Context(), "buildContentRequest", map[string]any{
		"baseUrl":        "https://niuzhatian.com",
		"apiKey":         "nzt-secret",
		"artifactKey":    "video",
		"upstreamTaskId": "tQ2x9vLm4kP7wZ",
		"data":           map[string]any{"id": "tQ2x9vLm4kP7wZ", "type": "video", "result_url": "https://niuzhatian.com/v1/generations/tQ2x9vLm4kP7wZ/content"},
		"clientRequest":  map[string]any{"method": "GET"},
	})
	require.NoError(t, err)
	content := contentVal.(map[string]any)
	assert.Equal(t, "https://niuzhatian.com/v1/generations/tQ2x9vLm4kP7wZ/content", content["url"])
	assert.Equal(t, "Bearer nzt-secret", content["headers"].(map[string]any)["Authorization"])
	assert.NotEqual(t, true, content["credentialless"])

	// Video render MUST omit auth-requiring upstream URL
	videoRenderedVal, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "render"}, map[string]any{}, map[string]any{
		"task_id":    "task_1",
		"status":     "SUCCESS",
		"progress":   "100%",
		"properties": map[string]any{"origin_model_name": "m-vid"},
		"data":       map[string]any{"url": "https://niuzhatian.com/v1/generations/tQ2x9vLm4kP7wZ/content"},
	})
	require.NoError(t, err)
	videoRendered := videoRenderedVal.(map[string]any)
	assert.Equal(t, "completed", videoRendered["status"])
	assert.NotContains(t, videoRendered, "url")

	// Image render emits signed artifact URL + artifact_key, or artifact_key fallback
	imgWithArtifact, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "render"}, map[string]any{
		"artifacts": map[string]any{"image": map[string]any{"url": "https://gateway.example/v1/tasks/t1/artifacts/image/content?token=x"}},
	}, map[string]any{})
	require.NoError(t, err)
	item0 := imgWithArtifact.(map[string]any)["data"].([]any)[0].(map[string]any)
	assert.Equal(t, "https://gateway.example/v1/tasks/t1/artifacts/image/content?token=x", item0["url"])
	assert.Equal(t, "image", item0["artifact_key"])

	imgFallback, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "render"}, map[string]any{}, map[string]any{})
	require.NoError(t, err)
	itemFallback := imgFallback.(map[string]any)["data"].([]any)[0].(map[string]any)
	assert.NotContains(t, itemFallback, "url")
	assert.Equal(t, "image", itemFallback["artifact_key"])
}

func TestNiuzhatianCanvasPayloadCompatibility(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("niuzhatian")
	require.True(t, ok)

	t.Run("image WxH pixel sizes normalize to K tiers across aspect ratios", func(t *testing.T) {
		for _, tc := range []struct {
			size string
			want string
		}{
			{"2752x1536", "2K"},
			{"3168x1344", "2K"},
			{"6336x2688", "4K"},
			{"1584x672", "1K"},
		} {
			req := map[string]any{"model": "m-img", "prompt": "landscape", "size": tc.size, "aspect_ratio": "16:9", "n": 1}
			submitVal, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
				"baseUrl": "https://niuzhatian.com", "apiKey": "nzt-key", "model": "m-img",
				"action": "image_generation", "requestBody": req,
			})
			require.NoError(t, err, tc.size)
			assert.Equal(t, tc.want, submitVal.(map[string]any)["body"].(map[string]any)["size"], tc.size)

			usageVal, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
				"model": "m-img", "action": "image_generation", "usagePurpose": "facts", "requestBody": req,
			})
			require.NoError(t, err, tc.size)
			assert.Equal(t, tc.want, usageVal.(map[string]any)["resolution_tier"], tc.size)
		}
	})

	t.Run("image compatible size and resolution accepted; conflict rejected", func(t *testing.T) {
		okVal, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com", "apiKey": "nzt-key", "model": "m-img",
			"action":      "image_generation",
			"requestBody": map[string]any{"model": "m-img", "prompt": "ok", "size": "2048x2048", "resolution": "2k"},
		})
		require.NoError(t, err)
		assert.Equal(t, "2K", okVal.(map[string]any)["body"].(map[string]any)["size"])

		_, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com", "apiKey": "nzt-key", "model": "m-img",
			"action":      "image_generation",
			"requestBody": map[string]any{"model": "m-img", "prompt": "bad", "size": "4K", "resolution": "1K"},
		})
		require.ErrorContains(t, err, "conflicts")
	})

	t.Run("video first frame via image with compatible size and resolution", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com", "apiKey": "nzt-key", "model": "m-vid",
			"action": "image_to_video",
			"requestBody": map[string]any{
				"model": "m-vid", "prompt": "slow pan",
				"image":    "https://cdn.example/first.png",
				"duration": 5, "seconds": "5",
				"resolution": "720p", "size": "1280x720", "aspect_ratio": "16:9",
			},
		})
		require.NoError(t, err)
		body := val.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "first_frame", body["generation_mode"])
		assert.Equal(t, "720p", body["resolution"])
		assert.EqualValues(t, 5, body["duration"])
		media := body["media"].([]any)
		require.Len(t, media, 1)
		assert.Equal(t, "https://cdn.example/first.png", media[0].(map[string]any)["__mediaUpload"].(map[string]any)["sourceUrl"])
	})

	t.Run("video first_last_frame via image and last_frame preserves order", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com", "apiKey": "nzt-key", "model": "m-vid",
			"action": "image_to_video",
			"requestBody": map[string]any{
				"model": "m-vid", "prompt": "morph",
				"image":      "https://cdn.example/first.png",
				"last_frame": "https://cdn.example/last.png",
			},
		})
		require.NoError(t, err)
		body := val.(map[string]any)["body"].(map[string]any)
		assert.Equal(t, "first_last_frame", body["generation_mode"])
		media := body["media"].([]any)
		require.Len(t, media, 2)
		assert.Equal(t, "https://cdn.example/first.png", media[0].(map[string]any)["__mediaUpload"].(map[string]any)["sourceUrl"])
		assert.Equal(t, "https://cdn.example/last.png", media[1].(map[string]any)["__mediaUpload"].(map[string]any)["sourceUrl"])
	})

	t.Run("video image with @图片1 mention uses reference mode", func(t *testing.T) {
		val, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com", "apiKey": "nzt-key", "model": "m-vid",
			"action": "image_to_video",
			"requestBody": map[string]any{
				"model": "m-vid", "prompt": "@图片1 走过来",
				"image": "https://cdn.example/first.png",
			},
		})
		require.NoError(t, err)
		assert.Equal(t, "reference", val.(map[string]any)["body"].(map[string]any)["generation_mode"])
	})

	t.Run("video conflicting size and resolution rejected", func(t *testing.T) {
		_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl": "https://niuzhatian.com", "apiKey": "nzt-key", "model": "m-vid",
			"action": "text_to_video",
			"requestBody": map[string]any{
				"model": "m-vid", "prompt": "bad",
				"size": "1920x1080", "resolution": "720p",
			},
		})
		require.ErrorContains(t, err, "conflicts")
	})
}
