package relay

import (
	"bytes"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const maxGeminiLogResponseBytes = 32 << 20

func isGeminiLogImageModel(model string) bool {
	name := strings.ToLower(strings.TrimSpace(model))
	name = name[strings.LastIndexByte(name, '/')+1:]
	if strings.HasPrefix(name, "gemini-") && (strings.HasSuffix(name, "-image") || strings.Contains(name, "-image-")) {
		return true
	}
	for _, alias := range []string{"gemini-nano-banana", "nano-banana", "nano_banana", "nano banana", "nanobanana", "banana", "banana2", "bananapro"} {
		if name == alias || strings.HasPrefix(name, alias+"-") || strings.HasPrefix(name, alias+"_") || strings.HasPrefix(name, alias+" ") {
			return true
		}
	}
	return false
}

func shouldCaptureGeminiLogImages(requestedModel, mappedModel string, request any) bool {
	if isGeminiLogImageModel(requestedModel) || isGeminiLogImageModel(mappedModel) {
		return true
	}
	switch req := request.(type) {
	case *dto.GeneralOpenAIRequest:
		if req == nil {
			return false
		}
		if isGeminiLogImageModel(req.Model) || hasGeminiLogImageConfig(req.ImageConfig) {
			return true
		}
		if len(req.Modalities) > 0 {
			var modalities []string
			if common.UnmarshalNoCopy(req.Modalities, &modalities) == nil && hasGeminiLogImageModality(modalities) {
				return true
			}
		}
		return len(req.ExtraBody) > 0 && hasGeminiLogImageConfig([]byte(gjson.GetBytes(req.ExtraBody, "google.image_config").Raw))
	case *dto.GeminiChatRequest:
		return req != nil && (hasGeminiLogImageModality(req.GenerationConfig.ResponseModalities) ||
			hasGeminiLogImageConfig(req.GenerationConfig.ImageConfig))
	}
	return false
}

func hasGeminiLogImageModality(modalities []string) bool {
	return slices.ContainsFunc(modalities, func(modality string) bool {
		return strings.EqualFold(strings.TrimSpace(modality), "image")
	})
}

func hasGeminiLogImageConfig(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 2 && raw[0] == '{' && raw[len(raw)-1] == '}' && len(bytes.TrimSpace(raw[1:len(raw)-1])) > 0
}

type geminiLogResponseWriter struct {
	*imageResponseCaptureWriter
	failed bool
}

func (w *geminiLogResponseWriter) Write(data []byte) (int, error) {
	n, err := w.imageResponseCaptureWriter.Write(data)
	w.failed = w.failed || err != nil || n != len(data)
	return n, err
}

func (w *geminiLogResponseWriter) WriteString(data string) (int, error) {
	n, err := w.imageResponseCaptureWriter.WriteString(data)
	w.failed = w.failed || err != nil || n != len(data)
	return n, err
}

// Preserve keepalive and http.ResponseController access through the capture.
func (w *geminiLogResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func withGeminiLogCapture[T any](
	c *gin.Context,
	info *relaycommon.RelayInfo,
	enabled bool,
	respond func() (T, *types.NewAPIError),
) (T, *types.NewAPIError) {
	if !enabled || !common.LogConsumeEnabled || c.Writer == nil {
		return respond()
	}
	original := c.Writer
	capture := &geminiLogResponseWriter{imageResponseCaptureWriter: newImageResponseCaptureWriter(original, maxGeminiLogResponseBytes)}
	c.Writer = capture
	defer func() { c.Writer = original }()

	usage, apiErr := respond()
	c.Writer = original
	if apiErr != nil || capture.failed {
		return usage, apiErr
	}
	status := capture.Status()
	raw := bytes.TrimSpace(capture.Bytes())
	if status < 200 || status >= 300 || len(raw) == 0 {
		return usage, apiErr
	}
	stream := isResponsesEventStreamContentType(capture.Header().Get("Content-Type"))
	// Chat via Responses can buffer an upstream SSE stream into a JSON reply
	// while passing through the upstream Content-Type.
	if raw[0] == '{' || raw[0] == '[' {
		stream = false
	}
	if stream && info.StreamStatus != nil {
		outcome := info.StreamStatus.OutcomeSnapshot()
		if !info.StreamStatus.IsNormalEnd() || outcome.HasErrors ||
			(outcome.Response != relaycommon.ResponseOutcomeUnknown && outcome.Response != relaycommon.ResponseOutcomeCompleted) ||
			(outcome.ExpectsTerminal && outcome.Response != relaycommon.ResponseOutcomeCompleted) {
			return usage, apiErr
		}
	}
	if !info.PerformanceBusinessRejection || geminiLogHasPartialCandidateSuccess(raw, stream) {
		collectGeminiLogMedia(info, raw, stream)
	}
	return usage, apiErr
}

// The relay's business rejection flag also covers an individual candidate.
// Only bypass it when the wire response identifies both a filtered and a
// successful candidate. In a stream, array position is not an identity.
func geminiLogHasPartialCandidateSuccess(raw []byte, stream bool) bool {
	const (
		candidateCompleted = 1 << iota
		candidateFiltered
	)
	outcomes := make(map[geminiLogImageTrack]int)
	record := func(index *int, position int, native bool, reason string) bool {
		if index != nil {
			position = *index
		} else if stream {
			return false
		}
		if position < 0 || position >= maxGeminiLogImages {
			return false
		}
		track := geminiLogImageTrack{native: native, index: position}
		outcome := outcomes[track]
		switch strings.ToLower(reason) {
		case "stop":
			outcome |= candidateCompleted
		case "content_filter", "safety", "blocked":
			outcome |= candidateFiltered
		case "recitation", "blocklist",
			"prohibited_content", "spii", "image_safety", "image_prohibited_content", "image_recitation":
			if !native {
				return false
			}
			outcome |= candidateFiltered
		case "", "finish_reason_unspecified":
		default:
			return false
		}
		outcomes[track] = outcome
		return true
	}
	accept := func(payload []byte) bool {
		var envelope geminiLogImageEnvelope
		if common.UnmarshalNoCopy(payload, &envelope) != nil || geminiLogHasJSON(envelope.Error) ||
			geminiLogFailedEvent(envelope.Type) || envelope.PromptFeedback.BlockReason != "" {
			return false
		}
		for pos, choice := range envelope.Choices {
			if !record(choice.Index, pos, false, choice.FinishReason) {
				return false
			}
		}
		for pos, candidate := range envelope.Candidates {
			if !record(candidate.Index, pos, true, candidate.FinishReason) {
				return false
			}
		}
		return true
	}
	if stream {
		if !scanGeminiLogEvents(raw, accept) {
			return false
		}
	} else if !accept(raw) {
		return false
	}
	var chatCompleted, chatFiltered, nativeCompleted, nativeFiltered bool
	for track, outcome := range outcomes {
		if outcome == 0 {
			// The extractor only drops explicitly filtered tracks. Do not
			// publish a third track whose completion is still unknown.
			return false
		}
		isFiltered := outcome&candidateFiltered != 0
		if track.native {
			nativeFiltered = nativeFiltered || isFiltered
			nativeCompleted = nativeCompleted || !isFiltered
		} else {
			chatFiltered = chatFiltered || isFiltered
			chatCompleted = chatCompleted || !isFiltered
		}
	}
	return (chatCompleted && chatFiltered) || (nativeCompleted && nativeFiltered)
}

func collectGeminiLogMedia(info *relaycommon.RelayInfo, raw []byte, stream bool) {
	extractGeminiLogImages(raw, stream, func(mediaURL, encoded string) {
		if len(info.GeneratedMedia) >= maxGeminiLogImages {
			return
		}
		if encoded != "" {
			mediaURL = service.SaveLogImagePreview(info.UserId, encoded)
		}
		if mediaURL == "" {
			return
		}
		for _, item := range info.GeneratedMedia {
			if item.Type == "image" && item.URL == mediaURL {
				return
			}
		}
		info.GeneratedMedia = append(info.GeneratedMedia, relaycommon.GeneratedMediaItem{Type: "image", URL: mediaURL})
	})
}
