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

func loadKlongImagePartnerPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("klong-image-partner")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "klong-image-partner"})
	require.NoError(t, err)
	return plugin
}

func klongImgCallObject(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) map[string]any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), name, args...)
	require.NoError(t, err)
	return klongImgObject(t, value)
}

func klongImgObject(t *testing.T, value any) map[string]any {
	t.Helper()
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, common.Unmarshal(encoded, &out))
	return out
}

type klongImgCatalogTransport struct{ t *testing.T }

func (transport klongImgCatalogTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	assert.Equal(transport.t, http.MethodGet, req.Method)
	assert.Equal(transport.t, "https://klong.invalid/v1/models", req.URL.String())
	const catalog = `{"data":[{"id":"midjourney-v8.2","metadata":{"type":"image"}},{"id":"nano-banana-3","metadata":{"type":"image"}},{"id":"gpt-image-2.5","metadata":{"type":"image"}}]}`
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(catalog))}, nil
}

func TestKlongImagePartnerChannelDiscovery(t *testing.T) {
	registry := jsplugin.NewRegistry()
	source, err := plugins.Source("klong-image-partner")
	require.NoError(t, err)
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: "klong-image-partner"})
	require.NoError(t, err)
	assert.Empty(t, plugin.Meta.Models)
	assert.Equal(t, "channel", plugin.Meta.ModelRouting)
	require.NotNil(t, plugin.Meta.ModelDiscovery)
	assert.Equal(t, "openai", plugin.Meta.ModelDiscovery.Protocol)
	assert.Equal(t, "/v1/models", plugin.Meta.ModelDiscovery.Path)

	for _, path := range []string{"/v1/images/generations", "/v1/images/edits"} {
		binding, ok := registry.Generation().LookupPluginEndpoint(http.MethodPost, path, plugin.Meta.Key)
		require.True(t, ok, path)
		assert.Same(t, plugin, binding.Plugin)
	}

	client, err := service.GetHttpClientWithProxy("")
	require.NoError(t, err)
	oldRegistry, oldTransport := jsplugin.DefaultRegistry, client.Transport
	t.Cleanup(func() { jsplugin.DefaultRegistry, client.Transport = oldRegistry, oldTransport })
	jsplugin.DefaultRegistry, client.Transport = registry, klongImgCatalogTransport{t}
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
		Success bool     `json:"success"`
		Source  string   `json:"source"`
		Data    []string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, "upstream", response.Source)
	assert.Equal(t, []string{"midjourney-v8.2", "nano-banana-3", "gpt-image-2.5"}, response.Data)
}

