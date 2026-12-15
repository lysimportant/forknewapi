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
