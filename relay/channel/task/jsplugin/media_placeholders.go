package jsplugin

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/QuantumNous/new-api/common"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/pluginkit"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const (
	maxMediaUploadsPerRequest  = 30
	maxMediaUploadResponseSize = 1 << 20
)

// downloadSourceMedia downloads public source URLs referenced by __urlRef and
// __mediaUpload placeholders. Tests may override it to serve local fixtures
// without weakening production SSRF checks.
var downloadSourceMedia = func(sourceURL string) (*http.Response, error) {
	return service.DoDownloadRequest(sourceURL)
}

type mediaUploadResult struct {
	id        string
	mediaType string
}

type mediaPlaceholderResolver struct {
	adaptor *TaskAdaptor
	ctx     context.Context
	c       *gin.Context
	info    *relaycommon.RelayInfo
	form    *multipart.Form
	uploads int
	cache   map[string]mediaUploadResult
	total   int64
}

func (a *TaskAdaptor) resolveJSONBodyPlaceholders(c *gin.Context, info *relaycommon.RelayInfo, body any) (any, error) {
	cloned := jsonValue(body)
	ctx := context.Background()
	var form *multipart.Form
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
		if strings.Contains(c.GetHeader("Content-Type"), "multipart/form-data") {
			parsed, parseErr := common.ParseMultipartFormReusable(c)
			if parseErr != nil {
				return nil, parseErr
			}
			form = parsed
			defer form.RemoveAll()
		}
	}
	inlined, err := pluginkit.EncodeFilePlaceholders(cloned, form, maxInlineFileBytes())
	if err != nil {
		return nil, err
	}
	resolver := &mediaPlaceholderResolver{
		adaptor: a,
		ctx:     ctx,
		c:       c,
		info:    info,
		form:    form,
		cache:   make(map[string]mediaUploadResult),
	}
	return resolver.walk(inlined)
}

func (r *mediaPlaceholderResolver) walk(value any) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		if _, isURLRef := typed["__urlRef"]; isURLRef {
			return r.resolveURLRef(typed)
		}
		if rawUpload, isUpload := typed["__mediaUpload"]; isUpload {
			return r.resolveMediaUpload(rawUpload)
		}
		for key, item := range typed {
			replaced, err := r.walk(item)
			if err != nil {
				return nil, err
			}
			typed[key] = replaced
		}
		return typed, nil
	case []any:
		for index, item := range typed {
			replaced, err := r.walk(item)
			if err != nil {
				return nil, err
			}
			typed[index] = replaced
		}
		return typed, nil
	default:
		return value, nil
	}
}

func (r *mediaPlaceholderResolver) resolveURLRef(placeholder map[string]any) (string, error) {
	sourceURL, ok := placeholder["__urlRef"].(string)
	sourceURL = strings.TrimSpace(sourceURL)
	if !ok || !isHTTPMediaURL(sourceURL) {
		return "", errors.New("invalid __urlRef URL")
	}
	encoding := "dataUrl"
	if raw, exists := placeholder["encoding"]; exists {
		text, isStr := raw.(string)
		if !isStr || (text != "dataUrl" && text != "base64") {
			return "", errors.New("invalid __urlRef encoding")
		}
		encoding = text
	}
	limit := resolvePlaceholderByteLimit(placeholder["maxBytes"])
	data, mimeType, _, err := fetchSourceMediaBytes(sourceURL, limit, "")
	if err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	if encoding == "base64" {
		return encoded, nil
	}
	return "data:" + mimeType + ";base64," + encoded, nil
}

