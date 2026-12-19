package billing_setting

import (
	"regexp"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/pkg/jsplugin"
)

var (
	unifiedVideoResolutions = []string{"480P", "720P", "768P", "1080P", "2K", "4K"}
	unifiedVideoNumFields   = []string{"count", "seconds", "input_images", "input_videos", "input_video_seconds", "input_audios"}

	legacyUsageCallRE  = regexp.MustCompile(`u\(\s*(['"])(video_resolution|size|video_count|requests|image_input_count|video_input_count|video_ref_seconds)(['"])\s*\)`)
	legacyVideoInputRE = regexp.MustCompile(
		`u\(\s*(['"])video_input(['"])\s*\)\s*(==|!=)\s*(['"])(video|none)(['"])|` +
			`(['"])(video|none)(['"])\s*(==|!=)\s*u\(\s*(['"])video_input(['"])\s*\)`,
	)
	legacyResCmpRightRE = regexp.MustCompile(`(u\(\s*(['"])resolution(['"])\s*\)\s*(?:==|!=)\s*)(['"])(360p|480p|720p|768p|1080p|1088p|1440p|2k|4k|unspecified)(['"])`)
	legacyResCmpLeftRE  = regexp.MustCompile(`(['"])(360p|480p|720p|768p|1080p|1088p|1440p|2k|4k|unspecified)(['"])(\s*(?:==|!=)\s*u\(\s*(['"])resolution(['"])\s*\))`)
)

// IsUnifiedVideoUsageSchema reports whether schema matches the 7-field unified video usage contract.
func IsUnifiedVideoUsageSchema(schema map[string]jsplugin.UsageFieldSchema) bool {
	if len(schema) == 0 {
		return false
	}
	resField, ok := schema["resolution"]
	if !ok {
		return false
	}
	for _, tier := range unifiedVideoResolutions {
		if !slices.Contains(resField.Enum, tier) {
			return false
		}
	}
	for _, field := range unifiedVideoNumFields {
		if _, exists := schema[field]; !exists {
			return false
		}
	}
	return true
}

func normalizeLegacyResolutionLiteral(raw string) string {
	switch strings.ToLower(raw) {
	case "360p":
		return "360P"
	case "480p":
		return "480P"
	case "720p", "unspecified":
		return "720P"
	case "768p":
		return "768P"
	case "1080p", "1088p":
		return "1080P"
	case "2k", "1440p":
		return "2K"
	case "4k":
		return "4K"
	default:
		return raw
	}
}

// NormalizeLegacyVideoTaskExpr transparently upgrades legacy video usage keys and
// lowercase resolution comparisons when the plugin schema uses the unified 7-field model.
// Unconvertible removed keys (such as u("tokens") or u("mode")) are left untouched.
func NormalizeLegacyVideoTaskExpr(exprStr string, schema map[string]jsplugin.UsageFieldSchema) string {
	if strings.TrimSpace(exprStr) == "" || !IsUnifiedVideoUsageSchema(schema) {
		return exprStr
	}

	out := legacyVideoInputRE.ReplaceAllStringFunc(exprStr, func(match string) string {
		parts := legacyVideoInputRE.FindStringSubmatch(match)
		if len(parts) == 0 {
			return match
		}
		var op, val string
		if parts[1] != "" {
			if parts[1] != parts[2] || parts[4] != parts[6] {
				return match
			}
			op, val = parts[3], parts[5]
		} else {
			if parts[7] != parts[9] || parts[11] != parts[12] {
				return match
			}
			val, op = parts[8], parts[10]
		}
		hasVideo := (val == "video" && op == "==") || (val == "none" && op == "!=")
		if hasVideo {
			return `u("input_videos") > 0`
		}
		return `u("input_videos") == 0`
	})

	out = legacyUsageCallRE.ReplaceAllStringFunc(out, func(match string) string {
		parts := legacyUsageCallRE.FindStringSubmatch(match)
		if len(parts) != 4 || parts[1] != parts[3] {
			return match
		}
		var mapped string
		switch parts[2] {
		case "video_resolution", "size":
			mapped = "resolution"
		case "video_count", "requests":
			mapped = "count"
		case "image_input_count":
			mapped = "input_images"
		case "video_input_count":
			mapped = "input_videos"
		case "video_ref_seconds":
			mapped = "input_video_seconds"
		default:
			return match
		}
		return "u(" + parts[1] + mapped + parts[3] + ")"
	})

	out = legacyResCmpRightRE.ReplaceAllStringFunc(out, func(match string) string {
		parts := legacyResCmpRightRE.FindStringSubmatch(match)
		if len(parts) != 7 || parts[2] != parts[3] || parts[4] != parts[6] {
			return match
		}
		return parts[1] + parts[4] + normalizeLegacyResolutionLiteral(parts[5]) + parts[6]
	})

	out = legacyResCmpLeftRE.ReplaceAllStringFunc(out, func(match string) string {
		parts := legacyResCmpLeftRE.FindStringSubmatch(match)
		if len(parts) != 7 || parts[1] != parts[3] || parts[5] != parts[6] {
			return match
		}
		return parts[1] + normalizeLegacyResolutionLiteral(parts[2]) + parts[3] + parts[4]
	})

	return out
}