func TestKlongImagePartnerMidjourneyLifecycle(t *testing.T) {
	plugin := loadKlongImagePartnerPlugin(t)

	// 1. Text-to-image submit for midjourney-v8.2
	prompt := "xianxia fairy portrait --ar 9:16 --stylize 150 --raw"
	decodeCtx := map[string]any{
		"model":         "local-mj",
		"upstreamModel": "midjourney-v8.2",
		"operation":     "generate",
		"body": map[string]any{
			"kind": "json",
			"value": map[string]any{
				"model":           "local-mj",
				"prompt":          prompt,
				"n":               1,
				"aspect_ratio":    "auto",
				"size":            "auto",
				"response_format": "url",
			},
		},
	}
	decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "decodeRequest"}, decodeCtx)
	require.NoError(t, err)
	intent := klongImgObject(t, decoded)
	assert.Equal(t, "submit", intent["kind"])
	assert.Equal(t, "local-mj", intent["model"])
	assert.Equal(t, "image_generation", intent["action"])

	ctx := map[string]any{
		"baseUrl":       "https://api.klong.lat/v1",
		"model":         "local-mj",
		"upstreamModel": "midjourney-v8.2",
		"apiKey":        "Bearer sk-klong-test",
		"publicTaskId":  "pub_mj_1",
		"requestBody":   intent["requestBody"],
	}
	submitReq := klongImgCallObject(t, plugin, "buildSubmitRequest", ctx)
	assert.Equal(t, "https://api.klong.lat/v1/images/tasks", submitReq["url"])
	assert.Equal(t, "POST", submitReq["method"])
	assert.Equal(t, true, submitReq["noRetry"])
	headers := submitReq["headers"].(map[string]any)
	assert.Equal(t, "Bearer sk-klong-test", headers["Authorization"])
	assert.Equal(t, "klong-img-partner-pub_mj_1", headers["Idempotency-Key"])
	assert.Equal(t, map[string]any{"model": "midjourney-v8.2", "prompt": prompt}, submitReq["body"])

	// Usage estimate & billing_ratios safeguard
	assert.Equal(t, map[string]any{"requests": float64(1)}, klongImgCallObject(t, plugin, "extractUsage", ctx))
	ratioCtx := map[string]any{
		"model":         "local-mj",
		"upstreamModel": "midjourney-v8.2",
		"usagePurpose":  "billing_ratios",
		"requestBody":   intent["requestBody"],
	}
	assert.Equal(t, map[string]any{}, klongImgCallObject(t, plugin, "extractUsage", ratioCtx))

	submitted := klongImgCallObject(t, plugin, "parseSubmitResponse", ctx, map[string]any{
		"statusCode": 200,
		"body": map[string]any{
			"id":         "task_mj_82",
			"object":     "image.task",
			"model":      "midjourney-v8.2",
			"status":     "queued",
			"progress":   "0%",
			"created_at": 1700000000,
		},
	})
	assert.Equal(t, "task_mj_82", submitted["taskId"])

	// 2. Poll lifecycle
	queryCtx := map[string]any{
		"baseUrl":       "https://api.klong.lat",
		"apiKey":        "sk-klong-test",
		"taskId":        "task_mj_82",
		"model":         "local-mj",
		"upstreamModel": "midjourney-v8.2",
		"state":         submitted["state"],
	}
	queryReq := klongImgCallObject(t, plugin, "buildQueryRequest", queryCtx)
	assert.Equal(t, "https://api.klong.lat/v1/images/tasks/task_mj_82", queryReq["url"])
	assert.Equal(t, "GET", queryReq["method"])
	assert.Equal(t, "Bearer sk-klong-test", queryReq["headers"].(map[string]any)["Authorization"])

	queued := klongImgCallObject(t, plugin, "parseTaskResult", queryCtx, map[string]any{"id": "task_mj_82", "status": "queued", "progress": "10%"})
	assert.Equal(t, "QUEUED", queued["status"])
	inProg := klongImgCallObject(t, plugin, "parseTaskResult", queryCtx, map[string]any{"id": "task_mj_82", "status": "in_progress", "progress": "55%"})
	assert.Equal(t, "IN_PROGRESS", inProg["status"])
	assert.Equal(t, "55%", inProg["progress"])

	failedBody := map[string]any{"id": "task_mj_82", "status": "failed", "error": map[string]any{"code": "blocked", "message": "unsafe prompt (request id: req_abc123456)"}}
	failed := klongImgCallObject(t, plugin, "parseTaskResult", queryCtx, failedBody)
	assert.Equal(t, "FAILURE", failed["status"])
	assert.Equal(t, "unsafe prompt", failed["reason"])
	assert.Equal(t, map[string]any{}, klongImgCallObject(t, plugin, "extractUsageOnComplete", queryCtx, failed, failedBody))

	completedBody := map[string]any{
		"id":             "task_mj_82",
		"object":         "image.task",
		"model":          "midjourney-v8.2",
		"status":         "completed",
		"progress":       "100%",
		"grid_image_url": "https://api.klong.lat/v1/tasks/task_mj_82/artifacts/grid/content?access=sig",
		"data": []any{
			map[string]any{"url": "https://getapib.org/image/1.png"},
			map[string]any{"url": "https://getapib.org/image/2.png"},
			map[string]any{"url": "https://getapib.org/image/3.png"},
			map[string]any{"url": "https://getapib.org/image/4.png"},
		},
	}
	parsedSuccess := klongImgCallObject(t, plugin, "parseTaskResult", queryCtx, completedBody)
	assert.Equal(t, "SUCCESS", parsedSuccess["status"])
	assert.Equal(t, "100%", parsedSuccess["progress"])
	assert.Equal(t, "https://getapib.org/image/1.png", parsedSuccess["url"])
	assert.Equal(t, map[string]any{"requests": float64(1)}, klongImgCallObject(t, plugin, "extractUsageOnComplete", queryCtx, parsedSuccess, completedBody))

	// 3. Render returns all 4 individual images + grid_image_url, and NO task_id/midjourney_action
	renderedVal, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "render"}, map[string]any{}, map[string]any{
		"task_id": "pub_task_ignored",
		"data":    completedBody,
	})
	require.NoError(t, err)
	rendered := klongImgObject(t, renderedVal)
	assert.NotContains(t, rendered, "task_id")
	assert.NotContains(t, rendered, "midjourney_action")
	assert.Equal(t, "https://api.klong.lat/v1/tasks/task_mj_82/artifacts/grid/content?access=sig", rendered["grid_image_url"])
	dataArr, ok := rendered["data"].([]any)
	require.True(t, ok)
	require.Len(t, dataArr, 4)
	assert.Equal(t, "https://getapib.org/image/1.png", dataArr[0].(map[string]any)["url"])
	assert.Equal(t, "https://getapib.org/image/4.png", dataArr[3].(map[string]any)["url"])
}