func (r *mediaPlaceholderResolver) resolveMediaUpload(raw any) (map[string]any, error) {
	spec, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("__mediaUpload must be an object")
	}
	if r.info == nil || r.adaptor == nil || r.adaptor.plugin == nil {
		return nil, errors.New("plugin adaptor is not initialized for media upload")
	}
	uploadURL, _ := spec["uploadUrl"].(string)
	uploadURL = strings.TrimSpace(uploadURL)
	if err := pluginruntime.ValidateRequestURL(uploadURL, r.info.ChannelBaseUrl, r.adaptor.plugin.Meta.AllowedHosts); err != nil {
		return nil, err
	}
	mediaType, _ := spec["mediaType"].(string)
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	switch mediaType {
	case "image", "audio", "video":
	default:
		return nil, errors.New("__mediaUpload mediaType must be image, audio, or video")
	}
	headers := make(map[string]string)
	if rawHeaders, exists := spec["headers"]; exists && rawHeaders != nil {
		headerMap, isMap := rawHeaders.(map[string]any)
		if !isMap {
			return nil, errors.New("__mediaUpload headers must be an object")
		}
		for name, val := range headerMap {
			text, isStr := val.(string)
			if !isStr {
				return nil, fmt.Errorf("__mediaUpload header %q must be a string", name)
			}
			headers[strings.TrimSpace(name)] = text
		}
	}
	if err := pluginruntime.ValidateRequestHeaders(headers); err != nil {
		return nil, err
	}

	sourceURL, _ := spec["sourceUrl"].(string)
	sourceURL = strings.TrimSpace(sourceURL)
	fileRef, _ := spec["fileRef"].(string)
	fileRef = strings.TrimSpace(fileRef)
	dataURL, _ := spec["dataUrl"].(string)
	dataURL = strings.TrimSpace(dataURL)
	sources := 0
	if sourceURL != "" {
		sources++
	}
	if fileRef != "" {
		sources++
	}
	if dataURL != "" {
		sources++
	}
	if sources != 1 {
		return nil, errors.New("__mediaUpload requires exactly one of sourceUrl, fileRef, or dataUrl")
	}

	filename, _ := spec["filename"].(string)
	filename = strings.TrimSpace(filename)
	responseIDField := "id"
	if rawField, exists := spec["responseIdField"]; exists && rawField != nil {
		text, isStr := rawField.(string)
		if !isStr || strings.TrimSpace(text) == "" {
			return nil, errors.New("__mediaUpload responseIdField must be a non-empty string")
		}
		responseIDField = strings.TrimSpace(text)
	}

	sourceKey := ""
	switch {
	case sourceURL != "":
		sourceKey = "url:" + sourceURL
	case fileRef != "":
		sourceKey = "file:" + fileRef
	default:
		sourceKey = "data:" + bodySHA256([]byte(dataURL))
	}
	cacheKey := mediaType + "\x00" + uploadURL + "\x00" + sourceKey
	result, cached := r.cache[cacheKey]
	if !cached {
		if r.uploads >= maxMediaUploadsPerRequest {
			return nil, fmt.Errorf("at most %d media uploads are allowed per request", maxMediaUploadsPerRequest)
		}
		limit := resolvePlaceholderByteLimit(spec["maxBytes"])
		var (
			data         []byte
			mimeType     string
			detectedName string
			err          error
		)
		switch {
		case sourceURL != "":
			if !isHTTPMediaURL(sourceURL) {
				return nil, errors.New("invalid __mediaUpload sourceUrl")
			}
			data, mimeType, detectedName, err = fetchSourceMediaBytes(sourceURL, limit, mediaType)
		case fileRef != "":
			data, mimeType, detectedName, err = readMultipartMediaBytes(r.form, fileRef, limit, mediaType)
		default:
			data, mimeType, err = decodeDataURLMediaBytes(dataURL, limit, mediaType)
		}
		if err != nil {
			return nil, err
		}
		if r.total+int64(len(data)) > maxInlineFileBytes()*maxMediaUploadsPerRequest {
			return nil, errors.New("media uploads exceed total size limit")
		}
		r.total += int64(len(data))
		r.uploads++

		resolvedName := ensureFilenameExtension(cmp.Or(filename, detectedName), mediaType, mimeType)
		finalUploadURL, err := ensureUploadFilenameQuery(uploadURL, resolvedName)
		if err != nil {
			return nil, err
		}
		uploaded, err := r.postMediaUpload(finalUploadURL, mediaType, mimeType, headers, data, responseIDField)
		if err != nil {
			return nil, err
		}
		result = uploaded
		r.cache[cacheKey] = result
	}

	output := make(map[string]any)
	if rawTemplate, exists := spec["resultTemplate"]; exists && rawTemplate != nil {
		templateMap, isMap := rawTemplate.(map[string]any)
		if !isMap {
			return nil, errors.New("__mediaUpload resultTemplate must be an object")
		}
		maps.Copy(output, templateMap)
	}
	output["id"] = result.id
	if existingType, _ := output["type"].(string); strings.TrimSpace(existingType) == "" {
		output["type"] = cmp.Or(result.mediaType, mediaType)
	}
	return output, nil
}

