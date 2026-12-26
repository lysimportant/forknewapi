package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"runtime"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	videoSubmissionDirectory = "newapi-video-submissions-v1"
	videoSubmissionReference = "newapi_video_submission_v1"
	videoSubmissionFileKey   = "newapi_video_submission_file"
)

var ErrVideoSubmissionBusy = errors.New("video submission is in use")

var errVideoSubmissionUnavailable = errors.New("video submission file is unavailable or inconsistent")

type videoSubmissionReferenceData struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type"`
}

// VideoSubmissionFile holds the exclusive submission lock until its file is closed.
type VideoSubmissionFile struct {
	root   *os.Root
	file   *os.File
	taskID string
	ref    videoSubmissionReferenceData
	limit  int64
	digest hash.Hash
	reader *io.SectionReader
}

// CreateVideoSubmissionFile opens a private file before encoding the outbound form.
func CreateVideoSubmissionFile(taskID string, limit int64) (*VideoSubmissionFile, error) {
	if !validVideoSubmissionTaskID(taskID) {
		return nil, errVideoSubmissionUnavailable
	}
	root, err := openVideoSubmissionRoot(true)
	if err != nil {
		return nil, err
	}
	name := taskID + "." + rand.Text() + ".multipart"
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		_ = root.Close()
		return nil, errVideoSubmissionUnavailable
	}
	body := &VideoSubmissionFile{root: root, file: file, taskID: taskID, ref: videoSubmissionReferenceData{Name: name}, limit: limit, digest: sha256.New()}
	if err := tryLockVideoSubmission(file); err != nil {
		body.Discard()
		return nil, err
	}
	return body, nil
}

func (b *VideoSubmissionFile) Write(p []byte) (int, error) {
	if b.reader != nil || int64(len(p)) > b.limit-b.ref.Size {
		return 0, common.ErrRequestBodyTooLarge
	}
	n, err := b.file.Write(p)
	if err != nil {
		return n, errVideoSubmissionUnavailable
	}
	b.ref.Size += int64(n)
	_, _ = b.digest.Write(p[:n])
	return n, nil
}

// Seal makes the complete encoded body durable before its reference is saved.
func (b *VideoSubmissionFile) Seal(contentType string) error {
	if !validVideoSubmissionContentType(contentType) || b.ref.Size <= 0 {
		return errVideoSubmissionUnavailable
	}
	if err := b.file.Sync(); err != nil {
		return errVideoSubmissionUnavailable
	}
	if runtime.GOOS != "windows" {
		dir, err := b.root.Open(".")
		if err != nil {
			return errVideoSubmissionUnavailable
		}
		err = dir.Sync()
		_ = dir.Close()
		if err != nil {
			return errVideoSubmissionUnavailable
		}
	}
	b.ref.ContentType, b.ref.SHA256 = contentType, hex.EncodeToString(b.digest.Sum(nil))
	b.digest = nil
	b.reader = io.NewSectionReader(b.file, 0, b.ref.Size)
	return nil
}

func (b *VideoSubmissionFile) Read(p []byte) (int, error) { return b.reader.Read(p) }
func (b *VideoSubmissionFile) Size() int64                { return b.ref.Size }
func (b *VideoSubmissionFile) SHA256() string             { return b.ref.SHA256 }
func (b *VideoSubmissionFile) ContentType() string        { return b.ref.ContentType }

func (b *VideoSubmissionFile) NewReader() (io.ReadCloser, error) {
	return io.NopCloser(io.NewSectionReader(b.file, 0, b.ref.Size)), nil
}

// AddSnapshotReference records only host-owned metadata in the existing snapshot.
func (b *VideoSubmissionFile) AddSnapshotReference(values map[string]any) {
	values[videoSubmissionReference] = b.ref
}

