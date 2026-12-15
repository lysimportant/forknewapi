package plugins

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMidjourneyImageLifecycle(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("midjourney-image")
	require.True(t, ok)
	type object = map[string]any
	decode := func(body object) (any, error) {
		return plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "decodeRequest"}, object{"model": "local", "operation": "generate", "body": body})
	}
	call := func(hook string, args ...any) object {
		t.Helper()
		val, err := plugin.Engine.Call(t.Context(), hook, args...)
		require.NoError(t, err)
		data, err := common.Marshal(val)
		require.NoError(t, err)
		var result object
		require.NoError(t, common.Unmarshal(data, &result))
		return result
	}
	prompt := "a cloud --ar 16:9 --style raw"
	decoded, err := decode(object{"kind": "json", "value": object{"prompt": prompt, "n": 1}})
	require.NoError(t, err)
	intent := decoded.(object)
	assert.Equal(t, "local", intent["model"])
	ctx := object{"baseUrl": "https://example.test/v1", "model": "local", "upstreamModel": "mj_imagine", "apiKey": "fixture-only", "requestBody": intent["requestBody"]}
	request := call("buildSubmitRequest", ctx)
	assert.Equal(t, "https://example.test/mj/submit/imagine", request["url"])
	assert.Equal(t, "POST", request["method"])
	assert.Equal(t, true, request["noRetry"])
	assert.Equal(t, "fixture-only", request["headers"].(object)["mj-api-secret"])
	assert.Equal(t, object{"prompt": prompt, "model": "mj_imagine"}, request["body"])
	assert.Equal(t, object{"image_count": float64(1)}, call("extractUsage", ctx))
	for _, code := range []int{1, 21, 22} {
		parsed := call("parseSubmitResponse", ctx, object{"statusCode": 200, "body": object{"code": code, "result": "job/123"}})
		assert.Equal(t, "job/123", parsed["taskId"])
		assert.NotContains(t, parsed, "immediate")
	}
	query := object{"baseUrl": "https://example.test/mj/", "apiKey": "fixture-only", "taskId": "job/123"}
	fetch := call("buildQueryRequest", query)
	assert.Equal(t, "https://example.test/mj/task/job%2F123/fetch", fetch["url"])
	assert.Equal(t, "GET", fetch["method"])
	assert.Equal(t, "fixture-only", fetch["headers"].(object)["mj-api-secret"])
	for status, want := range map[string]string{"NOT_START": "QUEUED", "SUBMITTED": "QUEUED", "IN_PROGRESS": "IN_PROGRESS", "FAILURE": "FAILURE", "other": "UNKNOWN"} {
		result := call("parseTaskResult", query, object{"status": status, "failReason": "rejected"})
		assert.Equal(t, want, result["status"])
		if want == "FAILURE" {
			assert.Equal(t, "rejected", result["reason"])
		}
		assert.Nil(t, call("extractUsageOnComplete", query, result))
	}
	task := object{"status": "SUCCESS", "imageUrl": "https://example.test/image.png", "id": "job/123"}
	result := call("parseTaskResult", query, task)
	assert.Equal(t, "SUCCESS", result["status"])
	assert.Equal(t, task["imageUrl"], result["url"])
	assert.Equal(t, object{"image_count": float64(1)}, call("extractUsageOnComplete", query, result))
	rendered, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "render"}, object{}, object{"data": task})
	require.NoError(t, err)
	data, err := common.Marshal(rendered)
	require.NoError(t, err)
	assert.JSONEq(t, `{"data":[{"url":"https://example.test/image.png"}]}`, string(data))
	for _, invalid := range []any{"<html>", object{"code": 24, "description": "invalid"}, object{"code": 1}, object{"code": 22, "result": ".."}} {
		_, err = plugin.Engine.Call(t.Context(), "parseSubmitResponse", ctx, object{"body": invalid})
		require.Error(t, err)
	}
	for _, invalid := range []object{{"status": "SUCCESS"}, {"status": "SUCCESS", "imageUrl": "file:///a"}, {"id": "wrong", "status": "SUCCESS", "imageUrl": "https://example.test/a"}} {
		_, err = plugin.Engine.Call(t.Context(), "parseTaskResult", query, invalid)
		require.Error(t, err)
	}
	for _, invalid := range []object{{"prompt": ""}, {"prompt": prompt, "n": 2}, {"prompt": prompt, "n": -1}, {"prompt": prompt, "mask": "mask"}} {
		_, err = decode(object{"kind": "json", "value": invalid})
		require.Error(t, err)
	}
	file, err := decode(object{"kind": "multipart", "fields": object{"prompt": []any{prompt}}, "files": []any{object{"field": "image[]", "ref": "request_file:image[]"}}})
	require.NoError(t, err)
	ctx["requestBody"] = file.(object)["requestBody"]
	fileBody := call("buildSubmitRequest", ctx)["body"].(object)
	assert.Equal(t, []any{object{"__fileRef": "request_file:image[]", "encoding": "dataUrl"}}, fileBody["base64Array"])
}

