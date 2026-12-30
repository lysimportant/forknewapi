package controller

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type videoSubmissionTestTransport func(*http.Request) (*http.Response, error)

func (transport videoSubmissionTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

// setupPendingSubmissionDB creates an isolated SQLite database holding only the
// task table used by the pending submission recovery loop, and restores the
// previous global connections afterwards.
func setupPendingSubmissionDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "pending_submission.sqlite")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Task{}))
	model.DB, model.LOG_DB = db, db
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
	})
	return db
}

func seedPendingSubmission(t *testing.T, db *gorm.DB, updatedAt int64, taskStatus model.TaskStatus) *model.Task {
	t.Helper()
	task := &model.Task{
		CreatedAt: updatedAt,
		UpdatedAt: updatedAt,
		TaskID:    fmt.Sprintf("task_pending_%d", updatedAt),
		Platform:  constant.TaskPlatform("test"),
		UserId:    1,
		Group:     "default",
		Status:    taskStatus,
		PrivateData: model.TaskPrivateData{
			Submission: &model.TaskSubmissionState{
				Status:    model.TaskSubmissionPending,
				PluginKey: "test-plugin",
				UpdatedAt: updatedAt,
			},
		},
	}
	require.NoError(t, db.Create(task).Error)
	return task
}

// TestClaimPendingSubmissionSkipsLiveSubmission keeps a submission that is
// still owned by a live request away from the recovery loop: replaying it would
// create a second upstream task and a second charge.
func TestClaimPendingSubmissionSkipsLiveSubmission(t *testing.T) {
	db := setupPendingSubmissionDB(t)
	now := time.Now()
	task := seedPendingSubmission(t, db, now.Add(-10*time.Second).UnixMilli(), model.TaskStatusNotStart)

	claimed, ok, err := claimPendingSubmission(task.ID)
	require.NoError(t, err)
	assert.False(t, ok, "a submission younger than the in-flight grace must not be claimed")
	assert.Nil(t, claimed)

	stored := &model.Task{}
	require.NoError(t, db.First(stored, task.ID).Error)
	require.NotNil(t, stored.PrivateData.Submission)
	assert.Equal(t, model.TaskSubmissionPending, stored.PrivateData.Submission.Status)
}

// TestClaimPendingSubmissionClaimsStaleSubmission verifies that a submission
// left behind by a crashed process is still recoverable after the grace period.
func TestClaimPendingSubmissionClaimsStaleSubmission(t *testing.T) {
	db := setupPendingSubmissionDB(t)
	now := time.Now()
	task := seedPendingSubmission(t, db, now.Add(-10*time.Minute).UnixMilli(), model.TaskStatusNotStart)

	claimed, ok, err := claimPendingSubmission(task.ID)
	require.NoError(t, err)
	assert.True(t, ok)
	require.NotNil(t, claimed)
	require.NotNil(t, claimed.PrivateData.Submission)
	assert.Equal(t, model.TaskSubmissionRecovering, claimed.PrivateData.Submission.Status)

	stored := &model.Task{}
	require.NoError(t, db.First(stored, task.ID).Error)
	require.NotNil(t, stored.PrivateData.Submission)
	assert.Equal(t, model.TaskSubmissionRecovering, stored.PrivateData.Submission.Status)
}

// TestClaimPendingSubmissionSkipsTerminalTasks keeps finished tasks out of
// recovery even when their submission record is stale.
func TestClaimPendingSubmissionSkipsTerminalTasks(t *testing.T) {
	db := setupPendingSubmissionDB(t)
	now := time.Now()
	task := seedPendingSubmission(t, db, now.Add(-10*time.Minute).UnixMilli(), model.TaskStatusSuccess)

	claimed, ok, err := claimPendingSubmission(task.ID)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Nil(t, claimed)
}

// TestClaimPendingSubmissionSkipsRecentRecovery keeps a second instance from
// claiming a submission that is already being replayed by someone else.
func TestClaimPendingSubmissionSkipsRecentRecovery(t *testing.T) {
	db := setupPendingSubmissionDB(t)
	now := time.Now()
	task := seedPendingSubmission(t, db, now.Add(-10*time.Minute).UnixMilli(), model.TaskStatusNotStart)
	task.PrivateData.Submission.Status = model.TaskSubmissionRecovering
	task.PrivateData.Submission.UpdatedAt = now.Add(-30 * time.Second).UnixMilli()
	require.NoError(t, db.Save(task).Error)

	claimed, ok, err := claimPendingSubmission(task.ID)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Nil(t, claimed)
}

