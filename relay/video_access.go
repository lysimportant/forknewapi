package relay

import (
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

type videoAccess struct {
	Mode      string `json:"mode"`
	URL       string `json:"url,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

// renderCompletedVideoAccess derives a download hint from the existing public
// response. Private result URLs and content request descriptors stay behind
// /content, which can authenticate to the provider and refresh expired links.
func renderCompletedVideoAccess(body []byte, now time.Time) []byte {
	var rendered map[string]common.RawMessage
	if err := common.Unmarshal(body, &rendered); err != nil || rendered == nil {
		return body
	}

	var videoURL string
	for _, field := range []string{"url", "video_url"} {
		var candidate string
		if common.Unmarshal(rendered[field], &candidate) != nil || candidate == "" {
			continue
		}
		if videoURL != "" && candidate != videoURL {
			videoURL = ""
			break
		}
		videoURL = candidate
	}

	access := videoAccess{Mode: "proxy"}
	if expiry, ok := publicVideoURLExpiry(videoURL); ok {
		var renderedExpiry string
		rawExpiry := rendered["expires_at"]
		if err := common.Unmarshal(rawExpiry, &renderedExpiry); err != nil {
			renderedExpiry = string(rawExpiry)
		}
		if explicit := parseVideoExpiry(renderedExpiry); !explicit.IsZero() && (expiry.IsZero() || explicit.Before(expiry)) {
			expiry = explicit
		}
		if expiry.IsZero() || expiry.After(now) {
			access = videoAccess{Mode: "direct", URL: videoURL}
			if !expiry.IsZero() {
				access.ExpiresAt = expiry.UTC().Format(time.RFC3339)
			}
		}
	}

	encodedAccess, err := common.Marshal(access)
	if err != nil {
		return body
	}
	rendered["video_access"] = encodedAccess
	response, err := common.Marshal(rendered)
	if err != nil {
		return body
	}
	return response
}

// publicVideoURLExpiry admits HTTPS file URLs on public DNS domains. Query
// parameters are limited to explicit expiry hints because the gateway cannot
// infer what credentials or proxy behavior other parameters represent.
func publicVideoURLExpiry(raw string) (time.Time, bool) {
	if raw == "" || len(raw) > 8192 || strings.ContainsAny(raw, " \\\r\n\t#") {
		return time.Time{}, false
	}
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "https" || target.Host == "" || target.User != nil ||
		target.ForceQuery || (target.Port() != "" && target.Port() != "443") {
		return time.Time{}, false
	}
	host, err := idna.Lookup.ToASCII(target.Hostname())
	if err != nil {
		return time.Time{}, false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	suffix, icann := publicsuffix.PublicSuffix(host)
	if host == suffix || (!icann && !strings.Contains(suffix, ".")) {
		return time.Time{}, false
	}
	mediaPath := strings.ToLower(path.Clean(target.Path))
	if strings.Contains(mediaPath, "/v1/videos/") || strings.Contains(mediaPath, "/v1/tasks/") ||
		strings.ContainsAny(mediaPath, "\\\x00\r\n") {
		return time.Time{}, false
	}
	switch path.Ext(mediaPath) {
	case ".mp4", ".webm", ".mov", ".m4v":
	default:
		return time.Time{}, false
	}
	if target.RawQuery == "" {
		return time.Time{}, true
	}
	query, err := url.ParseQuery(target.RawQuery)
	if err != nil || len(query) != 1 {
		return time.Time{}, false
	}
	for key, values := range query {
		if (key != "exp" && key != "Expires" && key != "expires_at") || len(values) != 1 {
			return time.Time{}, false
		}
		expiry := parseVideoExpiry(values[0])
		return expiry, !expiry.IsZero()
	}
	return time.Time{}, false
}

func parseVideoExpiry(value string) time.Time {
	if expiry, err := time.Parse(time.RFC3339, value); err == nil {
		return expiry
	}
	if len(value) == 10 {
		if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
			return time.Unix(int64(seconds), 0)
		}
	}
	return time.Time{}
}
