package service

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/riff"
	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
	_ "golang.org/x/image/webp"
)

const (
	logImagePreviewTTL             = 7 * 24 * time.Hour
	logImagePreviewCleanupInterval = time.Hour
	logImagePreviewMaxImageBytes   = 18 << 20
	logImagePreviewMaxPixels       = 16 << 20
	logImagePreviewMaxBytes        = 2 << 30
	logImagePreviewMaxFiles        = 4096
	logImagePreviewMaxGIFFrames    = 256
	logImagePreviewIDBytes         = 16
	logImagePreviewFilePrefix      = "newapi-log-preview-"
	logImagePreviewFileSuffix      = ".cache"
	logImagePreviewTempSuffix      = ".tmp"
)

var (
	logImagePreviewMu    sync.Mutex
	logImagePreviewMagic = [8]byte{'N', 'A', 'P', 'I', 'I', 'M', 'G', '1'}
	logImagePreviewMIMEs = [...]string{"", "image/png", "image/jpeg", "image/webp", "image/gif"}
)

type logImagePreviewHeader struct {
	Magic     [8]byte
	Owner     uint64
	ExpiresAt int64
	Size      uint32
	Format    uint8
}

// SaveLogImagePreview stores validated inline image bytes without putting them in the log.
func SaveLogImagePreview(userID int, encoded string) string {
	return saveLogImagePreview(userID, encoded, time.Now(), logImagePreviewMaxBytes, logImagePreviewMaxFiles)
}

func saveLogImagePreview(userID int, encoded string, now time.Time, maxBytes int64, maxFiles int) string {
	if userID <= 0 || len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(logImagePreviewMaxImageBytes) ||
		strings.TrimSpace(os.Getenv("LOG_IMAGE_PREVIEW_DIR")) == "" {
		return ""
	}
	// Serializing saves bounds concurrent decoding and keeps capacity checks and publication together.
	logImagePreviewMu.Lock()
	defer logImagePreviewMu.Unlock()
	encoding := base64.RawStdEncoding
	if strings.ContainsRune(encoded, '=') {
		encoding = base64.StdEncoding
	}
	data, err := encoding.Strict().DecodeString(encoded)
	if err != nil || len(data) > logImagePreviewMaxImageBytes {
		return ""
	}
	format := logImagePreviewFormat(data)
	if format == 0 {
		return ""
	}
	header := logImagePreviewHeader{
		Magic: logImagePreviewMagic, Owner: uint64(userID), ExpiresAt: now.Add(logImagePreviewTTL).Unix(),
		Size: uint32(len(data)), Format: format,
	}
	root := openLogImagePreviewRoot(true)
	if root == nil {
		return ""
	}
	defer root.Close()
	if !logImagePreviewHasCapacity(root, maxBytes-int64(binary.Size(header)+len(data)), maxFiles-1) {
		return ""
	}
	var randomID [logImagePreviewIDBytes]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return ""
	}
	id := hex.EncodeToString(randomID[:])
	name := logImagePreviewFilename(id)
	if _, err := root.Lstat(name); !os.IsNotExist(err) {
		return ""
	}
	temp := logImagePreviewFilePrefix + id + logImagePreviewTempSuffix
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ""
	}
	defer root.Remove(temp)
	writeErr := binary.Write(file, binary.BigEndian, header)
	if writeErr == nil {
		_, writeErr = file.Write(data)
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		return ""
	}
	if err := root.Rename(temp, name); err != nil {
		return ""
	}
	return "/api/log/media/" + id
}

// ReadLogImagePreview returns an unexpired image to its owner or an authenticated admin.
// The caller supplies the viewer's identity and authorization decision.
func ReadLogImagePreview(id string, viewerID int, admin bool) ([]byte, string) {
	if viewerID <= 0 || !validLogImagePreviewID(id) {
		return nil, ""
	}
	root := openLogImagePreviewRoot(false)
	if root == nil {
		return nil, ""
	}
	defer root.Close()
	file, header := openLogImagePreviewEntry(root, logImagePreviewFilename(id))
	if file == nil {
		return nil, ""
	}
	defer file.Close()
	if time.Now().Unix() >= header.ExpiresAt || (!admin && header.Owner != uint64(viewerID)) {
		return nil, ""
	}
	data := make([]byte, header.Size)
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, ""
	}
	return data, logImagePreviewMIMEs[header.Format]
}

