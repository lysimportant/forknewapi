package service

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/types"
)

const (
	maxPublicErrorTextRunes          = 500
	UpstreamUnavailablePublicMessage = "Upstream service temporarily unavailable"
)

var (
	publicErrorURLPattern            = regexp.MustCompile(`(?i)https?://[^\s"'<>)\]}，。；！？、]+`)
	publicErrorBearerPattern         = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)
	publicErrorKeyPattern            = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{4,}`)
	publicErrorSpacePattern          = regexp.MustCompile(`\s{2,}`)
	publicErrorSpacePunct            = regexp.MustCompile(`\s+([,.;:!?，。；！？、])`)
	publicErrorEmptyParens           = regexp.MustCompile(`\(\s*\)|\[\s*\]|（\s*）`)
	publicErrorLeadSep               = regexp.MustCompile(`^[\s:：,;；，、\-—]+`)
	publicErrorTrailSep              = regexp.MustCompile(`[\s:：,;；，、\-—]+$`)
	publicErrorDupSep                = regexp.MustCompile(`([:：;；,，])\s*([:：;；,，])`)
	publicErrorUpstreamQuotaPattern  = regexp.MustCompile(`(?i)(?:用户余额不足|余额不足|请充值后重试|充值后重试|请充值|用户额度不足|账户余额不足|账号余额不足|可用余额不足|当前余额不足|余额不够|余额为\s*0|余额已用完|余额耗尽|额度不足|配额不足|积分不足|点数不足|算力不足|额度已用完|配额已用完|额度耗尽|欠费|insufficient_user_quota|insufficient_quota|quota_not_enough|insufficient[\s_-]+(?:user[\s_-]+)?(?:quota|balance|credit|credits|funds)|credit\s+balance\s+is\s+too\s+low|exceeded\s+your\s+current\s+quota|not\s+enough\s+(?:balance|credit|credits|quota|funds)|balance\s+is\s+(?:insufficient|too\s+low|zero)|out\s+of\s+(?:credit|credits|quota|balance)|upstream\s+quota\s+exhausted|please\s+recharge|top\s*up\s+your\s+(?:balance|account|credit))`)
	publicErrorForbiddenTermsPattern = regexp.MustCompile(`(?i)(?:用户余额不足|请充值后重试|充值后重试|余额不足|请充值|账户余额|账号余额|用户余额|用户额度|剩余余额|剩余额度|可用余额|当前余额|余额|充值|用户|欠费|insufficient_user_quota|insufficient_quota|quota_not_enough)`)
)

func sanitizeErrorURLsAndCredentials(raw string) string {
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

func hasReadableContent(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// IsUpstreamQuotaErrorText reports whether an upstream error string indicates
// insufficient upstream balance, quota, credits, or recharge instructions.
func IsUpstreamQuotaErrorText(raw string) bool {
	return publicErrorUpstreamQuotaPattern.MatchString(raw)
}

// SanitizePublicErrorText removes all http(s) URLs, common credential tokens,
// upstream quota/balance/recharge errors, and forbidden user/balance/recharge
// terms from an error string before storing or presenting it to users.
func SanitizePublicErrorText(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	if publicErrorUpstreamQuotaPattern.MatchString(text) {
		return UpstreamUnavailablePublicMessage
	}
	hadForbidden := publicErrorForbiddenTermsPattern.MatchString(text)
	if hadForbidden {
		text = publicErrorForbiddenTermsPattern.ReplaceAllString(text, "")
	}
	text = sanitizeErrorURLsAndCredentials(text)
	if hadForbidden && !hasReadableContent(text) {
		return UpstreamUnavailablePublicMessage
	}
	return text
}

// SanitizePublicNewAPIError returns a sanitized copy of err for client output
// when err originates outside new-api itself. Local platform rejections are
// returned unchanged.
func SanitizePublicNewAPIError(err *types.NewAPIError, upstreamURLs ...string) *types.NewAPIError {
	if err == nil || RelayErrorSource(err) == "local" {
		return err
	}
	isQuota := IsUpstreamQuotaErrorText(err.Error()) || IsUpstreamQuotaErrorText(string(err.GetErrorCode()))
	rawMsg := err.Error()
	if oai, ok := err.RelayError.(types.OpenAIError); ok {
		if oai.Message != "" {
			rawMsg = oai.Message
		}
		if IsUpstreamQuotaErrorText(oai.Message) || IsUpstreamQuotaErrorText(fmt.Sprintf("%v", oai.Code)) {
			isQuota = true
		}
	} else if ce, ok := err.RelayError.(types.ClaudeError); ok {
		if ce.Message != "" {
			rawMsg = ce.Message
		}
		if IsUpstreamQuotaErrorText(ce.Message) || IsUpstreamQuotaErrorText(ce.Type) {
			isQuota = true
		}
	}
	maskedMsg := common.MaskSensitiveInfo(rawMsg, upstreamURLs...)
	sanitizedMsg := SanitizePublicErrorText(maskedMsg)
	if isQuota || sanitizedMsg == "" {
		sanitizedMsg = UpstreamUnavailablePublicMessage
	}

	switch err.GetErrorType() {
	case types.ErrorTypeOpenAIError:
		if oai, ok := err.RelayError.(types.OpenAIError); ok {
			oaiCopy := oai
			oaiCopy.Message = sanitizedMsg
			if isQuota || publicErrorForbiddenTermsPattern.MatchString(fmt.Sprintf("%v", oaiCopy.Code)) {
				oaiCopy.Code = "upstream_error"
			}
			if oaiCopy.Type == string(types.ErrorTypeNewAPIError) || publicErrorForbiddenTermsPattern.MatchString(oaiCopy.Type) {
				oaiCopy.Type = string(types.ErrorTypeUpstreamError)
			}
			return types.WithOpenAIError(oaiCopy, err.StatusCode)
		}
	case types.ErrorTypeClaudeError:
		if ce, ok := err.RelayError.(types.ClaudeError); ok {
			ceCopy := ce
			ceCopy.Message = sanitizedMsg
			if isQuota || ceCopy.Type == string(types.ErrorTypeNewAPIError) || publicErrorForbiddenTermsPattern.MatchString(ceCopy.Type) {
				ceCopy.Type = string(types.ErrorTypeUpstreamError)
			}
			return types.WithClaudeError(ceCopy, err.StatusCode)
		}
	}
	code := err.GetErrorCode()
	if isQuota || publicErrorForbiddenTermsPattern.MatchString(string(code)) {
		code = types.ErrorCodeBadResponseStatusCode
	}
	return types.NewErrorWithStatusCode(errors.New(sanitizedMsg), code, err.StatusCode)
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
