package service

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
)

const maxPublicErrorTextRunes = 500

var (
	publicErrorURLPattern    = regexp.MustCompile(`(?i)https?://[^\s"'<>)\]}，。；！？、]+`)
	publicErrorBearerPattern = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)
	publicErrorKeyPattern    = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{4,}`)
	publicErrorSpacePattern  = regexp.MustCompile(`\s{2,}`)
	publicErrorSpacePunct    = regexp.MustCompile(`\s+([,.;:!?，。；！？、])`)
	publicErrorEmptyParens   = regexp.MustCompile(`\(\s*\)|\[\s*\]|（\s*）`)
	publicErrorLeadSep       = regexp.MustCompile(`^[\s:：,;；，、\-—]+`)
	publicErrorTrailSep      = regexp.MustCompile(`[\s:：,;；，、\-—]+$`)
	publicErrorDupSep        = regexp.MustCompile(`([:：;；,，])\s*([:：;；,，])`)
)

// SanitizePublicErrorText removes all http(s) URLs and common credential tokens
// from an error string before storing or presenting it to users.
func SanitizePublicErrorText(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	text = publicErrorURLPattern.ReplaceAllString(text, " ")
	text = publicErrorBearerPattern.ReplaceAllString(text, "Bearer [REDACTED]")
	text = publicErrorKeyPattern.ReplaceAllString(text, "[REDACTED]")
	text = publicErrorEmptyParens.ReplaceAllString(text, "")
	text = publicErrorSpacePattern.ReplaceAllString(text, " ")
	text = publicErrorSpacePunct.ReplaceAllString(text, "$1")
	text = publicErrorDupSep.ReplaceAllString(text, "$1")
	text = publicErrorLeadSep.ReplaceAllString(text, "")
	text = publicErrorTrailSep.ReplaceAllString(text, "")
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if utf8.RuneCountInString(text) > maxPublicErrorTextRunes {
		runes := []rune(text)
		return strings.TrimSpace(string(runes[:maxPublicErrorTextRunes])) + "..."
	}
	return text
}

// IsGenericTaskFailReason reports whether a plugin-supplied failure reason is
// empty or a generic placeholder that should be enriched from the upstream body.
func IsGenericTaskFailReason(reason string) bool {
	normalized := strings.ToLower(strings.TrimSpace(reason))
	normalized = strings.TrimRight(normalized, ".!。！")
	switch normalized {
	case "",
		"upstream video generation failed",
		"video generation failed",
		"upstream video generation did not complete",
		"upstream video generation was canceled",
		"upstream video generation was cancelled",
		"task failed",
		"upstream task failed",
		"image generation failed",
		"generation failed",
		"upstream failed",
		"failed",
		"error",
		"unknown",
		"unknown error",
		"upstream rejected video creation",
		"upstream error":
		return true
	default:
		return false
	}
}

func nonGenericReason(candidate string) string {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" || IsGenericTaskFailReason(trimmed) {
		return ""
	}
	return trimmed
}

func stringField(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if val, ok := obj[key].(string); ok {
			if trimmed := strings.TrimSpace(val); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func extractErrorFromObject(obj map[string]any) string {
	if obj == nil {
		return ""
	}
	if msg := stringField(obj, "message", "msg", "detail", "reason", "fail_reason", "failReason", "error_message", "errorMessage"); msg != "" {
		return msg
	}
	if code := stringField(obj, "code", "error_code", "errorCode"); code != "" {
		return code
	}
	return ""
}

func extractFromErrorContainer(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	rawErr, exists := payload["error"]
	if !exists || rawErr == nil {
		return ""
	}
	switch typed := rawErr.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		return extractErrorFromObject(typed)
	default:
		return ""
	}
}

// ExtractUpstreamErrorReason inspects a JSON upstream response body and returns
// the most specific human-readable error message across common provider shapes.
func ExtractUpstreamErrorReason(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	var payload map[string]any
	if err := common.Unmarshal(body, &payload); err != nil || payload == nil {
		return ""
	}

	var fallback string
	record := func(candidate string) string {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			return ""
		}
		if !IsGenericTaskFailReason(trimmed) {
			return trimmed
		}
		if fallback == "" {
			fallback = trimmed
		}
		return ""
	}

	// 1. Top-level error object or string
	if msg := record(extractFromErrorContainer(payload)); msg != "" {
		return msg
	}

	// 2. Nested data object
	if dataObj, ok := payload["data"].(map[string]any); ok {
		if msg := record(extractFromErrorContainer(dataObj)); msg != "" {
			return msg
		}
		if msg := record(stringField(dataObj, "fail_reason", "failReason", "error_message", "errorMessage", "reason", "detail", "message", "msg")); msg != "" {
			return msg
		}
	}

	// 3. Nested output / base_resp objects
	if outputObj, ok := payload["output"].(map[string]any); ok {
		if msg := record(extractErrorFromObject(outputObj)); msg != "" {
			return msg
		}
	}
	if baseResp, ok := payload["base_resp"].(map[string]any); ok {
		if msg := record(stringField(baseResp, "status_msg", "message", "msg")); msg != "" {
			return msg
		}
	}

	// 4. Top-level failure/message fields
	if msg := record(stringField(payload, "fail_reason", "failReason", "error_message", "errorMessage", "reason", "detail", "message", "msg")); msg != "" {
		return msg
	}

	return fallback
}

// ResolveTaskFailReason keeps a specific plugin reason when present, enriches
// empty or generic placeholders from the upstream JSON response body, and always
// strips http(s) URLs and common credential tokens.
func ResolveTaskFailReason(pluginReason string, responseBody []byte) string {
	chosen := strings.TrimSpace(pluginReason)
	if IsGenericTaskFailReason(chosen) && len(responseBody) > 0 {
		if extracted := ExtractUpstreamErrorReason(responseBody); extracted != "" {
			if nonGenericReason(extracted) != "" || chosen == "" {
				chosen = extracted
			}
		}
	}
	if sanitized := SanitizePublicErrorText(chosen); sanitized != "" {
		return sanitized
	}
	return SanitizePublicErrorText(pluginReason)
}
