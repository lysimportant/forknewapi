package jsplugin

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadPlaceholderTestPlugin(t *testing.T, allowedHost string) *pluginruntime.LoadedPlugin {
	t.Helper()
	source := `
export const meta = {
  apiVersion: 1,
  key: "placeholder-test",
  name: "Placeholder Test",
  version: "1.0.0",
  author: { name: "Test" },
  models: [],
  modelRouting: "channel",
  fetchMode: "per_task",
  protocols: ["openai_video"],
  allowedHosts: ["` + allowedHost + `"],
  usageSchema: {
    count: { type: "number", unit: "count", description: { en: "Video generation unit price", zh: "视频生成单价" } },
  },
};
export const protocols = {
  openai_video: {
    decodeRequest() { return {}; },
    render() { return {}; },
  },
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
export function listArtifacts() { return []; }
export function buildContentRequest() { return {}; }
`
	registry := pluginruntime.NewRegistry()
	plugin, err := registry.Register(source, pluginruntime.Options{})
	require.NoError(t, err)
	return plugin
}

func newPlaceholderTestAdaptor(t *testing.T, baseURL, apiKey string, allowedHost string) (*TaskAdaptor, *relaycommon.RelayInfo) {
	t.Helper()
	plugin := loadPlaceholderTestPlugin(t, allowedHost)
	adaptor := New(plugin)
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:    constant.ChannelTypeTaskPlugin,
			ChannelBaseUrl: baseURL,
			ApiKey:         apiKey,
			ChannelSetting: kitdto.ChannelSettings{},
		},
	}
	adaptor.Init(info)
	return adaptor, info
}

func TestResolveMediaUploadSourcesAndDedup(t *testing.T) {
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x01, 0x02, 0x03}
	mp4Bytes := []byte("fake-mp4-payload")
	audioBytes := []byte("fake-mp3-payload")

	var uploadCount atomic.Int32
	var receivedContentTypes []string
	var receivedNames []string
	var receivedBodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/v1/media", r.URL.Path)
		assert.Equal(t, "Bearer nzt-secret-key", r.Header.Get("Authorization"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		receivedContentTypes = append(receivedContentTypes, r.Header.Get("Content-Type"))
		receivedNames = append(receivedNames, r.URL.Query().Get("name"))
		receivedBodies = append(receivedBodies, body)
		n := uploadCount.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"media-` + string(rune('0'+n)) + `","type":"` + r.URL.Query().Get("type") + `"}`))
	}))
	defer server.Close()

	prevDownload := downloadSourceMedia
	downloadSourceMedia = func(sourceURL string) (*http.Response, error) {
		assert.Equal(t, "https://cdn.example/frame.png", sourceURL)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytes.NewReader(pngBytes)),
		}, nil
	}
	t.Cleanup(func() { downloadSourceMedia = prevDownload })

	var formBuf bytes.Buffer
	mw := multipart.NewWriter(&formBuf)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="video"; filename="clip.mp4"`)
	header.Set("Content-Type", "video/mp4")
	part, err := mw.CreatePart(header)
	require.NoError(t, err)
	_, err = part.Write(mp4Bytes)
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(formBuf.Bytes()))
	c.Request.Header.Set("Content-Type", mw.FormDataContentType())

	adaptor, info := newPlaceholderTestAdaptor(t, server.URL, "nzt-secret-key", "allowed.example")
	uploadURL := server.URL + "/v1/media?type=image&name=frame"
	videoUploadURL := server.URL + "/v1/media?type=video"
	audioUploadURL := server.URL + "/v1/media?type=audio&name=voice.mp3"
	authHeaders := map[string]any{"Authorization": "Bearer nzt-secret-key"}
	dataURL := "data:audio/mpeg;base64," + base64.StdEncoding.EncodeToString(audioBytes)

	body := map[string]any{
		"media": []any{
			map[string]any{"__mediaUpload": map[string]any{
				"sourceUrl": "https://cdn.example/frame.png", "uploadUrl": uploadURL,
				"headers": authHeaders, "mediaType": "image", "resultTemplate": map[string]any{"type": "image"},
			}},
			// Duplicate identical reference must reuse cached upload while keeping array entry.
			map[string]any{"__mediaUpload": map[string]any{
				"sourceUrl": "https://cdn.example/frame.png", "uploadUrl": uploadURL,
				"headers": authHeaders, "mediaType": "image", "resultTemplate": map[string]any{"type": "image"},
			}},
			map[string]any{"__mediaUpload": map[string]any{
				"fileRef": "request_file:video", "uploadUrl": videoUploadURL,
				"headers": authHeaders, "mediaType": "video", "resultTemplate": map[string]any{"type": "video"},
			}},
			map[string]any{"__mediaUpload": map[string]any{
				"dataUrl": dataURL, "uploadUrl": audioUploadURL,
				"headers": authHeaders, "mediaType": "audio", "resultTemplate": map[string]any{"type": "audio"},
			}},
		},
	}

	resolved, err := adaptor.resolveJSONBodyPlaceholders(c, info, body)
	require.NoError(t, err)
	assert.Equal(t, int32(3), uploadCount.Load())
	assert.Equal(t, []string{"image/png", "video/mp4", "audio/mpeg"}, receivedContentTypes)
	assert.Equal(t, []string{"frame.png", "clip.mp4", "voice.mp3"}, receivedNames)
	assert.Equal(t, [][]byte{pngBytes, mp4Bytes, audioBytes}, receivedBodies)

	encoded, err := common.Marshal(resolved)
	require.NoError(t, err)
	var out struct {
		Media []map[string]string `json:"media"`
	}
	require.NoError(t, common.Unmarshal(encoded, &out))
	assert.Equal(t, []map[string]string{
		{"id": "media-1", "type": "image"},
		{"id": "media-1", "type": "image"},
		{"id": "media-2", "type": "video"},
		{"id": "media-3", "type": "audio"},
	}, out.Media)
}