func (r *mediaPlaceholderResolver) postMediaUpload(
	uploadURL string,
	mediaType string,
	mimeType string,
	headers map[string]string,
	data []byte,
	responseIDField string,
) (mediaUploadResult, error) {
	req, err := http.NewRequestWithContext(r.ctx, http.MethodPost, uploadURL, bytes.NewReader(data))
	if err != nil {
		return mediaUploadResult{}, err
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	req.Header.Set("Content-Type", mimeType)
	req.Header.Set("Accept", "application/json")

	applyTaskCredential(r.adaptor.credential, req.URL, req.Header)
	if err := channel.ApplyHeaderOverride(r.adaptor.headerOverrideInfo(overrideKey(r.info.ApiKey, r.adaptor.credential)), nil, req); err != nil {
		return mediaUploadResult{}, err
	}
	if err := r.adaptor.signTaskRequest(r.ctx, r.adaptor.channelType(), r.info.ChannelBaseUrl, r.info.ApiKey, r.adaptor.credential, http.MethodPost, req.URL, req.Header, bodySHA256(data)); err != nil {
		return mediaUploadResult{}, err
	}

	client, err := service.GetHttpClientWithProxySettings(r.info.ChannelSetting.Proxy, r.adaptor.channelSetting())
	if err != nil {
		return mediaUploadResult{}, err
	}
	uploadClient := *client
	credentialsStripped := false
	uploadClient.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if strings.EqualFold(via[len(via)-1].URL.Scheme, "https") && !strings.EqualFold(next.URL.Scheme, "https") {
			return errors.New("media upload redirect cannot downgrade HTTPS")
		}
		if pluginruntime.ValidateRequestURL(next.URL.String(), r.info.ChannelBaseUrl, r.adaptor.plugin.Meta.AllowedHosts) != nil {
			credentialsStripped = true
		}
		if credentialsStripped {
			if next.Body != nil && next.Body != http.NoBody {
				return errors.New("media upload redirect cannot replay a body to an unauthorized origin")
			}
			for name := range next.Header {
				switch http.CanonicalHeaderKey(name) {
				case "Accept", "Accept-Language":
				default:
					delete(next.Header, name)
				}
			}
			next.Host = ""
			next.URL.User = nil
		}
		if client.CheckRedirect != nil {
			if err := client.CheckRedirect(next, via); err != nil {
				if err == http.ErrUseLastResponse {
					return err
				}
				return errors.New(strings.ReplaceAll(err.Error(), next.URL.String(), next.URL.Scheme+"://"+next.URL.Host))
			}
			return nil
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}

	resp, err := uploadClient.Do(req)
	if err != nil {
		return mediaUploadResult{}, fmt.Errorf("media upload request failed: %s", sanitizeMediaUploadError(err.Error(), r.info.ApiKey))
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaUploadResponseSize+1))
	if err != nil {
		return mediaUploadResult{}, fmt.Errorf("failed to read media upload response: %s", sanitizeMediaUploadError(err.Error(), r.info.ApiKey))
	}
	if len(respBody) > maxMediaUploadResponseSize {
		return mediaUploadResult{}, errors.New("media upload response exceeds size limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := extractMediaUploadErrorMessage(respBody)
		if message != "" {
			return mediaUploadResult{}, fmt.Errorf("media upload failed (HTTP %d): %s", resp.StatusCode, sanitizeMediaUploadError(message, r.info.ApiKey))
		}
		return mediaUploadResult{}, fmt.Errorf("media upload failed with HTTP %d", resp.StatusCode)
	}
	var parsed map[string]any
	if err := common.Unmarshal(respBody, &parsed); err != nil {
		return mediaUploadResult{}, errors.New("media upload response is not valid JSON")
	}
	uploadedID, _ := parsed[responseIDField].(string)
	uploadedID = strings.TrimSpace(uploadedID)
	if uploadedID == "" {
		return mediaUploadResult{}, fmt.Errorf("media upload response missing %q", responseIDField)
	}
	upstreamType, _ := parsed["type"].(string)
	upstreamType = strings.ToLower(strings.TrimSpace(upstreamType))
	if upstreamType == "" {
		upstreamType = mediaType
	}
	return mediaUploadResult{id: uploadedID, mediaType: upstreamType}, nil
}

func resolvePlaceholderByteLimit(raw any) int64 {
	ceiling := maxInlineFileBytes()
	requested, ok := usageNumber(raw)
	if !ok || requested <= 0 {
		return ceiling
	}
	return min(int64(requested), ceiling)
}

func isHTTPMediaURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" && parsed.User == nil
}

