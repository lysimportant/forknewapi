package relay

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImageResponseCaptureWriter(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	t.Run("captures JSON image response while forwarding bytes", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		capture := newImageResponseCaptureWriter(c.Writer, maxCapturedImageResponseBytes)
		c.Writer = capture

		payload := `{"data":[{"url":"https://img.example.test/a.png"},{"url":"https://img.example.test/b.png"}]}`
		c.Data(http.StatusOK, "application/json", []byte(payload))

		assert.Equal(t, payload, recorder.Body.String())
		media := service.ExtractGeneratedMediaFromJSON(capture.Bytes(), "image")
		require.Len(t, media, 2)
		assert.Equal(t, "https://img.example.test/a.png", media[0].URL)
		assert.Equal(t, "https://img.example.test/b.png", media[1].URL)
	})

	t.Run("drops buffer on oversized base64 payload without truncating client response", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		capture := newImageResponseCaptureWriter(c.Writer, 128)
		c.Writer = capture

		large := `{"data":[{"b64_json":"` + strings.Repeat("A", 512) + `"}]}`
		_, err := capture.WriteString(large)
		require.NoError(t, err)

		assert.Equal(t, large, recorder.Body.String())
		assert.Nil(t, capture.Bytes())
	})
}

func TestExtractGeminiLogImages(t *testing.T) {
	type image struct{ URL, Base64 string }
	tests := []struct {
		name   string
		raw    string
		stream bool
		want   []image
	}{
		{
			name: "assistant images and content preserve order and deduplicate",
			raw: `{"choices":[
				{"message":{"role":"assistant","images":[
					{"type":"image_url","image_url":{"url":"https://img.example.test/first.png"}},
					{"type":"imageUrl","imageUrl":"https://img.example.test/second.webp"},
					{"b64_json":"QUJDRA=="}
				],"content":[
					{"type":"image_url","image_url":{"url":"https://img.example.test/first.png"}},
					{"type":"text","text":"![third](https://img.example.test/third.jpg) [link](https://img.example.test/link.png)"},
					{"type":"image_url","image_url":"data:image/png;base64,QUJDRA=="},
					{"type":"text","text":" https://img.example.test/fourth.gif "}
				]}},
				{"message":{"role":"user","content":"![private](https://img.example.test/user.png)"}}
			]}`,
			want: []image{
				{URL: "https://img.example.test/first.png"},
				{URL: "https://img.example.test/second.webp"},
				{Base64: "QUJDRA=="},
				{URL: "https://img.example.test/third.jpg"},
				{URL: "https://img.example.test/fourth.gif"},
			},
		},
		{
			name: "native Gemini images and media MIME validation",
			raw: `{"candidates":[{"content":{"role":"model","parts":[
				{"thought":true,"inlineData":{"mimeType":"image/png","data":"TUlORFNFVA=="}},
				{"inlineData":{"mimeType":"image/webp","data":"V0VCUA=="}},
				{"inline_data":{"mime_type":"image/png","data":"UE5H"}},
				{"fileData":{"mimeType":"image/png","fileUri":"https://img.example.test/assets/abc"}},
				{"file_data":{"mime_type":"image/jpeg","file_uri":"https://img.example.test/native.jpg"}},
				{"fileData":{"mimeType":"application/pdf","fileUri":"https://img.example.test/document.png"}},
				{"fileData":{"mimeType":"image/png","fileUri":"gs://bucket/object.png"}},
				{"inline_data":{"mime_type":"audio/wav","data":"QVVESU8="}},
				{"functionResponse":{"response":{"text":"![ignored](https://img.example.test/tool.png)"}}},
				{"text":"data:image/gif;base64,R0lG"}
			]}}]}`,
			want: []image{
				{Base64: "V0VCUA=="},
				{Base64: "UE5H"},
				{URL: "https://img.example.test/assets/abc"},
				{URL: "https://img.example.test/native.jpg"},
				{Base64: "R0lG"},
			},
		},
		{
			name: "only explicit safe image targets",
			raw: `{"choices":[{"message":{"content":[
				{"type":"text","text":"Here is https://img.example.test/plain.png"},
				{"type":"text","text":"[ordinary](https://img.example.test/link.png)"},
				{"type":"text","text":"https://img.example.test/article"},
				{"type":"image_url","image_url":"https://img.example.test/signed.png?X-Amz-Signature=fixture"},
				{"type":"image_url","image_url":"https://img.example.test/fragments.png#fixture"},
				{"type":"image_url","image_url":"https://fixture-user@img.example.test/identity.png"},
				{"type":"image_url","image_url":"http://127.0.0.1/private.png"},
				{"type":"image_url","image_url":"http://img.internal/private.png"},
				{"type":"image_url","image_url":"https://api.example.test/v1/videos/task/content"},
				{"type":"image_url","image_url":"https://api.example.test/api/proxy/media.png"},
				{"type":"image_url","image_url":"data:image/svg+xml;base64,U1ZH"},
				{"type":"image_url","image_url":"https://img.example.test/untrusted.svg"},
				{"type":"image_url","image_url":"javascript:alert(1)"},
				{"type":"tool_result","image_url":"https://img.example.test/tool-result.png"},
				{"type":"input_text","text":"![user](https://img.example.test/input.png)"},
				{"type":"text","text":"![image](<https://img.example.test/accepted.png> \"title\")"}
			],"reasoning_content":"![private](https://img.example.test/reasoning.png)",
			"tool_calls":[{"function":{"arguments":"![private](https://img.example.test/tool.png)"}}]}}],
			"messages":[{"role":"user","content":"https://img.example.test/request.png"}]}`,
			want: []image{{URL: "https://img.example.test/accepted.png"}},
		},
		{
			name: "ignore error envelope",
			raw:  `{"error":{"message":"not available"},"choices":[{"message":{"content":"https://img.example.test/error.png"}}]}`,
		},
		{
			name:   "stream deltas with fragmented markdown and multiline data",
			stream: true,
			raw: ": keep-alive\r\n" +
				"data: {\"choices\":[\r\n" +
				"data: {\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"![one](https://img.example.test/\"}}]}\r\n\r\n" +
				"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"first.png)\"}}]}\n\n" +
				"data: {\"choices\":[{\"index\":0,\"delta\":{\"images\":[{\"image_url\":\"https://img.example.test/second.png\"}]}}]}\n" +
				"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"inlineData\":{\"mimeType\":\"image/png\",\"data\":\"cGl4ZWw=\"}}]}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"role\":\"tool\",\"content\":\"https://img.example.test/tool.png\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\"https://img.example.test/still-tool.png\"}}]}\n\n" +
				"data: [DONE]\n\n" +
				"data: {\"choices\":[{\"delta\":{\"images\":[{\"image_url\":\"https://img.example.test/unreachable.png\"}]}}]}\n\n",
			want: []image{
				{URL: "https://img.example.test/first.png"},
				{URL: "https://img.example.test/second.png"},
				{Base64: "cGl4ZWw="},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []image
			extractGeminiLogImages([]byte(tt.raw), tt.stream, func(url, inlineBase64 string) {
				got = append(got, image{URL: url, Base64: inlineBase64})
			})
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("rejects the whole stream after an error", func(t *testing.T) {
		const first = "data: " + `{"choices":[{"index":0,"delta":{"images":[{"image_url":"https://img.example.test/partial.png"}]}}]}` + "\n\n"
		for _, tt := range []struct{ name, terminal string }{
			{"SSE error event", "event: error\n" + "data: " + `{"message":"fixture failure"}` + "\n\n"},
			{"JSON error envelope", "data: " + `{"error":{"message":"fixture failure"}}` + "\n\n"},
			{"failed completion type", "data: " + `{"type":"response.failed","response":{"status":"failed"}}` + "\n\n"},
			{"native prompt rejection", "data: " + `{"promptFeedback":{"blockReason":"SAFETY"}}` + "\n\n"},
			{"malformed multiline frame", strings.Repeat("data: {\"nested\":{}\n", 4096) + "\n"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				extractGeminiLogImages([]byte(first+tt.terminal+"data: [DONE]\n\n"), true, func(string, string) {
					t.Fatal("failed stream emitted an image")
				})
			})
		}
	})

	t.Run("drops filtered choices and keeps other images", func(t *testing.T) {
		raw := strings.Join([]string{
			`data: {"choices":[{"index":0,"delta":{"content":"![x](https://img.example.test/filtered.png)"}},{"index":1,"delta":{"images":[{"image_url":"https://img.example.test/kept.png"}]}}]}`,
			`data: {"choices":[{"index":0,"finish_reason":"content_filter"},{"index":1,"finish_reason":"stop"}]}`,
			`data: {"choices":[{"index":0,"delta":{"role":"assistant","images":[{"image_url":"https://img.example.test/after-filter.png"}]}}]}`,
			`data: [DONE]`,
		}, "\n\n")
		var got []image
		extractGeminiLogImages([]byte(raw), true, func(url, base64 string) {
			got = append(got, image{URL: url, Base64: base64})
		})
		assert.Equal(t, []image{{URL: "https://img.example.test/kept.png"}}, got)
	})

	t.Run("drops unsafe native candidates and deduplicates surviving images", func(t *testing.T) {
		raw := strings.Join([]string{
			`data: {"candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"https://img.example.test/blocked.png"},{"inlineData":{"mimeType":"image/png","data":"UE5H"}}]}},{"index":1,"content":{"role":"model","parts":[{"inlineData":{"mimeType":"image/png","data":"UE5H"}}]}}]}`,
			`data: {"candidates":[{"index":0,"finishReason":"IMAGE_SAFETY"},{"index":1,"finishReason":"STOP"}]}`,
		}, "\n\n")
		var got []image
		extractGeminiLogImages([]byte(raw), true, func(url, base64 string) {
			got = append(got, image{URL: url, Base64: base64})
		})
		assert.Equal(t, []image{{Base64: "UE5H"}}, got)
	})

	t.Run("extracts a long Markdown inline image", func(t *testing.T) {
		const start = `{"choices":[{"message":{"content":"![image](data:image/png;base64,`
		const end = `) ![next](https://img.example.test/next.png)"}}]}`
		base64 := strings.Repeat("QUJD", 32<<10)
		var got []image
		extractGeminiLogImages([]byte(start+base64+end), false, func(url, inlineBase64 string) {
			got = append(got, image{URL: url, Base64: inlineBase64})
		})
		assert.Equal(t, []image{{Base64: base64}, {URL: "https://img.example.test/next.png"}}, got)
	})

	t.Run("keeps at most twenty-four distinct images", func(t *testing.T) {
		var parts []string
		for index := range 40 {
			parts = append(parts, fmt.Sprintf(`{"image_url":"https://img.example.test/%d.png"}`, index))
		}
		raw := `{"choices":[{"message":{"images":[` + strings.Join(parts, ",") + `]}}]}`
		var got []string
		extractGeminiLogImages([]byte(raw), false, func(url, _ string) {
			got = append(got, url)
		})
		require.Len(t, got, 24)
		assert.Equal(t, "https://img.example.test/0.png", got[0])
		assert.Equal(t, "https://img.example.test/23.png", got[23])
	})
}
