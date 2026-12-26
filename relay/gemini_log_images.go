package relay

import (
	"bytes"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
)

const (
	maxGeminiLogImages      = 24
	maxGeminiLogImageBase64 = 24 << 20
	maxGeminiLogImageURL    = 2048
	maxGeminiLogImageParts  = 512
)

var (
	geminiLogMarkdownImage = regexp.MustCompile("!\\[[^\\]\\r\\n]*\\]\\(\\s*(?:<([^<>\\r\\n]+)>|([^\\s<>()]+))(?:\\s+(?:\"[^\"\\r\\n]*\"|'[^'\\r\\n]*'))?\\s*\\)")
	geminiLogPublicHost    = regexp.MustCompile("^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$")
	geminiLogSharedIP      = netip.MustParsePrefix("100.64.0.0/10")
)

type geminiLogImageMessage struct {
	Role    string            `json:"role"`
	Thought bool              `json:"thought"`
	Images  common.RawMessage `json:"images"`
	Content common.RawMessage `json:"content"`
}

type geminiLogInlineImage struct {
	MimeType    string `json:"mimeType"`
	MimeTypeAlt string `json:"mime_type"`
	Data        string `json:"data"`
}

type geminiLogFileImage struct {
	MimeType    string `json:"mimeType"`
	MimeTypeAlt string `json:"mime_type"`
	URI         string `json:"fileUri"`
	URIAlt      string `json:"file_uri"`
}

type geminiLogImagePart struct {
	Type             string                `json:"type"`
	Role             string                `json:"role"`
	Thought          bool                  `json:"thought"`
	Text             string                `json:"text"`
	ImageURL         common.RawMessage     `json:"image_url"`
	ImageURLV2       common.RawMessage     `json:"imageUrl"`
	URL              string                `json:"url"`
	Base64           string                `json:"b64_json"`
	InlineData       *geminiLogInlineImage `json:"inlineData"`
	InlineDataAlt    *geminiLogInlineImage `json:"inline_data"`
	FileData         *geminiLogFileImage   `json:"fileData"`
	FileDataAlt      *geminiLogFileImage   `json:"file_data"`
	FunctionCall     common.RawMessage     `json:"functionCall"`
	FunctionCallAlt  common.RawMessage     `json:"function_call"`
	FunctionReply    common.RawMessage     `json:"functionResponse"`
	FunctionReplyAlt common.RawMessage     `json:"function_response"`
	ToolCalls        common.RawMessage     `json:"tool_calls"`
}