func TestKlongImagePartnerEditAndValidationBoundaries(t *testing.T) {
	plugin := loadKlongImagePartnerPlugin(t)

	// Multipart edit upload converts uploaded files into multipart parts
	decoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "decodeRequest"}, map[string]any{
		"model":         "midjourney-v8.2",
		"upstreamModel": "midjourney-v8.2",
		"operation":     "edit",
		"body": map[string]any{
			"kind":   "multipart",
			"fields": map[string]any{"prompt": []any{"keep face --ar 16:9"}, "iw": []any{"1.5"}},
			"files":  []any{map[string]any{"field": "image[]", "ref": "request_file:image[]", "filename": "ref.png", "mimeType": "image/png", "size": 1024}},
		},
	})
	require.NoError(t, err)
	intent := klongImgObject(t, decoded)
	assert.Equal(t, "image_edit", intent["action"])

	submit := klongImgCallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://api.klong.lat",
		"apiKey":        "sk-klong-test",
		"model":         "midjourney-v8.2",
		"upstreamModel": "midjourney-v8.2",
		"operation":     "edit",
		"requestBody":   intent["requestBody"],
		"files":         []any{map[string]any{"field": "image[]", "ref": "request_file:image[]", "filename": "ref.png"}},
	})
	assert.Equal(t, "multipart", submit["bodyType"])
	parts := submit["parts"].([]any)
	assert.Contains(t, parts, map[string]any{"name": "image", "fileRef": "request_file:image[]", "filename": "ref.png"})

	// Multipart cref/sref/dref uploads preserve their dedicated Midjourney reference field names
	refDecoded, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "decodeRequest"}, map[string]any{
		"model":         "midjourney-v8.2",
		"upstreamModel": "midjourney-v8.2",
		"operation":     "edit",
		"body": map[string]any{
			"kind":   "multipart",
			"fields": map[string]any{"prompt": []any{"editorial portrait"}, "cw": []any{"80"}, "sw": []any{"200"}},
			"files": []any{
				map[string]any{"field": "cref", "ref": "request_file:cref", "filename": "face.jpg", "mimeType": "image/jpeg", "size": 2048},
				map[string]any{"field": "sref", "ref": "request_file:sref", "filename": "style.jpg", "mimeType": "image/jpeg", "size": 2048},
				map[string]any{"field": "dref", "ref": "request_file:dref", "filename": "depth.png", "mimeType": "image/png", "size": 2048},
			},
		},
	})
	require.NoError(t, err)
	refIntent := klongImgObject(t, refDecoded)
	refSubmit := klongImgCallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://api.klong.lat",
		"apiKey":        "sk-klong-test",
		"model":         "midjourney-v8.2",
		"upstreamModel": "midjourney-v8.2",
		"operation":     "edit",
		"requestBody":   refIntent["requestBody"],
	})
	assert.Equal(t, "multipart", refSubmit["bodyType"])
	refParts := refSubmit["parts"].([]any)
	assert.Contains(t, refParts, map[string]any{"name": "cref", "fileRef": "request_file:cref", "filename": "face.jpg"})
	assert.Contains(t, refParts, map[string]any{"name": "sref", "fileRef": "request_file:sref", "filename": "style.jpg"})
	assert.Contains(t, refParts, map[string]any{"name": "dref", "fileRef": "request_file:dref", "filename": "depth.png"})

	// Rejected Midjourney cases
	for _, tc := range []struct {
		name, op string
		val      map[string]any
	}{
		{"mask rejected", "generate", map[string]any{"prompt": "cat", "mask": "m"}},
		{"n>1 rejected", "generate", map[string]any{"prompt": "cat", "n": 2}},
		{"hd+draft boolean rejected", "generate", map[string]any{"prompt": "cat", "hd": true, "draft": true}},
		{"hd+draft flags rejected", "generate", map[string]any{"prompt": "cat --hd --draft"}},
		{"edit without image rejected", "edit", map[string]any{"prompt": "cat"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "decodeRequest"}, map[string]any{
				"model":         "midjourney-v8.2",
				"upstreamModel": "midjourney-v8.2",
				"operation":     tc.op,
				"body":          map[string]any{"kind": "json", "value": tc.val},
			})
			require.Error(t, err)
		})
	}
}

