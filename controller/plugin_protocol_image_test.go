package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func registerArtifactImageTestPlugin(t *testing.T) *pluginruntime.LoadedPlugin {
	t.Helper()
	const key = "artifact-image-test"
	source := `
export const meta = {
  apiVersion: 1,
  key: "artifact-image-test",
  name: "Artifact Image Test",
  version: "1.0.0",
  author: { name: "Test" },
  models: [],
  modelRouting: "channel",
  fetchMode: "per_task",
  protocols: ["openai_image"],
  usageSchema: {
    count: { type: "number", unit: "count", description: { en: "Image generation unit price", zh: "图片生成单价" } }
  },
};
export const protocols = {
  openai_image: {
    decodeRequest() { return { kind: "submit", model: "m-img", action: "image_generation", requestBody: {} }; },
    render(ctx) {
      if (ctx.artifacts && ctx.artifacts.image && ctx.artifacts.image.url) {
        return { data: [{ url: ctx.artifacts.image.url, artifact_key: "image" }] };
      }
      return { data: [{ artifact_key: "image" }] };
    },
  },
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
export function listArtifacts(task) {
  return task && task.status === "SUCCESS" ? [{ key: "image", type: "image", mimeType: "image/png" }] : [];
}
export function buildContentRequest() {
  return { url: "https://vendor.example/v1/generations/gen-1/content", method: "GET", headers: { Authorization: "Bearer secret" } };
}
`
	registry := pluginruntime.NewRegistry()
	plugin, err := registry.Register(source, pluginruntime.Options{})
	require.NoError(t, err)
	return plugin
}

func runServeTaskPluginImage(
	t *testing.T,
	plugin *pluginruntime.LoadedPlugin,
	requestBody map[string]any,
	deps pluginProtocolBridgeDeps,
) *httptest.ResponseRecorder {
	t.Helper()
	task := &model.Task{
		TaskID:    "task_img_1",
		Platform:  constant.TaskPlatform(plugin.Meta.Key),
		Status:    model.TaskStatusSuccess,
		CreatedAt: 1700000000,
		Data:      []byte(`{"id":"gen-1","type":"image"}`),
	}
	deps.submit = func(_ *gin.Context, _ *relaycommon.RelayInfo) (*taskSubmissionOutcome, *dto.TaskError) {
		return &taskSubmissionOutcome{Task: task}, nil
	}
	pinned := pluginruntime.PinnedEndpoint{Plugin: plugin, Protocol: pluginruntime.ProtocolOpenAIImage, Model: "m-img"}
	encoded, err := common.Marshal(requestBody)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", bytes.NewReader(encoded))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(pluginruntime.ContextKeyProtocolRequest, pluginruntime.ProtocolRequestContext{
		Protocol: pluginruntime.ProtocolOpenAIImage,
		RouteRequestContext: pluginruntime.RouteRequestContext{
			Body: map[string]any{"kind": string(pluginruntime.BodyJSON), "value": requestBody},
		},
	})
	serveTaskPluginImageProtocol(c, pinned, deps)
	return rec
}

func TestTaskPluginImageProtocolAuthenticatedArtifacts(t *testing.T) {
	plugin := registerArtifactImageTestPlugin(t)
	wantB64 := base64.StdEncoding.EncodeToString([]byte("png-bytes"))

	t.Run("url format receives signed artifact URL and strips artifact_key", func(t *testing.T) {
		var artifactCalls atomic.Int32
		rec := runServeTaskPluginImage(t, plugin, map[string]any{"model": "m-img", "prompt": "cat"}, pluginProtocolBridgeDeps{
			artifactContentURL: func(taskID, artifactKey string) (string, error) {
				assert.Equal(t, "task_img_1", taskID)
				assert.Equal(t, "image", artifactKey)
				return "https://gateway.example/v1/tasks/task_img_1/artifacts/image/content?token=sig", nil
			},
			downloadTaskArtifact: func(_ context.Context, _ *model.Task, _ string) (string, string, error) {
				artifactCalls.Add(1)
				return "", "", errors.New("should not be called")
			},
		})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Zero(t, artifactCalls.Load())
		var resp struct {
			Data []map[string]any `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Data, 1)
		assert.Equal(t, "https://gateway.example/v1/tasks/task_img_1/artifacts/image/content?token=sig", resp.Data[0]["url"])
		assert.NotContains(t, resp.Data[0], "artifact_key")
	})

	t.Run("b64_json uses downloadTaskArtifact instead of unauthenticated downloadImage", func(t *testing.T) {
		var artifactCalls, unauthCalls atomic.Int32
		rec := runServeTaskPluginImage(t, plugin, map[string]any{"model": "m-img", "prompt": "cat", "response_format": "b64_json"}, pluginProtocolBridgeDeps{
			artifactContentURL: func(_, _ string) (string, error) {
				return "https://gateway.example/v1/tasks/task_img_1/artifacts/image/content?token=sig", nil
			},
			downloadImage: func(_ string) (string, string, error) {
				unauthCalls.Add(1)
				return "", "", errors.New("must not call unauthenticated downloadImage")
			},
			downloadTaskArtifact: func(_ context.Context, _ *model.Task, artifactKey string) (string, string, error) {
				artifactCalls.Add(1)
				assert.Equal(t, "image", artifactKey)
				return "image/png", wantB64, nil
			},
		})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, int32(1), artifactCalls.Load())
		assert.Zero(t, unauthCalls.Load())
		var resp struct {
			Data []map[string]any `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Data, 1)
		assert.Equal(t, wantB64, resp.Data[0]["b64_json"])
		assert.NotContains(t, resp.Data[0], "artifact_key")
	})

	t.Run("falls back to artifact download when public gateway address is unset", func(t *testing.T) {
		var artifactCalls atomic.Int32
		rec := runServeTaskPluginImage(t, plugin, map[string]any{"model": "m-img", "prompt": "cat"}, pluginProtocolBridgeDeps{
			artifactContentURL: func(_, _ string) (string, error) {
				return "", errors.New("server address not configured")
			},
			downloadTaskArtifact: func(_ context.Context, _ *model.Task, artifactKey string) (string, string, error) {
				artifactCalls.Add(1)
				assert.Equal(t, "image", artifactKey)
				return "image/png", wantB64, nil
			},
		})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, int32(1), artifactCalls.Load())
		var resp struct {
			Data []map[string]any `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Data, 1)
		assert.Equal(t, wantB64, resp.Data[0]["b64_json"])
		assert.NotContains(t, resp.Data[0], "url")
		assert.NotContains(t, resp.Data[0], "artifact_key")
	})
}