type geminiLogImageEnvelope struct {
	Error          common.RawMessage `json:"error"`
	Type           string            `json:"type"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Choices []struct {
		Index        *int                   `json:"index"`
		FinishReason string                 `json:"finish_reason"`
		Message      *geminiLogImageMessage `json:"message"`
		Delta        *geminiLogImageMessage `json:"delta"`
	} `json:"choices"`
	Candidates []struct {
		Index        *int   `json:"index"`
		FinishReason string `json:"finishReason"`
		Content      struct {
			Role  string              `json:"role"`
			Parts []common.RawMessage `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

type geminiLogImageTrack struct {
	native bool
	index  int
}

type geminiLogImageCandidate struct {
	track       geminiLogImageTrack
	url, base64 string
	text        string
	fragments   *strings.Builder
}

// extractGeminiLogImages reads only assistant image-bearing output fields. It
// never resolves or fetches a URL, and the caller validates inline image bytes.
func extractGeminiLogImages(raw []byte, stream bool, emit func(url, inlineBase64 string)) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || emit == nil {
		return
	}
	var candidates []geminiLogImageCandidate
	pending := make(map[geminiLogImageTrack]*strings.Builder)
	roleExcluded := make(map[geminiLogImageTrack]bool)
	rejected := make(map[geminiLogImageTrack]bool)
	reject := func(key geminiLogImageTrack) {
		rejected[key] = true
		delete(pending, key)
	}
	add := func(key geminiLogImageTrack, candidate geminiLogImageCandidate) {
		delete(pending, key)
		if len(candidates) < maxGeminiLogImageParts {
			candidate.track = key
			candidates = append(candidates, candidate)
		}
	}
	addText := func(key geminiLogImageTrack, text string, fragmented bool) {
		if text == "" || len(text) > maxGeminiLogImageBase64+maxGeminiLogImageURL {
			return
		}
		if builder := pending[key]; fragmented && builder != nil {
			if builder.Len()+len(text) <= maxGeminiLogImageBase64+maxGeminiLogImageURL {
				builder.WriteString(text)
			} else {
				builder.Reset()
				roleExcluded[key] = true
			}
			return
		}
		if len(candidates) >= maxGeminiLogImageParts {
			return
		}
		if !fragmented {
			add(key, geminiLogImageCandidate{text: text})
			return
		}
		builder := &strings.Builder{}
		builder.WriteString(text)
		add(key, geminiLogImageCandidate{fragments: builder})
		pending[key] = builder
	}

	addPart := func(key geminiLogImageTrack, data common.RawMessage, imageList, fragmented bool) {
		if roleExcluded[key] || len(data) == 0 {
			return
		}
		if value, ok := geminiLogJSONString(data); ok {
			if imageList {
				add(key, geminiLogImageCandidate{url: value})
			} else {
				addText(key, value, fragmented)
			}
			return
		}
		var part geminiLogImagePart
		if common.UnmarshalNoCopy(data, &part) != nil || part.Thought || !geminiLogAssistantRole(part.Role) ||
			geminiLogHasJSON(part.FunctionCall) || geminiLogHasJSON(part.FunctionCallAlt) ||
			geminiLogHasJSON(part.FunctionReply) || geminiLogHasJSON(part.FunctionReplyAlt) || geminiLogHasJSON(part.ToolCalls) {
			return
		}
		switch part.Type {
		case "", "image", "image_url", "imageUrl", "output_image", "text", "output_text":
		default:
			return
		}
		for _, target := range []common.RawMessage{part.ImageURL, part.ImageURLV2} {
			if value, ok := geminiLogJSONString(target); ok {
				add(key, geminiLogImageCandidate{url: value})
			} else if len(target) > 0 {
				var object struct {
					URL string `json:"url"`
				}
				if common.Unmarshal(target, &object) == nil && object.URL != "" {
					add(key, geminiLogImageCandidate{url: object.URL})
				}
			}
		}
		if (imageList || part.Type == "image" || part.Type == "image_url" || part.Type == "imageUrl" || part.Type == "output_image") && part.URL != "" {
			add(key, geminiLogImageCandidate{url: part.URL})
		}
		if part.Base64 != "" {
			add(key, geminiLogImageCandidate{base64: part.Base64})
		}
		inline := part.InlineData
		if inline == nil {
			inline = part.InlineDataAlt
		}
		if inline != nil && geminiLogImageMIME(geminiLogFirstValue(inline.MimeType, inline.MimeTypeAlt)) {
			add(key, geminiLogImageCandidate{base64: inline.Data})
		}
		file := part.FileData
		if file == nil {
			file = part.FileDataAlt
		}
		if file != nil {
			uri := geminiLogFirstValue(file.URI, file.URIAlt)
			mimeType := geminiLogFirstValue(file.MimeType, file.MimeTypeAlt)
			if geminiLogImageMIME(mimeType) && geminiLogPublicImageURL(uri, false) ||
				mimeType == "" && geminiLogPublicImageURL(uri, true) {
				add(key, geminiLogImageCandidate{url: uri})
			}
		}
		addText(key, part.Text, fragmented)
	}
	addFields := func(key geminiLogImageTrack, data common.RawMessage, imageList, fragmented bool) {
		if len(data) == 0 {
			return
		}
		var parts []common.RawMessage
		if data[0] == '[' && common.UnmarshalNoCopy(data, &parts) == nil {
			for _, part := range parts {
				addPart(key, part, imageList, fragmented)
			}
			return
		}
		addPart(key, data, imageList, fragmented)
	}
	accept := func(payload []byte) bool {
		var envelope geminiLogImageEnvelope
		if len(payload) == 0 || payload[0] != '{' || common.UnmarshalNoCopy(payload, &envelope) != nil {
			return false
		}
		if geminiLogHasJSON(envelope.Error) || geminiLogFailedEvent(envelope.Type) ||
			(envelope.PromptFeedback.BlockReason != "" && envelope.PromptFeedback.BlockReason != "BLOCK_REASON_UNSPECIFIED") {
			return false
		}
		for position, choice := range envelope.Choices {
			index := position
			if choice.Index != nil {
				index = *choice.Index
			}
			if index < 0 || index >= maxGeminiLogImages {
				continue
			}
			key := geminiLogImageTrack{index: index}
			switch strings.ToLower(choice.FinishReason) {
			case "content_filter", "safety", "blocked", "error":
				reject(key)
			}
			if rejected[key] {
				continue
			}
			for _, message := range []*geminiLogImageMessage{choice.Message, choice.Delta} {
				if message == nil || message.Thought {
					continue
				}
				if message.Role != "" {
					roleExcluded[key] = !geminiLogAssistantRole(message.Role)
					if roleExcluded[key] {
						delete(pending, key)
					}
				}
				if !roleExcluded[key] {
					addFields(key, message.Images, true, false)
					addFields(key, message.Content, false, stream && message == choice.Delta)
				}
			}
		}
		for position, candidate := range envelope.Candidates {
			index := position
			if candidate.Index != nil {
				index = *candidate.Index
			}
			if index < 0 || index >= maxGeminiLogImages {
				continue
			}
			key := geminiLogImageTrack{native: true, index: index}
			switch candidate.FinishReason {
			case "", "STOP", "MAX_TOKENS", "FINISH_REASON_UNSPECIFIED":
			default:
				reject(key)
			}
			if rejected[key] {
				continue
			}
			if candidate.Content.Role != "" {
				roleExcluded[key] = !geminiLogAssistantRole(candidate.Content.Role)
				if roleExcluded[key] {
					delete(pending, key)
				}
			}
			for _, part := range candidate.Content.Parts {
				addPart(key, part, false, stream)
			}
		}
		return true
	}
	if !stream || raw[0] == '{' {
		if !accept(raw) {
			return
		}
	} else if !scanGeminiLogEvents(raw, accept) {
		return
	}

	seen := make(map[string]struct{})
	for _, candidate := range candidates {
		if len(seen) >= maxGeminiLogImages {
			return
		}
		if rejected[candidate.track] {
			continue
		}
		if candidate.fragments != nil {
			candidate.text = candidate.fragments.String()
		}
		if candidate.text != "" {
			text := strings.TrimSpace(candidate.text)
			if geminiLogDataImage(text) != "" || geminiLogPublicImageURL(text, true) {
				emitGeminiLogImage(text, "", true, seen, emit)
				continue
			}
			for count := 0; count < maxGeminiLogImageParts && len(seen) < maxGeminiLogImages; count++ {
				start := strings.Index(text, "![")
				if start < 0 {
					break
				}
				text = text[start:]
				match := geminiLogMarkdownImage.FindStringSubmatchIndex(text)
				if match == nil {
					break
				}
				first, last := match[2], match[3]
				if first < 0 {
					first, last = match[4], match[5]
				}
				emitGeminiLogImage(text[first:last], "", false, seen, emit)
				text = text[match[1]:]
			}
			continue
		}
		emitGeminiLogImage(candidate.url, candidate.base64, false, seen, emit)
	}
}