// StartLogImagePreviewCleanup sweeps this instance's disk cache at startup and hourly.
func StartLogImagePreviewCleanup() {
	if strings.TrimSpace(os.Getenv("LOG_IMAGE_PREVIEW_DIR")) == "" {
		return
	}
	go func() {
		cleanupLogImagePreviews(time.Now())
		ticker := time.NewTicker(logImagePreviewCleanupInterval)
		defer ticker.Stop()
		for now := range ticker.C {
			cleanupLogImagePreviews(now)
		}
	}()
}

func cleanupLogImagePreviews(now time.Time) {
	logImagePreviewMu.Lock()
	defer logImagePreviewMu.Unlock()
	root := openLogImagePreviewRoot(false)
	if root == nil {
		return
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !isLogImagePreviewEntry(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		file, header := openLogImagePreviewEntry(root, entry.Name())
		if file == nil {
			continue
		}
		file.Close()
		if now.Unix() >= header.ExpiresAt {
			_ = root.Remove(entry.Name())
		}
	}
}

func logImagePreviewHasCapacity(root *os.Root, bytesRemaining int64, filesRemaining int) bool {
	if bytesRemaining < 0 || filesRemaining < 0 {
		return false
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !isLogImagePreviewEntry(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return false
		}
		bytesRemaining -= info.Size()
		filesRemaining--
		if bytesRemaining < 0 || filesRemaining < 0 {
			return false
		}
	}
	return true
}

// Walk the configured directory from its filesystem root without following a symlink.
func openLogImagePreviewRoot(create bool) *os.Root {
	configured := strings.TrimSpace(os.Getenv("LOG_IMAGE_PREVIEW_DIR"))
	if configured == "" {
		return nil
	}
	dir, err := filepath.Abs(configured)
	if err != nil {
		return nil
	}
	volumeRoot := filepath.VolumeName(dir) + string(filepath.Separator)
	relative, ok := strings.CutPrefix(dir, volumeRoot)
	if !ok || relative == "" {
		return nil
	}
	root, err := os.OpenRoot(volumeRoot)
	if err != nil {
		return nil
	}
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		info, err := root.Lstat(part)
		if os.IsNotExist(err) && create {
			if err = root.Mkdir(part, 0o700); err == nil || os.IsExist(err) {
				info, err = root.Lstat(part)
			}
		}
		if err != nil || !info.IsDir() {
			root.Close()
			return nil
		}
		next, err := root.OpenRoot(part)
		root.Close()
		if err != nil {
			return nil
		}
		opened, err := next.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			next.Close()
			return nil
		}
		root = next
	}
	info, err := root.Stat(".")
	if err != nil || !logImagePreviewPrivateMode(info) {
		root.Close()
		return nil
	}
	return root
}