func fetchSourceMediaBytes(sourceURL string, limit int64, mediaType string) ([]byte, string, string, error) {
	resp, err := downloadSourceMedia(sourceURL)
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to download source media: %s", sanitizeMediaUploadError(err.Error(), ""))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", fmt.Errorf("failed to download source media: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, "", "", fmt.Errorf("source media exceeds %d bytes", limit)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to read source media: %s", sanitizeMediaUploadError(err.Error(), ""))
	}
	if int64(len(data)) > limit {
		return nil, "", "", fmt.Errorf("source media exceeds %d bytes", limit)
	}
	filename := ""
	if parsed, parseErr := url.Parse(sourceURL); parseErr == nil {
		base := path.Base(parsed.Path)
		if base != "" && base != "/" && base != "." {
			filename = base
		}
	}
	mimeType := resolveMediaMimeType(resp.Header.Get("Content-Type"), filename, data, mediaType)
	return data, mimeType, filename, nil
}

func readMultipartMediaBytes(form *multipart.Form, fileRef string, limit int64, mediaType string) ([]byte, string, string, error) {
	if form == nil {
		return nil, "", "", errors.New("multipart form is unavailable for __mediaUpload fileRef")
	}
	field, index, validRef := pluginruntime.ParseFileReference(fileRef)
	files := form.File[field]
	if !validRef || index >= len(files) {
		return nil, "", "", fmt.Errorf("unknown file reference %q", fileRef)
	}
	header := files[index]
	if header.Size > limit {
		return nil, "", "", fmt.Errorf("uploaded media exceeds %d bytes", limit)
	}
	file, err := header.Open()
	if err != nil {
		return nil, "", "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, "", "", err
	}
	if int64(len(data)) > limit {
		return nil, "", "", fmt.Errorf("uploaded media exceeds %d bytes", limit)
	}
	mimeType := resolveMediaMimeType(header.Header.Get("Content-Type"), header.Filename, data, mediaType)
	return data, mimeType, header.Filename, nil
}