// Track completion without trying to decode each growing, possibly malformed,
// multiline frame. The JSON decoder still checks the full syntax at the boundary.
type geminiLogJSONBoundary struct {
	depth            int
	inString, escape bool
}

func (b *geminiLogJSONBoundary) add(line []byte) {
	for _, char := range line {
		if b.inString {
			switch {
			case b.escape:
				b.escape = false
			case char == '\\':
				b.escape = true
			case char == '"':
				b.inString = false
			}
			continue
		}
		switch char {
		case '{', '[':
			b.depth++
		case '}', ']':
			b.depth--
		case '"':
			b.inString = true
		}
	}
}

func scanGeminiLogEvents(raw []byte, accept func([]byte) bool) bool {
	var data []byte
	var boundary geminiLogJSONBoundary
	flush := func() bool {
		if len(data) != 0 && !accept(data) {
			return false
		}
		data = nil
		boundary = geminiLogJSONBoundary{}
		return true
	}
	for line := range bytes.Lines(raw) {
		line = bytes.TrimSpace(line)
		switch {
		case len(line) == 0:
			if !flush() {
				return false
			}
		case bytes.Equal(line, []byte("[DONE]")):
			return flush()
		case bytes.HasPrefix(line, []byte("event:")):
			name := string(bytes.TrimSpace(line[len("event:"):]))
			if geminiLogFailedEvent(name) {
				return false
			}
			if name == "done" || name == "eof" {
				return flush()
			}
		case bytes.HasPrefix(line, []byte("data:")):
			payload := bytes.TrimSpace(line[len("data:"):])
			if bytes.Equal(payload, []byte("[DONE]")) {
				return flush()
			}
			if len(payload) == 0 {
				continue
			}
			// Some compatible gateways omit the blank line after a complete JSON frame.
			if payload[0] == '{' && len(data) > 0 && !boundary.inString && boundary.depth <= 0 && !flush() {
				return false
			}
			if len(data) == 0 {
				if payload[0] != '{' {
					continue
				}
				data = payload[:len(payload):len(payload)]
			} else {
				data = append(data, '\n')
				data = append(data, payload...)
			}
			boundary.add(payload)
		}
	}
	return flush()
}

