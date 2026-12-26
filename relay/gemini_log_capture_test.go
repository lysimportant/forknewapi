package relay

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShouldCaptureGeminiLogImages(t *testing.T) {
	for _, tc := range []struct {
		name, requested, mapped string
		request                 any
		want                    bool
	}{
		{name: "Nano-banana-Pro alias", requested: "Nano-banana-Pro", want: true},
		{name: "Nano Banana preview alias", requested: "nano-banana-pro-preview", want: true},
		{name: "Gemini Nano Banana 2.1", requested: "gemini-nano-banana-2.1", want: true},
		{name: "mapped Gemini Nano Banana 2.1", requested: "studio-model", mapped: "models/Gemini-Nano-Banana-2.1", want: true},
		{name: "unrelated similarly named model", requested: "gemini-nano-bananarama"},
		{name: "native image model", requested: "gemini-3-pro-image-preview", want: true},
		{name: "mapped to native image model", requested: "studio-model", mapped: "gemini-3-pro-image-preview", want: true},
		{name: "ordinary chat", requested: "gemini-3.1-pro-preview", mapped: "gemini-3.1-pro-preview"},
		{
			name: "converted chat names an image model", requested: "studio-model",
			request: &dto.GeneralOpenAIRequest{Model: "gemini-nano-banana-2.1"}, want: true,
		},
		{
			name: "chat requests image output", requested: "studio-model",
			request: &dto.GeneralOpenAIRequest{Modalities: common.RawMessage(`["text","IMAGE"]`)}, want: true,
		},
		{
			name: "chat image configuration", requested: "studio-model",
			request: &dto.GeneralOpenAIRequest{ImageConfig: common.RawMessage(`{"aspectRatio":"1:1"}`)}, want: true,
		},
		{
			name: "chat extra body image configuration", requested: "studio-model",
			request: &dto.GeneralOpenAIRequest{ExtraBody: common.RawMessage(`{"google":{"image_config":{"image_size":"2K"}}}`)}, want: true,
		},
		{
			name: "chat image input does not request image output", requested: "studio-model",
			request: &dto.GeneralOpenAIRequest{
				Modalities: common.RawMessage(`["text"]`),
				Messages: []dto.Message{{Role: "user", Content: []any{
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://uploads.example.test/input.png"}},
				}}},
			},
		},
		{
			name: "chat modalities must be an array and image configuration must be an object", requested: "studio-model",
			request: &dto.GeneralOpenAIRequest{
				Modalities: common.RawMessage(`"image"`), ImageConfig: common.RawMessage(`null`),
			},
		},
		{
			name: "native Gemini image response requested explicitly", requested: "studio-model",
			request: &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{
				ResponseModalities: []string{"TEXT", "IMAGE"},
			}}, want: true,
		},
		{
			name: "native Gemini image configuration", requested: "studio-model",
			request: &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{
				ImageConfig: common.RawMessage(`{"aspectRatio":"16:9"}`),
			}}, want: true,
		},
		{
			name: "text response with image input", requested: "gemini-3.1-pro-preview",
			request: &dto.GeminiChatRequest{
				GenerationConfig: dto.GeminiChatGenerationConfig{ResponseModalities: []string{"TEXT"}},
				Contents: []dto.GeminiChatContent{{Role: "user", Parts: []dto.GeminiPart{{
					InlineData: &dto.GeminiInlineData{MimeType: "image/png", Data: "aW1hZ2U="},
				}}}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, shouldCaptureGeminiLogImages(tc.requested, tc.mapped, tc.request))
		})
	}
}