func openLogImagePreviewEntry(root *os.Root, name string) (*os.File, logImagePreviewHeader) {
	var header logImagePreviewHeader
	headerSize := int64(binary.Size(header))
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || !logImagePreviewPrivateMode(info) ||
		info.Size() < headerSize || info.Size() > headerSize+logImagePreviewMaxImageBytes {
		return nil, header
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, header
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !logImagePreviewPrivateMode(opened) ||
		binary.Read(file, binary.BigEndian, &header) != nil || header.Magic != logImagePreviewMagic ||
		header.Owner == 0 || header.Size == 0 || header.ExpiresAt <= 0 ||
		header.Format == 0 || int(header.Format) >= len(logImagePreviewMIMEs) || header.Size > logImagePreviewMaxImageBytes {
		file.Close()
		return nil, logImagePreviewHeader{}
	}
	expectedSize := headerSize + int64(header.Size)
	// A process may exit mid-write. The sweeper can identify an expired temporary
	// file from its complete header even if the image bytes were never all written.
	if opened.Size() != expectedSize && !(strings.HasSuffix(name, logImagePreviewTempSuffix) && opened.Size() < expectedSize) {
		file.Close()
		return nil, logImagePreviewHeader{}
	}
	return file, header
}

func logImagePreviewPrivateMode(info os.FileInfo) bool {
	// Windows files inherit the ACL of their containing directory.
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o077 == 0
}

func validLogImagePreviewID(id string) bool {
	if len(id) != 2*logImagePreviewIDBytes {
		return false
	}
	for i := range len(id) {
		if b := id[i]; !(b >= '0' && b <= '9' || b >= 'a' && b <= 'f') {
			return false
		}
	}
	return true
}

func logImagePreviewFilename(id string) string {
	return logImagePreviewFilePrefix + id + logImagePreviewFileSuffix
}

func isLogImagePreviewEntry(name string) bool {
	name, ok := strings.CutPrefix(name, logImagePreviewFilePrefix)
	if !ok {
		return false
	}
	if id, ok := strings.CutSuffix(name, logImagePreviewFileSuffix); ok {
		return validLogImagePreviewID(id)
	}
	id, ok := strings.CutSuffix(name, logImagePreviewTempSuffix)
	return ok && validLogImagePreviewID(id)
}

func logImagePreviewFormat(data []byte) uint8 {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > logImagePreviewMaxPixels/config.Height {
		return 0
	}
	if format == "gif" {
		if !logImagePreviewGIFWithinBudget(data) {
			return 0
		}
		if _, err := gif.DecodeAll(bytes.NewReader(data)); err != nil {
			return 0
		}
		return 4
	}
	var code uint8
	switch format {
	case "png":
		code = 1
	case "jpeg":
		code = 2
	case "webp":
		if !logImagePreviewWebPFrameMatches(data, config) {
			return 0
		}
		code = 3
	default:
		return 0
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return 0
	}
	return code
}

// A VP8X chunk may claim a smaller canvas than the actual image dimensions.
func logImagePreviewWebPFrameMatches(data []byte, config image.Config) bool {
	_, chunks, err := riff.NewReader(bytes.NewReader(data))
	if err != nil {
		return false
	}
	for {
		id, length, chunk, err := chunks.Next()
		if err != nil {
			return false
		}
		switch id {
		case riff.FourCC{'V', 'P', '8', ' '}:
			decoder := vp8.NewDecoder()
			decoder.Init(chunk, int(length))
			frame, err := decoder.DecodeFrameHeader()
			return err == nil && frame.Width == config.Width && frame.Height == config.Height
		case riff.FourCC{'V', 'P', '8', 'L'}:
			frame, err := vp8l.DecodeConfig(chunk)
			return err == nil && frame.Width == config.Width && frame.Height == config.Height
		}
	}
}

// GIF animation can hold many compressed frames. Bound their cumulative pixels
// before decoding, skipping length-prefixed blocks without expanding their data.
func logImagePreviewGIFWithinBudget(data []byte) bool {
	if len(data) < 13 {
		return false
	}
	colorTableSize := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << ((flags & 7) + 1)
	}
	offset := 13 + colorTableSize(data[10])
	frames, pixelsRemaining := 0, logImagePreviewMaxPixels
	for offset < len(data) {
		switch data[offset] {
		case 0x3b:
			return frames > 0 && offset == len(data)-1
		case 0x21:
			offset += 2
		case 0x2c:
			if len(data)-offset < 10 || frames >= logImagePreviewMaxGIFFrames {
				return false
			}
			width := int(binary.LittleEndian.Uint16(data[offset+5 : offset+7]))
			height := int(binary.LittleEndian.Uint16(data[offset+7 : offset+9]))
			if width <= 0 || height <= 0 || width > pixelsRemaining/height {
				return false
			}
			frames++
			pixelsRemaining -= width * height
			offset += 11 + colorTableSize(data[offset+9])
		default:
			return false
		}
		for offset < len(data) {
			blockSize := int(data[offset])
			offset += 1 + blockSize
			if blockSize == 0 {
				break
			}
		}
	}
	return false
}