func TestRecoverPendingVideoSubmission(t *testing.T) {
	db := setupPendingSubmissionDB(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}))
	previousCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = previousCache })
	spoolDir := t.TempDir()
	t.Setenv("TASK_VIDEO_SPOOL_DIR", spoolDir)
	service.InitHttpClient()
	const pluginKey = "klong-video-partner"
	_, available := jsplugin.DefaultRegistry.Generation().Get(pluginKey)
	require.True(t, available)
	client := service.GetHttpClient()
	require.NotNil(t, client)
	previousTransport := client.Transport
	t.Cleanup(func() { client.Transport = previousTransport })

	for _, tc := range []struct{ name, damage string }{
		{"restart succeeds", ""}, {"missing file", "missing"}, {"corrupt file", "corrupt"}, {"boundary mismatch", "boundary"},
		{"legacy inline", "legacy"}, {"idempotency conflict", "conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const key = "stable-recovery-key"
			seen := 0
			client.Transport = videoSubmissionTestTransport(func(r *http.Request) (*http.Response, error) {
				seen++
				defer r.Body.Close()
				assert.Equal(t, key, r.Header.Get("Idempotency-Key"))
				if tc.damage == "legacy" {
					body, err := io.ReadAll(r.Body)
					assert.NoError(t, err)
					assert.JSONEq(t, `{"model":"fixture"}`, string(body))
				} else {
					media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
					assert.NoError(t, err)
					assert.Equal(t, "multipart/form-data", media)
					part, err := multipart.NewReader(r.Body, params["boundary"]).NextPart()
					if assert.NoError(t, err) {
						assert.Equal(t, "video", part.FormName())
						body, err := io.ReadAll(part)
						assert.NoError(t, err)
						assert.Equal(t, "fixture-video", string(body))
					}
				}
				status := http.StatusAccepted
				body := `{"id":"recovered-task"}`
				if tc.damage == "conflict" {
					status = http.StatusConflict
					body = `{"error":"idempotency conflict"}`
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			baseURL := "https://upstream.invalid"
			channel := &model.Channel{Type: constant.ChannelTypeOpenAI, BaseURL: &baseURL, Status: common.ChannelStatusEnabled}
			require.NoError(t, db.Create(channel).Error)
			task := &model.Task{TaskID: model.GenerateTaskID(), ChannelId: channel.Id, Status: model.TaskStatusNotStart,
				Properties: model.Properties{OriginModelName: "fixture", UpstreamModelName: "视频超分"}}
			submission := &model.TaskSubmissionState{
				Status: model.TaskSubmissionPending, PluginKey: pluginKey, URL: baseURL + "/v1/videos", Method: http.MethodPost, PublicTaskID: task.TaskID,
				UpdatedAt: time.Now().Add(-2 * pendingSubmissionInFlightGrace).UnixMilli(), NoRetry: true,
				Headers: map[string]string{"Idempotency-Key": key}, Context: make(map[string]any),
			}
			task.PrivateData.Submission = submission
			if tc.damage == "legacy" {
				submission.Body = []byte(`{"model":"fixture"}`)
				submission.Headers["Content-Type"] = "application/json"
				require.NoError(t, db.Create(task).Error)
			} else {
				body, err := service.CreateVideoSubmissionFile(task.TaskID, 1<<20)
				require.NoError(t, err)
				writer := multipart.NewWriter(body)
				part, err := writer.CreateFormFile("video", "fixture.mp4")
				require.NoError(t, err)
				_, err = io.WriteString(part, "fixture-video")
				require.NoError(t, err)
				require.NoError(t, writer.Close())
				require.NoError(t, body.Seal(writer.FormDataContentType()))
				submission.Headers["Content-Type"] = writer.FormDataContentType()
				body.AddSnapshotReference(submission.Context)
				require.NoError(t, db.Create(task).Error)
				if tc.damage == "" {
					RecoverPendingTaskSubmissions(t.Context())
					assert.Zero(t, seen)
					var live model.Task
					require.NoError(t, db.First(&live, task.ID).Error)
					assert.Equal(t, model.TaskSubmissionPending, live.PrivateData.Submission.Status)
				}
				body.Release()
				paths, err := filepath.Glob(filepath.Join(spoolDir, "*", task.TaskID+".*.multipart"))
				require.NoError(t, err)
				require.Len(t, paths, 1)
				switch tc.damage {
				case "missing":
					require.NoError(t, os.Remove(paths[0]))
				case "corrupt":
					require.NoError(t, os.WriteFile(paths[0], []byte("corrupt"), 0600))
				case "boundary":
					submission.Headers["Content-Type"] = "multipart/form-data; boundary=wrong"
					require.NoError(t, db.Save(task).Error)
				}
			}
			RecoverPendingTaskSubmissions(t.Context())
			var result model.Task
			require.NoError(t, db.First(&result, task.ID).Error)
			if tc.damage == "" || tc.damage == "legacy" {
				assert.Equal(t, 1, seen)
				assert.Equal(t, model.TaskSubmissionCompleted, result.PrivateData.Submission.Status)
				assert.Equal(t, "recovered-task", result.PrivateData.UpstreamTaskID)
				paths, err := filepath.Glob(filepath.Join(spoolDir, "*", task.TaskID+".*.multipart"))
				require.NoError(t, err)
				assert.Empty(t, paths)
			} else {
				if tc.damage == "conflict" {
					assert.Equal(t, 1, seen)
					assert.Contains(t, result.FailReason, "ambiguous")
				} else {
					assert.Zero(t, seen)
					assert.Contains(t, result.FailReason, "missing or inconsistent")
				}
				assert.Equal(t, model.TaskSubmissionNeedsReview, result.PrivateData.Submission.Status)
				if tc.damage != "missing" {
					paths, err := filepath.Glob(filepath.Join(spoolDir, "*", task.TaskID+".*.multipart"))
					require.NoError(t, err)
					assert.Len(t, paths, 1, "review files must remain available")
				}
			}
		})
	}
}

func TestKlongUpscaleSubmissionRejectionKeepsOneAttempt(t *testing.T) {
	const modelName = "视频超分"
	plugin, available := jsplugin.DefaultRegistry.Generation().Get("klong-video-partner")
	require.True(t, available)
	db := setupPendingSubmissionDB(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}))
	spoolDir := t.TempDir()
	t.Setenv("TASK_VIDEO_SPOOL_DIR", spoolDir)
	withTieredBillingConfig(t, map[string]string{modelName: "tiered_expr"}, map[string]string{modelName: `u("seconds") * 0.01`})
	oldRetries := common.RetryTimes
	common.RetryTimes = 2
	t.Cleanup(func() { common.RetryTimes = oldRetries })
	service.InitHttpClient()
	client := service.GetHttpClient()
	require.NotNil(t, client)
	previousTransport := client.Transport
	t.Cleanup(func() { client.Transport = previousTransport })
	baseURL := "https://upstream.invalid"
	channel := model.Channel{Type: constant.ChannelTypeTaskPlugin, BaseURL: &baseURL, Key: "fixture-auth", Status: common.ChannelStatusEnabled}
	require.NoError(t, db.Create(&channel).Error)

	for _, tc := range []struct {
		name      string
		status    int
		body      string
		wantState string
		retained  bool
	}{
		{name: http.StatusText(http.StatusBadRequest), status: http.StatusBadRequest, wantState: model.TaskSubmissionFailed, retained: false},
		{name: http.StatusText(http.StatusConflict), status: http.StatusConflict, wantState: model.TaskSubmissionNeedsReview, retained: true},
		{name: "Gateway Timeout without evidence", status: http.StatusGatewayTimeout, wantState: model.TaskSubmissionFailed, retained: false},
		{name: "Gateway Timeout with upstream task ID", status: http.StatusGatewayTimeout, body: `{"data":{"task_id":"vendor-job"}}`, wantState: model.TaskSubmissionNeedsReview, retained: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := 0
			responseBody := tc.body
			if responseBody == "" {
				responseBody = `{"error":"synthetic provider response"}`
			}
			client.Transport = videoSubmissionTestTransport(func(request *http.Request) (*http.Response, error) {
				seen++
				defer request.Body.Close()
				assert.NoError(t, request.ParseMultipartForm(1024))
				if request.MultipartForm != nil {
					defer request.MultipartForm.RemoveAll()
					assert.Equal(t, modelName, request.FormValue("model"))
					assert.Len(t, request.MultipartForm.File["video"], 1)
					assert.NotEmpty(t, request.Header.Get("Idempotency-Key"))
					assert.Equal(t, request.Header.Get("Idempotency-Key"), request.FormValue("idempotency_key"))
					assert.NotEqual(t, "client-supplied", request.FormValue("idempotency_key"))
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(responseBody))}, nil
			})
			var input bytes.Buffer
			writer := multipart.NewWriter(&input)
			require.NoError(t, writer.WriteField("model", modelName))
			require.NoError(t, writer.WriteField("idempotency_key", "client-supplied"))
			part, err := writer.CreateFormFile("file", "fixture.mp4")
			require.NoError(t, err)
			_, err = io.WriteString(part, "fixture-video")
			require.NoError(t, err)
			require.NoError(t, writer.Close())

			c := taskSubmissionTestContext()
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", &input)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			c.Set("task_request", map[string]any{"model": modelName})
			c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Plugin: plugin})
			common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, baseURL)
			common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
			common.SetContextKey(c, constant.ContextKeyChannelKey, channel.Key)
			var billingEvents []string
			billing := &taskSubmissionTestBilling{events: &billingEvents}
			info := taskSubmissionRelayInfo(billing)
			info.OriginModelName, info.UserGroup = modelName, "default"
			info.PublicTaskID, info.LockedChannel = model.GenerateTaskID(), &channel
			outcome, taskErr := executeTaskSubmissionWith(c, info, relay.RelayTaskSubmit)
			require.Nil(t, outcome)
			require.NotNil(t, taskErr)
			assert.Equal(t, tc.status, taskErr.StatusCode)
			assert.True(t, taskErr.NoRetry)
			assert.Equal(t, 1, seen)
			var stored model.Task
			require.NoError(t, db.Where("task_id = ?", info.PublicTaskID).First(&stored).Error)
			assert.Equal(t, tc.wantState, stored.PrivateData.Submission.Status)
			paths, err := filepath.Glob(filepath.Join(spoolDir, "*", info.PublicTaskID+".*.multipart"))
			require.NoError(t, err)
			if tc.retained {
				assert.NotContains(t, billingEvents, "settle")
				assert.Positive(t, stored.Quota)
				assert.Len(t, paths, 1)
			} else {
				assert.Contains(t, billingEvents, "settle")
				assert.Zero(t, stored.Quota)
				assert.Empty(t, paths)
				RecoverPendingTaskSubmissions(t.Context())
				assert.Equal(t, 1, seen)
			}
		})
	}
}