func TestMidjourneyUpscaleAndVariationLifecycle(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("midjourney-image")
	require.True(t, ok)
	type object = map[string]any
	decodeWith := func(model, upstreamModel, operation string, value object) (any, error) {
		ctx := object{
			"model":     model,
			"operation": operation,
			"body":      object{"kind": "json", "value": value},
		}
		if upstreamModel != "" {
			ctx["upstreamModel"] = upstreamModel
		}
		return plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "decodeRequest"}, ctx)
	}
	call := func(hook string, args ...any) object {
		t.Helper()
		val, err := plugin.Engine.Call(t.Context(), hook, args...)
		require.NoError(t, err)
		data, err := common.Marshal(val)
		require.NoError(t, err)
		var result object
		require.NoError(t, common.Unmarshal(data, &result))
		return result
	}

	// Standard Midjourney Proxy (/submit/change) for U1-U4 and V1-V4
	for _, tc := range []struct {
		model, upstreamModel, action, expectedIntentAction string
		index                                              int
	}{
		{"mj_upscale", "mj_upscale", "UPSCALE", "image_upscale", 1},
		{"mj_upscale", "mj_upscale", "UPSCALE", "image_upscale", 4},
		{"MJ放大", "mj_upscale", "UPSCALE", "image_upscale", 2},
		{"mj_variation", "mj_variation", "VARIATION", "image_variation", 1},
		{"mj_variation", "mj_variation", "VARIATION", "image_variation", 3},
	} {
		decoded, err := decodeWith(tc.model, tc.upstreamModel, "generate", object{
			"task_id": "task_origin_pub",
			"index":   tc.index,
			"action":  tc.action,
			"n":       1,
		})
		require.NoError(t, err)
		intent := decoded.(object)
		assert.Equal(t, tc.model, intent["model"])
		assert.Equal(t, tc.expectedIntentAction, intent["action"])
		assert.Equal(t, []any{"task_origin_pub"}, intent["originTaskIds"])

		ctx := object{
			"baseUrl":       "https://example.test/v1",
			"model":         tc.model,
			"upstreamModel": tc.upstreamModel,
			"apiKey":        "fixture-only",
			"requestBody":   intent["requestBody"],
			"originTasks": []any{
				object{
					"taskId":         "task_origin_pub",
					"upstreamTaskId": "1700000000001",
					"action":         "image_generation",
					"status":         "SUCCESS",
					"data":           object{"id": "1700000000001", "action": "IMAGINE", "imageUrl": "https://example.test/grid.png"},
				},
			},
		}
		req := call("buildSubmitRequest", ctx)
		assert.Equal(t, "https://example.test/mj/submit/change", req["url"])
		assert.Equal(t, "POST", req["method"])
		assert.Equal(t, true, req["noRetry"])
		assert.Equal(t, object{"taskId": "1700000000001", "action": tc.action, "index": float64(tc.index)}, req["body"])
		assert.Equal(t, object{"image_count": float64(1)}, call("extractUsage", ctx))
	}

	// Midjourney Proxy Plus (/submit/action) when originTask.data.buttons has matching customId
	plusDecoded, err := decodeWith("mj_upscale", "mj_upscale", "generate", object{
		"task_id": "task_origin_plus",
		"index":   2,
		"n":       1,
	})
	require.NoError(t, err)
	plusIntent := plusDecoded.(object)
	plusCtx := object{
		"baseUrl":       "https://example.test",
		"model":         "mj_upscale",
		"upstreamModel": "mj_upscale",
		"apiKey":        "fixture-only",
		"requestBody":   plusIntent["requestBody"],
		"originTasks": []any{
			object{
				"taskId":         "task_origin_plus",
				"upstreamTaskId": "1700000000002",
				"action":         "image_generation",
				"status":         "SUCCESS",
				"data": object{
					"id":     "1700000000002",
					"action": "IMAGINE",
					"buttons": []any{
						object{"customId": "MJ::JOB::upsample::1::uuid-1", "label": "U1"},
						object{"customId": "MJ::JOB::upsample::2::uuid-2", "label": "U2"},
						object{"customId": "MJ::JOB::low_variation::2::uuid-low", "label": "Vary (Subtle)"},
						object{"customId": "MJ::JOB::variation::2::uuid-v2", "label": "V2"},
					},
				},
			},
		},
	}
	plusReq := call("buildSubmitRequest", plusCtx)
	assert.Equal(t, "https://example.test/mj/submit/action", plusReq["url"])
	assert.Equal(t, object{"taskId": "1700000000002", "customId": "MJ::JOB::upsample::2::uuid-2"}, plusReq["body"])

	varDecoded, err := decodeWith("mj_variation", "mj_variation", "generate", object{
		"task_id": "task_origin_plus",
		"index":   2,
	})
	require.NoError(t, err)
	plusCtx["upstreamModel"] = "mj_variation"
	plusCtx["model"] = "mj_variation"
	plusCtx["requestBody"] = varDecoded.(object)["requestBody"]
	varReq := call("buildSubmitRequest", plusCtx)
	assert.Equal(t, "https://example.test/mj/submit/action", varReq["url"])
	assert.Equal(t, object{"taskId": "1700000000002", "customId": "MJ::JOB::variation::2::uuid-v2"}, varReq["body"])

	// Estimate mode (operation: "create" without task_id/index)
	estDecoded, err := decodeWith("mj_upscale", "mj_upscale", "create", object{"prompt": ""})
	require.NoError(t, err)
	estIntent := estDecoded.(object)
	assert.Equal(t, "image_upscale", estIntent["action"])
	assert.NotContains(t, estIntent, "originTaskIds")
	estCtx := object{"baseUrl": "https://example.test/v1", "model": "mj_upscale", "upstreamModel": "mj_upscale", "apiKey": "fixture-only", "requestBody": estIntent["requestBody"]}
	assert.Equal(t, object{"image_count": float64(1)}, call("extractUsage", estCtx))
	_, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", estCtx)
	require.Error(t, err)

	// Render returns task_id and midjourney_action when available
	rendered, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "render"}, object{}, object{
		"task_id": "task_pub_999",
		"data":    object{"status": "SUCCESS", "action": "UPSCALE", "imageUrl": "https://example.test/u2.png"},
	})
	require.NoError(t, err)
	renderedData, err := common.Marshal(rendered)
	require.NoError(t, err)
	assert.JSONEq(t, `{"data":[{"url":"https://example.test/u2.png"}],"task_id":"task_pub_999","midjourney_action":"UPSCALE"}`, string(renderedData))

	// Error boundaries
	for _, invalid := range []object{
		{"index": 1},
		{"task_id": "  ", "index": 1},
		{"task_id": "task_1", "index": 0},
		{"task_id": "task_1", "index": 5},
		{"task_id": "task_1", "index": 1.5},
		{"task_id": "task_1", "index": 1, "action": "VARIATION"},
		{"task_id": "task_1", "index": 1, "image": "https://example.test/ref.png"},
	} {
		_, err = decodeWith("mj_upscale", "mj_upscale", "generate", invalid)
		require.Error(t, err)
	}
	for _, origin := range [][]any{
		{},
		{object{"taskId": "task_origin_pub", "upstreamTaskId": "1700", "status": "IN_PROGRESS", "data": object{}}},
		{object{"taskId": "task_origin_pub", "upstreamTaskId": "1700", "status": "SUCCESS", "data": object{"action": "UPSCALE"}}},
	} {
		badCtx := object{
			"baseUrl":       "https://example.test/v1",
			"model":         "mj_upscale",
			"upstreamModel": "mj_upscale",
			"apiKey":        "fixture-only",
			"requestBody":   plusIntent["requestBody"],
			"originTasks":   origin,
		}
		_, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", badCtx)
		require.Error(t, err)
	}
}
