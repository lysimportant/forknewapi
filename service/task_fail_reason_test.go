package service

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSanitizePublicErrorText(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "strips https url and preserves chinese message",
			raw:  "生成失败，请检查 https://api.example.com/v1/jobs/123?token=abc 后重试",
			want: "生成失败，请检查 后重试",
		},
		{
			name: "strips http url adjacent to chinese punctuation",
			raw:  "参考图下载失败：http://internal.host:8080/a/b.png，请更换素材。",
			want: "参考图下载失败：请更换素材。",
		},
		{
			name: "strips multiple urls and empty brackets",
			raw:  "Error fetching (https://cdn.example.com/1.png) and [http://cdn.example.com/2.png]",
			want: "Error fetching and",
		},
		{
			name: "redacts bearer and sk tokens",
			raw:  "unauthorized with Bearer eyJhbGciOiJIUzI1NiJ9.abc and sk-1234567890abcdef",
			want: "unauthorized with Bearer [REDACTED] and [REDACTED]",
		},
		{
			name: "strips url before chinese comma without stray space",
			raw:  "生成结果未通过内容审核 https://internal.example.com/detail?x=1，请调整提示词后重试",
			want: "生成结果未通过内容审核，请调整提示词后重试",
		},
		{
			name: "only url becomes empty",
			raw:  "https://upstream.invalid/video.mp4?sig=1",
			want: "",
		},
		{
			name: "truncates over 500 runes",
			raw:  strings.Repeat("错", 520),
			want: strings.Repeat("错", 500) + "...",
		},
		{
			name: "replaces screenshot upstream insufficient_user_quota payload",
			raw:  `status_code=403, {"error":{"code":"insufficient_user_quota","message":"用户余额不足，请充值后重试 (request id: 202701020740027415978838268d9d64vSejiHd)","param":"","type":"new_api_error"}}`,
			want: UpstreamUnavailablePublicMessage,
		},
		{
			name: "replaces chinese balance insufficient message",
			raw:  "余额不足，请充值后重试",
			want: UpstreamUnavailablePublicMessage,
		},
		{
			name: "replaces english credit balance message",
			raw:  "Your credit balance is too low",
			want: UpstreamUnavailablePublicMessage,
		},
		{
			name: "replaces upstream quota exhausted",
			raw:  "upstream quota exhausted",
			want: UpstreamUnavailablePublicMessage,
		},
		{
			name: "scrubs forbidden user term without awkward space",
			raw:  "当前用户无权访问该模型",
			want: "当前无权访问该模型",
		},
		{
			name: "scrubs account balance combination term",
			raw:  "账户余额校验失败",
			want: "校验失败",
		},
		{
			name: "falls back to unavailable when only forbidden terms remain",
			raw:  "用户余额",
			want: UpstreamUnavailablePublicMessage,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, SanitizePublicErrorText(tc.raw))
		})
	}
}

func TestResolveTaskFailReason(t *testing.T) {
	t.Run("zhiying output_policy_rejected replaces generic reason", func(t *testing.T) {
		body := []byte(`{"status":"failed","error":{"code":"output_policy_rejected","message":"生成结果未通过内容审核，请调整提示词或素材后重试；本站原扣积分已退回"}}`)
		got := ResolveTaskFailReason("Upstream video generation failed", body)
		assert.Equal(t, "生成结果未通过内容审核，请调整提示词或素材后重试；本站原扣积分已退回", got)
	})

	t.Run("strips urls inside extracted upstream message", func(t *testing.T) {
		body := []byte(`{"status":"failed","error":{"message":"DataInspectionFailed: see https://private.example.com/jobs/1?token=secret"}}`)
		got := ResolveTaskFailReason("Video generation failed", body)
		assert.Equal(t, "DataInspectionFailed: see", got)
		assert.NotContains(t, got, "http")
		assert.NotContains(t, got, "private.example.com")
	})

	t.Run("keeps specific plugin reason while stripping urls", func(t *testing.T) {
		body := []byte(`{"error":{"message":"fallback"}}`)
		got := ResolveTaskFailReason("Prompt violated policy at https://vendor.example.com/policy", body)
		assert.Equal(t, "Prompt violated policy at", got)
	})

	t.Run("extracts from error code when message missing", func(t *testing.T) {
		body := []byte(`{"status":"failed","error":{"code":"content_filter"}}`)
		assert.Equal(t, "content_filter", ResolveTaskFailReason("task failed", body))
	})

	t.Run("extracts from data.error.message", func(t *testing.T) {
		body := []byte(`{"data":{"error":{"message":"invalid aspect ratio"}}}`)
		assert.Equal(t, "invalid aspect ratio", ResolveTaskFailReason("", body))
	})

	t.Run("extracts from data.fail_reason", func(t *testing.T) {
		body := []byte(`{"data":{"fail_reason":"音频时长超限"}}`)
		assert.Equal(t, "音频时长超限", ResolveTaskFailReason("upstream failed", body))
	})

	t.Run("extracts from base_resp.status_msg", func(t *testing.T) {
		body := []byte(`{"base_resp":{"status_msg":"sensitive content detected"}}`)
		assert.Equal(t, "sensitive content detected", ResolveTaskFailReason("failed", body))
	})

	t.Run("extracts from output.message", func(t *testing.T) {
		body := []byte(`{"output":{"code":"InvalidInput","message":"image resolution too small"}}`)
		assert.Equal(t, "image resolution too small", ResolveTaskFailReason("Upstream video generation did not complete", body))
	})

	t.Run("extracts from string error", func(t *testing.T) {
		body := []byte(`{"error":"upstream rate limit reached"}`)
		assert.Equal(t, "upstream rate limit reached", ResolveTaskFailReason("Upstream video generation failed", body))
	})

	t.Run("sanitizes upstream quota exhausted string error", func(t *testing.T) {
		body := []byte(`{"error":"upstream quota exhausted"}`)
		assert.Equal(t, UpstreamUnavailablePublicMessage, ResolveTaskFailReason("Upstream video generation failed", body))
	})

	t.Run("falls back to sanitized generic reason when body empty", func(t *testing.T) {
		assert.Equal(t, "Upstream video generation failed", ResolveTaskFailReason("Upstream video generation failed", nil))
	})
}