func TestKlongImagePartnerNonMjUsageAndProfiles(t *testing.T) {
	plugin := loadKlongImagePartnerPlugin(t)

	// Midjourney profile -> requests
	mjSchema, mjExamples := plugin.Meta.UsageForModel("midjourney-v8.2")
	assert.Equal(t, []string{"requests"}, func() []string {
		keys := make([]string, 0, len(mjSchema))
		for k := range mjSchema {
			keys = append(keys, k)
		}
		return keys
	}())
	require.Len(t, mjExamples, 1)

	// GPT-Image profile -> image_count only
	gptSchema, _ := plugin.Meta.UsageForModel("gpt-image-2.5-flare")
	assert.Contains(t, gptSchema, "image_count")
	assert.NotContains(t, gptSchema, "resolution_tier")
	gptUsage := klongImgCallObject(t, plugin, "extractUsage", map[string]any{
		"model":         "gpt-image-2.5-flare",
		"upstreamModel": "gpt-image-2.5-flare",
		"requestBody":   map[string]any{"prompt": "cat", "n": 2},
	})
	assert.Equal(t, map[string]any{"image_count": float64(2)}, gptUsage)

	// Nano Banana 3 -> default 4-tier (1k/2k/4k/8k)
	b3Schema, _ := plugin.Meta.UsageForModel("nano-banana-3")
	assert.Equal(t, []string{"1k", "2k", "4k", "8k"}, b3Schema["resolution_tier"].Enum)
	b3Usage := klongImgCallObject(t, plugin, "extractUsage", map[string]any{
		"model":         "nano-banana-3",
		"upstreamModel": "nano-banana-3",
		"requestBody":   map[string]any{"prompt": "cat", "n": 2, "image_size": "8k"},
	})
	assert.Equal(t, map[string]any{"image_count": float64(2), "resolution_tier": "8k"}, b3Usage)

	// Nano Banana 2 -> 3-tier (1k/2k/4k)
	b2Schema, _ := plugin.Meta.UsageForModel("nano-banana-2")
	assert.Equal(t, []string{"1k", "2k", "4k"}, b2Schema["resolution_tier"].Enum)

	// Layer decomposition metadata is preserved on render
	layerRendered, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_image", "render"}, map[string]any{}, map[string]any{
		"data": map[string]any{
			"status": "completed",
			"data": []any{
				map[string]any{"url": "https://getapib.org/layer/0.png", "layer_index": 0, "layer_name": "background"},
			},
		},
	})
	require.NoError(t, err)
	layerEntry := klongImgObject(t, layerRendered)["data"].([]any)[0].(map[string]any)
	assert.Equal(t, float64(0), layerEntry["layer_index"])
	assert.Equal(t, "background", layerEntry["layer_name"])
}
