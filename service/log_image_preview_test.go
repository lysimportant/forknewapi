package service

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/webp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func logPreviewTestImage(t *testing.T, encode func(io.Writer, image.Image) error) []byte {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, encode(&output, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	return output.Bytes()
}

func logPreviewTestWebP(w io.Writer, image image.Image) error {
	return webp.Encode(w, image)
}

func TestLogImagePreviewAccess(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "previews")
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", dir)
	for _, tc := range []struct {
		mime   string
		encode func(io.Writer, image.Image) error
	}{
		{"image/png", png.Encode},
		{"image/jpeg", func(w io.Writer, image image.Image) error { return jpeg.Encode(w, image, nil) }},
		{"image/webp", logPreviewTestWebP},
		{"image/gif", func(w io.Writer, image image.Image) error { return gif.Encode(w, image, nil) }},
	} {
		t.Run(tc.mime, func(t *testing.T) {
			original := logPreviewTestImage(t, tc.encode)
			preview := SaveLogImagePreview(17, base64.StdEncoding.EncodeToString(original))
			require.Regexp(t, `^/api/log/media/[0-9a-f]{32}$`, preview)
			id := strings.TrimPrefix(preview, "/api/log/media/")
			if runtime.GOOS != "windows" {
				dirInfo, err := os.Stat(dir)
				require.NoError(t, err)
				fileInfo, err := os.Stat(filepath.Join(dir, logImagePreviewFilename(id)))
				require.NoError(t, err)
				assert.Zero(t, dirInfo.Mode().Perm()&0o077)
				assert.Zero(t, fileInfo.Mode().Perm()&0o077)
			}
			for _, caseAccess := range []struct {
				viewer int
				admin  bool
				allow  bool
			}{{17, false, true}, {21, true, true}, {21, false, false}, {0, true, false}} {
				data, mime := ReadLogImagePreview(id, caseAccess.viewer, caseAccess.admin)
				if caseAccess.allow {
					assert.Equal(t, original, data)
					assert.Equal(t, tc.mime, mime)
				} else {
					assert.Nil(t, data)
					assert.Empty(t, mime)
				}
			}
		})
	}
	for _, id := range []string{"", "../secret", strings.Repeat("f", 33), strings.Repeat("A", 32)} {
		data, mime := ReadLogImagePreview(id, 17, true)
		assert.Nil(t, data)
		assert.Empty(t, mime)
	}
}

func TestLogImagePreviewRejectsDisabledInvalidAndOversize(t *testing.T) {
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", "")
	pngData := logPreviewTestImage(t, png.Encode)
	valid := base64.StdEncoding.EncodeToString(pngData)
	assert.Empty(t, SaveLogImagePreview(17, valid))
	data, mime := ReadLogImagePreview(strings.Repeat("a", 32), 17, true)
	assert.Nil(t, data)
	assert.Empty(t, mime)

	dir := t.TempDir()
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", dir)
	pixelOverflow := bytes.Clone(pngData)
	binary.BigEndian.PutUint32(pixelOverflow[16:20], 40_000)
	binary.BigEndian.PutUint32(pixelOverflow[20:24], 40_000)
	binary.BigEndian.PutUint32(pixelOverflow[29:33], crc32.ChecksumIEEE(pixelOverflow[12:29]))
	webpData := logPreviewTestImage(t, logPreviewTestWebP)
	vp8x := []byte("VP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	chunks := append(append([]byte("WEBP"), vp8x...), webpData[12:]...)
	webpCanvasMismatch := append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(chunks))), chunks...)
	for _, tc := range []struct{ name, encoded string }{
		{"invalid base64", "invalid!"},
		{"not an allowed image", base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))},
		{"missing image data", base64.StdEncoding.EncodeToString(pngData[:33])},
		{"pixel overflow", base64.StdEncoding.EncodeToString(pixelOverflow)},
		{"WebP canvas smaller than frame", base64.StdEncoding.EncodeToString(webpCanvasMismatch)},
		{"byte overflow", strings.Repeat("A", base64.StdEncoding.EncodedLen(logImagePreviewMaxImageBytes)+4)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Empty(t, SaveLogImagePreview(17, tc.encoded))
		})
	}
	assert.Empty(t, SaveLogImagePreview(0, valid))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestLogImagePreviewCapacityAndCleanup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", dir)
	imageData := logPreviewTestImage(t, png.Encode)
	encoded := base64.StdEncoding.EncodeToString(imageData)
	now := time.Now()
	assert.Empty(t, saveLogImagePreview(17, encoded, now, 1, 10))
	expired := saveLogImagePreview(17, encoded, now.Add(-logImagePreviewTTL), logImagePreviewMaxBytes, 1)
	require.NotEmpty(t, expired)
	assert.Empty(t, saveLogImagePreview(17, encoded, now, logImagePreviewMaxBytes, 1))
	assert.Empty(t, saveLogImagePreview(17, encoded, now, int64(binary.Size(logImagePreviewHeader{})+len(imageData)), 10))
	expiredID := strings.TrimPrefix(expired, "/api/log/media/")
	expiredPath := filepath.Join(dir, logImagePreviewFilename(expiredID))
	expiredFile, err := os.ReadFile(expiredPath)
	require.NoError(t, err)
	interruptedPath := filepath.Join(dir, logImagePreviewFilePrefix+strings.Repeat("b", 32)+logImagePreviewTempSuffix)
	require.NoError(t, os.WriteFile(interruptedPath, expiredFile[:binary.Size(logImagePreviewHeader{})], 0o600))
	data, mime := ReadLogImagePreview(expiredID, 17, true)
	assert.Nil(t, data)
	assert.Empty(t, mime)
	active := SaveLogImagePreview(17, encoded)
	require.NotEmpty(t, active)
	activeID := strings.TrimPrefix(active, "/api/log/media/")
	unrelated := filepath.Join(dir, logImagePreviewFilename(strings.Repeat("a", 32)))
	require.NoError(t, os.WriteFile(unrelated, []byte("unrelated"), 0o600))
	require.NoError(t, os.Chtimes(unrelated, now.Add(-2*logImagePreviewTTL), now.Add(-2*logImagePreviewTTL)))

	cleanupLogImagePreviews(now)

	_, err = os.Stat(expiredPath)
	assert.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(interruptedPath)
	assert.ErrorIs(t, err, os.ErrNotExist)
	assert.FileExists(t, unrelated)
	data, mime = ReadLogImagePreview(activeID, 17, false)
	assert.NotEmpty(t, data)
	assert.Equal(t, "image/png", mime)
}

func TestLogImagePreviewRejectsExternalSymlinks(t *testing.T) {
	dir := t.TempDir()
	external := t.TempDir()
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", external)
	encoded := base64.StdEncoding.EncodeToString(logPreviewTestImage(t, png.Encode))
	preview := SaveLogImagePreview(17, encoded)
	require.NotEmpty(t, preview)
	id := strings.TrimPrefix(preview, "/api/log/media/")
	name := logImagePreviewFilename(id)
	if err := os.Symlink(filepath.Join(external, name), filepath.Join(dir, name)); err != nil {
		t.Skip("OS permissions or filesystem do not support symlinks")
	}
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", dir)
	data, mime := ReadLogImagePreview(id, 17, true)
	assert.Nil(t, data)
	assert.Empty(t, mime)

	alias := filepath.Join(dir, "alias")
	require.NoError(t, os.Symlink(external, alias))
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", alias)
	assert.Empty(t, SaveLogImagePreview(17, encoded))
	data, mime = ReadLogImagePreview(id, 17, true)
	assert.Nil(t, data)
	assert.Empty(t, mime)
}