func TestKlongUpscaleVideoContentProxy(t *testing.T) {
	db := setupPendingSubmissionDB(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}))
	previousCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = previousCache })
	const upstreamID = "provider-video-id"
	baseURL := "https://upstream.invalid"
	channel := model.Channel{Type: constant.ChannelTypeTaskPlugin, BaseURL: &baseURL, Key: "provider-fixture", Status: common.ChannelStatusEnabled}
	require.NoError(t, db.Create(&channel).Error)
	task := model.Task{TaskID: "task_upscale_result", UserId: 42, ChannelId: channel.Id, Status: model.TaskStatusSuccess,
		Platform: "klong-video-partner", Properties: model.Properties{UpstreamModelName: "视频超分"},
		PrivateData: model.TaskPrivateData{UpstreamTaskID: upstreamID, Execution: &model.TaskExecutionSnapshot{TaskPlugin: &model.TaskPluginSnapshot{Key: "klong-video-partner"}}}}
	require.NoError(t, db.Create(&task).Error)
	service.InitHttpClient()
	client := service.GetHttpClient()
	require.NotNil(t, client)
	previousTransport := client.Transport
	t.Cleanup(func() { client.Transport = previousTransport })
	var methods []string
	client.Transport = videoSubmissionTestTransport(func(request *http.Request) (*http.Response, error) {
		methods = append(methods, request.Method)
		assert.Equal(t, baseURL+"/v1/videos/"+upstreamID+"/content", request.URL.String())
		assert.Equal(t, "Bearer provider-fixture", request.Header.Get("Authorization"))
		assert.Equal(t, "bytes=0-3", request.Header.Get("Range"))
		assert.Equal(t, `"fixture-etag"`, request.Header.Get("If-Range"))
		body := ""
		if request.Method == http.MethodGet {
			body = "data"
		}
		return &http.Response{StatusCode: http.StatusPartialContent, Request: request, Body: io.NopCloser(strings.NewReader(body)),
			Header: http.Header{"Content-Type": {"video/mp4"}, "Content-Range": {"bytes 0-3/10"}, "Content-Length": {"4"}}}, nil
	})
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Set("id", task.UserId)
		c.Set("token_id", 1)
		c.Params = gin.Params{{Key: "task_id", Value: task.TaskID}}
		c.Request = httptest.NewRequest(method, "/v1/videos/"+task.TaskID+"/content", nil)
		c.Request.Header.Set("Authorization", "Bearer caller-fixture")
		c.Request.Header.Set("Range", "bytes=0-3")
		c.Request.Header.Set("If-Range", `"fixture-etag"`)
		VideoProxy(c)
		require.Equal(t, http.StatusPartialContent, response.Code, response.Body.String())
		assert.Equal(t, "video/mp4", response.Header().Get("Content-Type"))
		assert.Equal(t, "bytes 0-3/10", response.Header().Get("Content-Range"))
		if method == http.MethodGet {
			assert.Equal(t, "data", response.Body.String())
		} else {
			assert.Empty(t, response.Body.String())
		}
	}
	assert.Equal(t, []string{http.MethodGet, http.MethodHead}, methods)
}