func decodeDataURLMediaBytes(dataURL string, limit int64, mediaType string) ([]byte, string, error) {
	rest, ok := strings.CutPrefix(dataURL, "data:")
	if !ok {
		return nil, "", errors.New("invalid __mediaUpload dataUrl")
	}
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, "", errors.New("invalid __mediaUpload dataUrl")
	}
	mimePart, isBase64 := strings.CutSuffix(meta, ";base64")
	if !isBase64 {
		return nil, "", errors.New("__mediaUpload dataUrl must be base64-encoded")
	}
	cleanedPayload := strings.TrimSpace(payload)
	if int64(base64.StdEncoding.DecodedLen(len(cleanedPayload))) > limit+3 {
		return nil, "", fmt.Errorf("dataUrl media exceeds %d bytes", limit)
	}
	data, err := base64.StdEncoding.DecodeString(cleanedPayload)
	if err != nil {
		return nil, "", errors.New("invalid base64 payload in __mediaUpload dataUrl")
	}
	if int64(len(data)) > limit {
		return nil, "", fmt.Errorf("dataUrl media exceeds %d bytes", limit)
	}
	mimeType := resolveMediaMimeType(mimePart, "", data, mediaType)
	return data, mimeType, nil
}

func resolveMediaMimeType(headerMime, filename string, data []byte, mediaType string) string {
	if parsed, _, err := mime.ParseMediaType(strings.TrimSpace(headerMime)); err == nil && parsed != "" && parsed != "application/octet-stream" {
		return strings.ToLower(parsed)
	}
	if ext := strings.ToLower(path.Ext(filename)); ext != "" {
		if byExt := mime.TypeByExtension(ext); byExt != "" {
			if parsed, _, err := mime.ParseMediaType(byExt); err == nil && parsed != "" {
				return strings.ToLower(parsed)
			}
		}
	}
	if len(data) > 0 {
		detected := http.DetectContentType(data)
		if parsed, _, err := mime.ParseMediaType(detected); err == nil && parsed != "" && parsed != "application/octet-stream" {
			return strings.ToLower(parsed)
		}
	}
	switch mediaType {
	case "image":
		return "image/jpeg"
	case "audio":
		return "audio/mpeg"
	case "video":
		return "video/mp4"
	default:
		return "application/octet-stream"
	}
}

func ensureFilenameExtension(name, mediaType, mimeType string) string {
	name = strings.TrimSpace(path.Base(name))
	if name == "." || name == "/" {
		name = ""
	}
	if name != "" && path.Ext(name) != "" {
		return name
	}
	ext := ""
	switch mimeType {
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	case "image/jpeg":
		ext = ".jpg"
	case "audio/mpeg":
		ext = ".mp3"
	case "audio/wav":
		ext = ".wav"
	case "video/mp4":
		ext = ".mp4"
	case "video/webm":
		ext = ".webm"
	default:
		switch mediaType {
		case "image":
			ext = ".jpg"
		case "audio":
			ext = ".mp3"
		case "video":
			ext = ".mp4"
		}
	}
	if name == "" {
		return cmp.Or(mediaType, "media") + ext
	}
	return name + ext
}

func ensureUploadFilenameQuery(uploadURL, filename string) (string, error) {
	parsed, err := url.Parse(uploadURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	existing := strings.TrimSpace(query.Get("name"))
	if existing == "" || path.Ext(existing) == "" {
		query.Set("name", filename)
		parsed.RawQuery = query.Encode()
	}
	return parsed.String(), nil
}

func extractMediaUploadErrorMessage(body []byte) string {
	var parsed struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
	}
	if err := common.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	switch errVal := parsed.Error.(type) {
	case string:
		if strings.TrimSpace(errVal) != "" {
			return strings.TrimSpace(errVal)
		}
	case map[string]any:
		if msg, _ := errVal["message"].(string); strings.TrimSpace(msg) != "" {
			return strings.TrimSpace(msg)
		}
	}
	return strings.TrimSpace(parsed.Message)
}

func sanitizeMediaUploadError(message, apiKey string) string {
	result := strings.TrimSpace(message)
	if key := strings.TrimSpace(apiKey); key != "" {
		result = strings.ReplaceAll(result, key, "[REDACTED]")
	}
	result = common.MaskSensitiveInfo(result)
	return result
}