func TestWithGeminiLogCapture(t *testing.T) {
	logConsumeEnabled := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = logConsumeEnabled })

	const imageURL = "https://generated.example.test/preview.png"
	const chatResponse = `{"choices":[{"message":{"role":"assistant","content":"Generated image: ![preview](` + imageURL + `)"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`
	const nativeResponse = `{"candidates":[{"index":0,"content":{"role":"model","parts":[{"fileData":{"mimeType":"image/png","fileUri":"` + imageURL + `"}}]},"finishReason":"STOP"}]}`
	for _, tc := range []struct {
		name, requested, mapped, path, contentType string
		frames                                     []string
		streamEnd                                  relaycommon.StreamEndReason
		fails, wantPreview                         bool
	}{
		{
			name: "OpenAI JSON", requested: "Nano-banana-Pro", path: "/v1/chat/completions",
			contentType: "application/json", frames: []string{chatResponse}, wantPreview: true,
		},
		{
			name: "native Gemini SSE with mapped model", requested: "studio-model", mapped: "gemini-3-pro-image-preview",
			path: "/v1beta/models/studio-model:streamGenerateContent?alt=sse", contentType: "text/event-stream",
			frames:    []string{": keep-alive\n\n", "data: " + nativeResponse + "\n\n", "data: [DONE]\n\n"},
			streamEnd: relaycommon.StreamEndReasonDone, wantPreview: true,
		},
		{
			name: "ordinary chat", requested: "gemini-3.1-pro-preview", path: "/v1/chat/completions",
			contentType: "application/json", frames: []string{chatResponse},
		},
		{
			name: "adapter error after image response", requested: "Nano-banana-Pro", path: "/v1/chat/completions",
			contentType: "application/json", frames: []string{chatResponse}, fails: true,
		},
		{
			name: "interrupted stream with earlier image frame", requested: "Nano-banana-Pro", path: "/v1/chat/completions",
			contentType: "text/event-stream", frames: []string{"data: " + nativeResponse + "\n\n"},
			streamEnd: relaycommon.StreamEndReasonTimeout,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, nil)
			original := c.Writer
			stream := tc.streamEnd != relaycommon.StreamEndReasonNone
			info := &relaycommon.RelayInfo{IsStream: stream}
			usage := &dto.Usage{PromptTokens: 3, CompletionTokens: 4, TotalTokens: 7}
			var upstreamErr *types.NewAPIError
			if tc.fails {
				upstreamErr = types.NewError(assert.AnError, types.ErrorCodeBadResponse)
			}

			enabled := shouldCaptureGeminiLogImages(tc.requested, tc.mapped, nil)
			gotUsage, gotErr := withGeminiLogCapture(c, info, enabled, func() (*dto.Usage, *types.NewAPIError) {
				c.Writer.Header().Set("Content-Type", tc.contentType)
				c.Writer.Header().Set("X-Test-Response", "fixture")
				for i, frame := range tc.frames {
					if i == 0 {
						n, err := c.Writer.Write([]byte(frame))
						require.NoError(t, err)
						require.Equal(t, len(frame), n)
					} else {
						n, err := c.Writer.WriteString(frame)
						require.NoError(t, err)
						require.Equal(t, len(frame), n)
					}
					if stream {
						c.Writer.Flush()
					}
				}
				if stream {
					info.StreamStatus = relaycommon.NewStreamStatus()
					info.StreamStatus.SetEndReason(tc.streamEnd, nil)
				}
				return usage, upstreamErr
			})

			assert.Same(t, usage, gotUsage)
			if tc.fails {
				assert.Same(t, upstreamErr, gotErr)
			} else {
				assert.Nil(t, gotErr)
			}
			assert.Same(t, original, c.Writer)
			assert.Equal(t, strings.Join(tc.frames, ""), recorder.Body.String())
			assert.Equal(t, http.StatusOK, recorder.Code)
			assert.Equal(t, tc.contentType, recorder.Header().Get("Content-Type"))
			assert.Equal(t, "fixture", recorder.Header().Get("X-Test-Response"))
			assert.Equal(t, stream, recorder.Flushed)
			if tc.wantPreview {
				assert.Equal(t, []relaycommon.GeneratedMediaItem{{Type: "image", URL: imageURL}}, info.GeneratedMedia)
			} else {
				assert.Empty(t, info.GeneratedMedia)
			}
		})
	}
}