func geminiLogFailedEvent(event string) bool {
	name := event
	if index := strings.LastIndexByte(event, '.'); index >= 0 {
		name = event[index+1:]
	}
	switch strings.ToLower(name) {
	case "error", "failed", "failure", "canceled", "cancelled", "incomplete", "blocked", "safety", "content_filter":
		return true
	}
	return false
}

func geminiLogHasJSON(raw common.RawMessage) bool {
	return len(raw) > 0 && !bytes.Equal(raw, []byte("null"))
}

func geminiLogJSONString(raw common.RawMessage) (string, bool) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var value string
	err := common.UnmarshalNoCopy(raw, &value)
	return value, err == nil
}

func geminiLogAssistantRole(role string) bool {
	return role == "" || role == "assistant" || role == "model"
}

func geminiLogFirstValue(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func geminiLogImageMIME(mimeType string) bool {
	switch strings.ToLower(mimeType) {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/avif",
		"image/bmp", "image/tiff", "image/x-icon", "image/vnd.microsoft.icon":
		return true
	}
	return false
}

func geminiLogDataImage(value string) string {
	if len(value) < len("data:") || !strings.EqualFold(value[:len("data:")], "data:") {
		return ""
	}
	header, data, ok := strings.Cut(value, ",")
	if !ok || len(header) > 64 {
		return ""
	}
	mimeType, ok := strings.CutSuffix(strings.ToLower(header), ";base64")
	mimeType, hasScheme := strings.CutPrefix(mimeType, "data:")
	if !ok || !hasScheme || !geminiLogImageMIME(mimeType) {
		return ""
	}
	return data
}

func emitGeminiLogImage(target, base64 string, extensionRequired bool, seen map[string]struct{}, emit func(string, string)) {
	if len(seen) >= maxGeminiLogImages {
		return
	}
	target = strings.TrimSpace(target)
	if base64 == "" {
		base64 = geminiLogDataImage(target)
	} else if image := geminiLogDataImage(base64); image != "" {
		base64 = image
	}
	if base64 != "" {
		base64 = strings.TrimSpace(base64)
		if len(base64) == 0 || len(base64) > maxGeminiLogImageBase64 || strings.ContainsFunc(base64, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
				strings.ContainsRune("+/=\r\n", r))
		}) {
			return
		}
		target = ""
	} else if !geminiLogPublicImageURL(target, extensionRequired) {
		return
	}
	key := geminiLogFirstValue(target, base64)
	if _, exists := seen[key]; exists {
		return
	}
	seen[key] = struct{}{}
	// The callback may retain the result. Do not let borrowed strings keep
	// the response buffer or stream fragments alive past extraction.
	emit(strings.Clone(target), strings.Clone(base64))
}

func geminiLogPublicImageURL(value string, extensionRequired bool) bool {
	if len(value) == 0 || len(value) > maxGeminiLogImageURL || strings.ContainsAny(value, "\\#?") ||
		strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.Opaque != "" || parsed.Host == "" {
		return false
	}
	if port := parsed.Port(); port != "" && !(parsed.Scheme == "https" && port == "443" || parsed.Scheme == "http" && port == "80") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || geminiLogSharedIP.Contains(ip) {
			return false
		}
	} else if !geminiLogPublicHost.MatchString(host) || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".lan") ||
		strings.HasSuffix(host, ".home.arpa") {
		return false
	}
	if parsed.Path == "" || parsed.Path == "/" ||
		strings.ContainsAny(parsed.Path, "\\#?@%") || strings.ContainsFunc(parsed.Path, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}) {
		return false
	}
	cleanPath := strings.ToLower(path.Clean(parsed.Path))
	if cleanPath == "/" || cleanPath == "." {
		return false
	}
	for _, proxySegment := range []string{"/proxy/", "/v1/files/", "/v1/videos/", "/v1/tasks/", "/api/log/", "/api/file/"} {
		if strings.Contains(cleanPath, proxySegment) {
			return false
		}
	}
	switch path.Ext(cleanPath) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".bmp", ".tif", ".tiff", ".ico":
		return true
	case ".svg", ".svgz", ".html", ".htm", ".js", ".xml", ".json", ".pdf", ".mp4", ".webm", ".mp3", ".exe", ".zip":
		return false
	}
	return !extensionRequired
}