// OpenVideoSubmissionFile distinguishes legacy inline snapshots from disk snapshots.
// It locks the file before the recovery worker claims the task row.
func OpenVideoSubmissionFile(taskID string, submission *model.TaskSubmissionState) (*VideoSubmissionFile, bool, error) {
	if submission == nil {
		return nil, false, nil
	}
	value, referenced := submission.Context[videoSubmissionReference]
	if !referenced {
		return nil, false, nil
	}
	encoded, err := common.Marshal(value)
	var ref videoSubmissionReferenceData
	if err != nil || common.Unmarshal(encoded, &ref) != nil || videoSubmissionTaskID(ref.Name) != taskID || taskID == "" ||
		len(submission.Body) != 0 || ref.Size <= 0 || ref.Size > int64(constant.DefaultVideoMultipartBodyMB)<<20 ||
		!validVideoSubmissionContentType(ref.ContentType) || submission.Headers["Content-Type"] != ref.ContentType ||
		!submission.NoRetry || submission.Headers["Idempotency-Key"] == "" ||
		len(ref.SHA256) != 2*sha256.Size {
		return nil, true, errVideoSubmissionUnavailable
	}
	root, err := openVideoSubmissionRoot(false)
	if err != nil {
		return nil, true, err
	}
	file, err := openLockedVideoSubmission(root, ref.Name)
	if err != nil {
		_ = root.Close()
		return nil, true, err
	}
	body := &VideoSubmissionFile{root: root, file: file, taskID: taskID, ref: ref, reader: io.NewSectionReader(file, 0, ref.Size)}
	stat, err := file.Stat()
	if err != nil || stat.Size() != ref.Size || !matchesVideoSubmissionBoundary(file, ref) {
		body.Release()
		return nil, true, errVideoSubmissionUnavailable
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, io.NewSectionReader(file, 0, ref.Size)); err != nil || hex.EncodeToString(digest.Sum(nil)) != ref.SHA256 {
		body.Release()
		return nil, true, errVideoSubmissionUnavailable
	}
	return body, true, nil
}

// MatchesSnapshot guards against a submission row changing between opening and claiming it.
func (b *VideoSubmissionFile) MatchesSnapshot(submission *model.TaskSubmissionState) bool {
	if submission == nil || len(submission.Body) != 0 || submission.Headers["Content-Type"] != b.ref.ContentType {
		return false
	}
	encoded, err := common.Marshal(submission.Context[videoSubmissionReference])
	var ref videoSubmissionReferenceData
	return err == nil && common.Unmarshal(encoded, &ref) == nil && ref == b.ref
}

// HoldVideoSubmissionFile keeps the original attempt locked through its committed result or failure.
func HoldVideoSubmissionFile(c *gin.Context, body *VideoSubmissionFile) {
	c.Set(videoSubmissionFileKey, body)
}

func ReleaseVideoSubmissionFile(c *gin.Context) {
	if body, ok := common.GetContextKeyType[*VideoSubmissionFile](c, videoSubmissionFileKey); ok && body != nil {
		c.Set(videoSubmissionFileKey, nil)
		body.Release()
	}
}

// Release unlocks a pending file and discards it only for a persisted terminal submission.
func (b *VideoSubmissionFile) Release() {
	if terminalVideoSubmission(b.taskID) {
		b.Discard()
		return
	}
	_ = b.file.Close()
	_ = b.root.Close()
}

// Discard deletes a file that has never been published, or belongs to a terminal submission.
func (b *VideoSubmissionFile) Discard() {
	if err := removeVideoSubmissionFile(b.root, b.file, b.ref.Name); err != nil {
		logger.LogWarn(nil, "could not remove terminal video submission file")
	}
	_ = b.root.Close()
}

// CleanupTerminalVideoSubmissions handles a crash after the task ended but before file cleanup.
func CleanupTerminalVideoSubmissions(ctx context.Context) {
	root, err := openVideoSubmissionRoot(false)
	if err != nil {
		return
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return
	}
	defer dir.Close()
	for {
		entries, readErr := dir.ReadDir(64)
		for _, entry := range entries {
			if ctx.Err() != nil {
				return
			}
			name := entry.Name()
			taskID := videoSubmissionTaskID(name)
			if taskID == "" || !entry.Type().IsRegular() {
				continue
			}
			if file, err := openLockedVideoSubmission(root, name); err == nil {
				if terminalVideoSubmission(taskID) {
					_ = removeVideoSubmissionFile(root, file, name)
				} else {
					_ = file.Close()
				}
			}
		}
		if readErr != nil {
			return
		}
	}
}

