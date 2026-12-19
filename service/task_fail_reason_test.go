package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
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
		body := []byte(`{"error":"upstream quota exhausted"}`)
		assert.Equal(t, "upstream quota exhausted", ResolveTaskFailReason("Upstream video generation failed", body))
	})

	t.Run("falls back to sanitized generic reason when body empty", func(t *testing.T) {
		assert.Equal(t, "Upstream video generation failed", ResolveTaskFailReason("Upstream video generation failed", nil))
	})
}
