package service

import (
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVideoSubmissionFileSnapshot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TASK_VIDEO_SPOOL_DIR", dir)
	const taskID = "task_video_fixture"
	body, err := CreateVideoSubmissionFile(taskID, 1<<20)
	require.NoError(t, err)
	form := multipart.NewWriter(body)
	require.NoError(t, form.WriteField("model", "视频超分"))
	part, err := form.CreateFormFile("video", "fixture.mp4")
	require.NoError(t, err)
	_, err = io.WriteString(part, "fake-video")
	require.NoError(t, err)
	require.NoError(t, form.Close())
	require.NoError(t, body.Seal(form.FormDataContentType()))

	snapshot := &model.TaskSubmissionState{
		NoRetry: true, Headers: map[string]string{"Content-Type": form.FormDataContentType(), "Idempotency-Key": taskID}, Context: make(map[string]any),
	}
	body.AddSnapshotReference(snapshot.Context)
	encoded, err := common.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, common.Unmarshal(encoded, &snapshot))
	assert.NotContains(t, string(encoded), "fake-video")
	assert.NotContains(t, string(encoded), dir)
	assert.Empty(t, snapshot.Body)
	held, referenced, err := OpenVideoSubmissionFile(taskID, snapshot)
	assert.True(t, referenced)
	assert.Nil(t, held)
	require.ErrorIs(t, err, ErrVideoSubmissionBusy)
	refName := body.ref.Name
	body.Release()

	opened, referenced, err := OpenVideoSubmissionFile(taskID, snapshot)
	require.NoError(t, err)
	assert.True(t, referenced)
	assert.True(t, opened.MatchesSnapshot(snapshot))
	reader := multipart.NewReader(opened, form.Boundary())
	modelPart, err := reader.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "model", modelPart.FormName())
	videoPart, err := reader.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "video", videoPart.FormName())
	video, err := io.ReadAll(videoPart)
	require.NoError(t, err)
	assert.Equal(t, "fake-video", string(video))
	opened.Release()

	_, referenced, err = OpenVideoSubmissionFile("task_other", snapshot)
	assert.True(t, referenced)
	require.ErrorIs(t, err, errVideoSubmissionUnavailable)
	path := filepath.Join(dir, videoSubmissionDirectory, refName)
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	contents[len(contents)/2] ^= 1
	require.NoError(t, os.WriteFile(path, contents, 0600))
	_, _, err = OpenVideoSubmissionFile(taskID, snapshot)
	require.ErrorIs(t, err, errVideoSubmissionUnavailable)

	_, referenced, err = OpenVideoSubmissionFile(taskID, &model.TaskSubmissionState{Body: []byte("legacy")})
	require.NoError(t, err)
	assert.False(t, referenced)
}

func TestVideoSubmissionFileSizeAndAbandonedCleanup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TASK_VIDEO_SPOOL_DIR", dir)
	body, err := CreateVideoSubmissionFile("task_size", 5)
	require.NoError(t, err)
	_, err = body.Write([]byte("12345"))
	require.NoError(t, err)
	_, err = body.Write([]byte("6"))
	require.ErrorIs(t, err, common.ErrRequestBodyTooLarge)
	body.Discard()
	items, err := os.ReadDir(filepath.Join(dir, videoSubmissionDirectory))
	require.NoError(t, err)
	assert.Empty(t, items)
}