func terminalVideoSubmission(taskID string) bool {
	if model.DB == nil {
		return false
	}
	task, found, err := model.GetUniqueByOnlyTaskId(taskID)
	if err != nil || !found || task == nil || task.PrivateData.Submission == nil {
		return false
	}
	status := task.PrivateData.Submission.Status
	return status == model.TaskSubmissionCompleted || status == model.TaskSubmissionFailed
}

func openVideoSubmissionRoot(create bool) (*os.Root, error) {
	dir := common.TaskVideoSpoolDir()
	if dir == "" {
		return nil, errVideoSubmissionUnavailable
	}
	if create && os.MkdirAll(dir, 0700) != nil {
		return nil, errVideoSubmissionUnavailable
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errVideoSubmissionUnavailable
	}
	defer parent.Close()
	if create {
		if err := parent.Mkdir(videoSubmissionDirectory, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, errVideoSubmissionUnavailable
		}
	}
	info, err := parent.Lstat(videoSubmissionDirectory)
	if err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errVideoSubmissionUnavailable
	}
	root, err := parent.OpenRoot(videoSubmissionDirectory)
	if err != nil {
		return nil, errVideoSubmissionUnavailable
	}
	return root, nil
}

func openLockedVideoSubmission(root *os.Root, name string) (*os.File, error) {
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return nil, errVideoSubmissionUnavailable
	}
	file, err := root.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return nil, errVideoSubmissionUnavailable
	}
	after, err := file.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		_ = file.Close()
		return nil, errVideoSubmissionUnavailable
	}
	if err := tryLockVideoSubmission(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func removeVideoSubmissionFile(root *os.Root, file *os.File, name string) error {
	info, err := file.Stat()
	defer file.Close()
	if err != nil {
		return err
	}
	if current, err := root.Lstat(name); err == nil && current.Mode().IsRegular() && os.SameFile(info, current) {
		if runtime.GOOS == "windows" {
			// Windows handles opened by Go deny deletion until they are closed.
			_ = file.Close()
		}
		return root.Remove(name)
	}
	return nil
}

func validVideoSubmissionTaskID(taskID string) bool {
	return strings.HasPrefix(taskID, "task_") && len(taskID) > len("task_") && len(taskID) <= 128 &&
		!strings.ContainsFunc(taskID, func(r rune) bool {
			return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-')
		})
}

func videoSubmissionTaskID(filename string) string {
	stem, ok := strings.CutSuffix(filename, ".multipart")
	taskID, nonce, split := strings.Cut(stem, ".")
	if !ok || !split || !validVideoSubmissionTaskID(taskID) || len(nonce) != 26 ||
		strings.ContainsFunc(nonce, func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') }) {
		return ""
	}
	return taskID
}

func validVideoSubmissionContentType(value string) bool {
	mediaType, params, err := mime.ParseMediaType(value)
	if err != nil || mediaType != "multipart/form-data" {
		return false
	}
	return multipart.NewWriter(io.Discard).SetBoundary(params["boundary"]) == nil
}

func matchesVideoSubmissionBoundary(file *os.File, ref videoSubmissionReferenceData) bool {
	_, params, _ := mime.ParseMediaType(ref.ContentType)
	boundary := params["boundary"]
	start := []byte("--" + boundary + "\r\n")
	end := []byte("\r\n--" + boundary + "--\r\n")
	if ref.Size < int64(len(start)+len(end)) {
		return false
	}
	first, last := make([]byte, len(start)), make([]byte, len(end))
	_, firstErr := file.ReadAt(first, 0)
	_, lastErr := file.ReadAt(last, ref.Size-int64(len(end)))
	return firstErr == nil && lastErr == nil && bytes.Equal(first, start) && bytes.Equal(last, end)
}