func TestSanitizePublicNewAPIError(t *testing.T) {
	t.Run("sanitizes upstream openai insufficient_user_quota error without mutating original", func(t *testing.T) {
		orig := types.WithOpenAIError(types.OpenAIError{
			Message: "用户余额不足，请充值后重试 (request id: 202701020740027415978838268d9d64vSejiHd)",
			Type:    "new_api_error",
			Code:    "insufficient_user_quota",
		}, http.StatusForbidden)
		got := SanitizePublicNewAPIError(orig)
		require.NotNil(t, got)
		assert.Equal(t, http.StatusForbidden, got.StatusCode)
		assert.Equal(t, UpstreamUnavailablePublicMessage, got.Error())
		oai := got.ToOpenAIError()
		assert.Equal(t, UpstreamUnavailablePublicMessage, oai.Message)
		assert.Equal(t, "upstream_error", oai.Code)
		assert.Equal(t, "upstream_error", oai.Type)
		assert.Contains(t, orig.Error(), "用户余额不足")
	})

	t.Run("sanitizes upstream claude quota error", func(t *testing.T) {
		orig := types.WithClaudeError(types.ClaudeError{
			Message: "Your credit balance is too low",
			Type:    "insufficient_quota",
		}, http.StatusForbidden)
		got := SanitizePublicNewAPIError(orig)
		require.NotNil(t, got)
		ce := got.ToClaudeError()
		assert.Equal(t, UpstreamUnavailablePublicMessage, ce.Message)
		assert.Equal(t, "upstream_error", ce.Type)
	})

	t.Run("preserves local platform insufficient quota error", func(t *testing.T) {
		orig := types.NewErrorWithStatusCode(errors.New("用户余额不足，剩余额度: ¥0.00"), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
		got := SanitizePublicNewAPIError(orig)
		assert.Same(t, orig, got)
		assert.Equal(t, "用户余额不足，剩余额度: ¥0.00", got.Error())
		assert.Equal(t, types.ErrorCodeInsufficientUserQuota, got.GetErrorCode())
	})
}

func TestTaskErrorWrapperSanitization(t *testing.T) {
	t.Run("upstream task error scrubs quota message and code", func(t *testing.T) {
		got := TaskErrorWrapper(errors.New("用户余额不足，请充值后重试"), "insufficient_user_quota", http.StatusForbidden)
		assert.Equal(t, UpstreamUnavailablePublicMessage, got.Message)
		assert.Equal(t, "fail_to_fetch_task", got.Code)
		assert.False(t, got.LocalError)
	})

	t.Run("local task error preserves local quota rejection", func(t *testing.T) {
		got := TaskErrorWrapperLocal(errors.New("insufficient quota for adjusted task cost"), string(types.ErrorCodeInsufficientUserQuota), http.StatusForbidden)
		assert.Equal(t, "insufficient quota for adjusted task cost", got.Message)
		assert.Equal(t, string(types.ErrorCodeInsufficientUserQuota), got.Code)
		assert.True(t, got.LocalError)
	})
}