func TestGeminiInlinePreviewCapture(t *testing.T) {
	logConsumeEnabled := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = logConsumeEnabled })

	var goodPNG, blockedPNG bytes.Buffer
	require.NoError(t, png.Encode(&goodPNG, image.NewGray(image.Rect(0, 0, 2, 2))))
	require.NoError(t, png.Encode(&blockedPNG, image.NewGray(image.Rect(0, 0, 3, 3))))
	encoded := base64.StdEncoding.EncodeToString(goodPNG.Bytes())
	blockedEncoded := base64.StdEncoding.EncodeToString(blockedPNG.Bytes())
	markdown := "![preview](data:image/png;base64," + encoded + ")"
	chat := `{"choices":[{"index":0,"message":{"role":"assistant","content":"` + markdown + " " + markdown + `"},"finish_reason":"stop"}]}`
	native := `{"candidates":[{"index":0,"content":{"role":"model","parts":[{"inlineData":{"mimeType":"image/png","data":"` + encoded + `"}}]},"finishReason":"STOP"}]}`
	provisional := `{"candidates":[{"index":1,"content":{"role":"model","parts":[{"inlineData":{"mimeType":"image/png","data":"` + blockedEncoded + `"}}]}}]}`
	rejected := `{"candidates":[{"index":1,"finishReason":"IMAGE_SAFETY"}]}`
	entireResponseBlocked := `{"promptFeedback":{"blockReason":"SAFETY"}}`
	event := func(body string) string { return "data: " + body + "\n\n" }

	for _, tc := range []struct {
		name, body                string
		streamEnd                 relaycommon.StreamEndReason
		rejected, wantPreview     bool
		storeDisabled, storeFails bool
		adapterFails              bool
	}{
		{name: "duplicate Markdown image stores one private preview", body: chat, wantPreview: true},
		{name: "native Gemini inline image", body: native, wantPreview: true},
		{
			name: "native SSE inline image", body: event(native) + event("[DONE]"),
			streamEnd: relaycommon.StreamEndReasonDone, wantPreview: true,
		},
		{
			name:      "SSE retains successful indexed candidate and discards filtered bytes",
			body:      event(provisional) + event(native) + event(rejected) + event("[DONE]"),
			streamEnd: relaycommon.StreamEndReasonDone, rejected: true, wantPreview: true,
		},
		{
			name:      "SSE with ambiguous candidate identity stores nothing",
			body:      event(strings.Replace(native, `"index":0,`, "", 1)) + event(rejected) + event("[DONE]"),
			streamEnd: relaycommon.StreamEndReasonDone, rejected: true,
		},
		{
			name: "SSE does not store an unconfirmed third candidate",
			body: event(native) + event(rejected) +
				event(strings.Replace(provisional, `"index":1,`, `"index":2,`, 1)) + event("[DONE]"),
			streamEnd: relaycommon.StreamEndReasonDone, rejected: true,
		},
		{
			name:      "whole response moderation discards earlier images",
			body:      event(native) + event(rejected) + event(entireResponseBlocked) + event("[DONE]"),
			streamEnd: relaycommon.StreamEndReasonDone, rejected: true,
		},
		{
			name:      "only a filtered candidate cannot be stored",
			body:      event(provisional) + event(rejected) + event("[DONE]"),
			streamEnd: relaycommon.StreamEndReasonDone, rejected: true,
		},
		{
			name: "stream error discards earlier images", body: event(native),
			streamEnd: relaycommon.StreamEndReasonTimeout,
		},
		{name: "adapter error does not write a preview", body: chat, adapterFails: true},
		{name: "disabled cache preserves response", body: native, storeDisabled: true},
		{name: "unavailable cache preserves response", body: native, storeFails: true},
		{
			name: "decoded bytes must be a valid image",
			body: strings.ReplaceAll(native, encoded, base64.StdEncoding.EncodeToString([]byte("fixture-invalid-png"))),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cacheDir := dir
			existingFiles := 0
			if tc.storeDisabled {
				cacheDir = ""
			} else if tc.storeFails {
				cacheDir = filepath.Join(dir, "not-a-directory")
				require.NoError(t, os.WriteFile(cacheDir, []byte("fixture"), 0o600))
				existingFiles = 1
			}
			t.Setenv("LOG_IMAGE_PREVIEW_DIR", cacheDir)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			originalWriter := c.Writer
			const owner = 17
			stream := tc.streamEnd != relaycommon.StreamEndReasonNone
			info := &relaycommon.RelayInfo{UserId: owner, IsStream: stream}
			usage := &dto.Usage{PromptTokens: 3, CompletionTokens: 4, TotalTokens: 7}
			var upstreamErr *types.NewAPIError
			if tc.adapterFails {
				upstreamErr = types.NewError(assert.AnError, types.ErrorCodeBadResponse)
			}

			gotUsage, gotErr := withGeminiLogCapture(c, info, true, func() (*dto.Usage, *types.NewAPIError) {
				c.Writer.Header().Set("Content-Type", "application/json")
				if stream {
					c.Writer.Header().Set("Content-Type", "text/event-stream")
					info.StreamStatus = relaycommon.NewStreamStatus()
					info.StreamStatus.SetEndReason(tc.streamEnd, nil)
					info.StreamStatus.RequireTerminal()
					if tc.streamEnd == relaycommon.StreamEndReasonDone {
						info.StreamStatus.MarkCompleted()
					}
				}
				info.PerformanceBusinessRejection = tc.rejected
				_, err := c.Writer.WriteString(tc.body)
				require.NoError(t, err)
				return usage, upstreamErr
			})

			assert.Same(t, usage, gotUsage)
			assert.Equal(t, upstreamErr, gotErr)
			assert.Same(t, originalWriter, c.Writer)
			assert.Equal(t, tc.body, recorder.Body.String())
			assert.Equal(t, http.StatusOK, recorder.Code)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			if !tc.wantPreview {
				assert.Empty(t, info.GeneratedMedia)
				assert.Len(t, entries, existingFiles)
				return
			}
			require.Len(t, info.GeneratedMedia, 1)
			assert.Len(t, entries, 1)
			preview := info.GeneratedMedia[0]
			assert.Equal(t, "image", preview.Type)
			require.Regexp(t, `^/api/log/media/[0-9a-f]{32}$`, preview.URL)
			previewID := strings.TrimPrefix(preview.URL, "/api/log/media/")
			data, mime := service.ReadLogImagePreview(previewID, owner, false)
			assert.Equal(t, "image/png", mime)
			assert.Equal(t, goodPNG.Bytes(), data)
			data, _ = service.ReadLogImagePreview(previewID, owner+1, false)
			assert.Empty(t, data)
		})
	}
}