func TestResolveMediaUploadSecurityAndErrors(t *testing.T) {
	t.Run("rejects disallowed upload host", func(t *testing.T) {
		adaptor, info := newPlaceholderTestAdaptor(t, "https://niuzhatian.com", "nzt-secret", "niuzhatian.com")
		_, err := adaptor.resolveJSONBodyPlaceholders(nil, info, map[string]any{
			"__mediaUpload": map[string]any{
				"dataUrl":   "data:image/png;base64,iVBORw0KGgo=",
				"uploadUrl": "https://evil.example/v1/media?type=image",
				"mediaType": "image",
			},
		})
		require.ErrorContains(t, err, "not allowed")
	})

	t.Run("rejects oversized media", func(t *testing.T) {
		adaptor, info := newPlaceholderTestAdaptor(t, "https://niuzhatian.com", "nzt-secret", "niuzhatian.com")
		payload := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("a"), 64))
		_, err := adaptor.resolveJSONBodyPlaceholders(nil, info, map[string]any{
			"__mediaUpload": map[string]any{
				"dataUrl":   "data:image/png;base64," + payload,
				"uploadUrl": "https://niuzhatian.com/v1/media?type=image",
				"mediaType": "image",
				"maxBytes":  16,
			},
		})
		require.ErrorContains(t, err, "exceeds 16 bytes")
	})

	t.Run("redacts api key on upstream 402 error", func(t *testing.T) {
		const secret = "nzt-super-secret-token"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"message":"insufficient balance for ` + secret + `"}}`))
		}))
		defer server.Close()
		adaptor, info := newPlaceholderTestAdaptor(t, server.URL, secret, "niuzhatian.com")
		_, err := adaptor.resolveJSONBodyPlaceholders(nil, info, map[string]any{
			"__mediaUpload": map[string]any{
				"dataUrl":   "data:image/png;base64,AQID",
				"uploadUrl": server.URL + "/v1/media?type=image",
				"headers":   map[string]any{"Authorization": "Bearer " + secret},
				"mediaType": "image",
			},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "HTTP 402")
		assert.Contains(t, err.Error(), "insufficient balance")
		assert.NotContains(t, err.Error(), secret)
	})
}

func TestResolveURLRefEncodings(t *testing.T) {
	imgBytes := []byte("synthetic-image-data")
	prevDownload := downloadSourceMedia
	downloadSourceMedia = func(sourceURL string) (*http.Response, error) {
		assert.Equal(t, "https://cdn.example/ref.webp", sourceURL)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/webp; charset=binary"}},
			Body:       io.NopCloser(bytes.NewReader(imgBytes)),
		}, nil
	}
	t.Cleanup(func() { downloadSourceMedia = prevDownload })

	adaptor, info := newPlaceholderTestAdaptor(t, "https://niuzhatian.com", "nzt-secret", "niuzhatian.com")
	resolved, err := adaptor.resolveJSONBodyPlaceholders(nil, info, map[string]any{
		"asDataUrl": map[string]any{"__urlRef": "https://cdn.example/ref.webp", "encoding": "dataUrl"},
		"asBase64":  map[string]any{"__urlRef": "https://cdn.example/ref.webp", "encoding": "base64"},
	})
	require.NoError(t, err)
	out := resolved.(map[string]any)
	encoded := base64.StdEncoding.EncodeToString(imgBytes)
	assert.Equal(t, "data:image/webp;base64,"+encoded, out["asDataUrl"])
	assert.Equal(t, encoded, out["asBase64"])
}
