package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaskLogDTOSeparatesUserAdminAndRootDetails(t *testing.T) {
	task := &model.Task{
		TaskID:     "task_public",
		Platform:   "ailingg-video",
		ChannelId:  3,
		Status:     model.TaskStatusFailure,
		Progress:   "60%",
		FailReason: "Generation was rejected",
		Properties: model.Properties{
			Input:             "Original prompt",
			OriginModelName:   "requested-model",
			UpstreamModelName: "mapped-model",
		},
		Data: []byte(`{"provider":"ailingg-video"}`),
		PrivateData: model.TaskPrivateData{
			Key:            "channel-secret-canary",
			UpstreamTaskID: "upstream-private",
			ResultURL:      "https://private-upstream.invalid/result.mp4",
			NodeName:       "node-a",
			Execution: &model.TaskExecutionSnapshot{
				RequestID:   "request-public",
				RequestPath: "/v1/documents",
				TaskPlugin: &model.TaskPluginSnapshot{
					Key:     "ailingg-video",
					Name:    "慧心AI视频",
					Version: "1.2.3",
					Author: &model.TaskPluginAuthorSnapshot{
						Name: "Community Author",
						URL:  "https://plugins.example/author",
					},
					APIVersion: 1,
					Generation: 42,
				},
			},
		},
	}

	userView := tasksToDto([]*model.Task{task}, false, common.RoleCommonUser)[0]
	userJSON, err := common.Marshal(userView)
	require.NoError(t, err)
	var userBody map[string]any
	require.NoError(t, common.Unmarshal(userJSON, &userBody))
	for _, field := range []string{"platform", "channel_id", "admin_info", "root_info", "result_url"} {
		assert.NotContains(t, userBody, field)
	}
	assert.Contains(t, userBody, "data")
	assert.Nil(t, userBody["data"])
	assert.NotContains(t, string(userJSON), `"upstream_model_name"`)
	assert.NotContains(t, string(userJSON), "ailingg-video")
	assert.NotContains(t, string(userJSON), "慧心AI视频")
	assert.Equal(t, task.TaskID, userBody["task_id"])
	assert.Equal(t, string(task.Status), userBody["status"])
	assert.Equal(t, task.Progress, userBody["progress"])
	assert.Equal(t, task.FailReason, userBody["fail_reason"])
	assert.Equal(t, map[string]any{"input": "Original prompt", "origin_model_name": "requested-model"}, userBody["properties"])
	assert.Equal(t, "mapped-model", task.Properties.UpstreamModelName)

	adminView := tasksToDto([]*model.Task{task}, false, common.RoleAdminUser)[0]
	require.NotNil(t, adminView.AdminInfo)
	require.NotNil(t, adminView.AdminInfo.TaskPlugin)
	assert.Equal(t, "ailingg-video", adminView.AdminInfo.TaskPlugin.Key)
	assert.Equal(t, "慧心AI视频", adminView.AdminInfo.TaskPlugin.Name)
	assert.Equal(t, "1.2.3", adminView.AdminInfo.TaskPlugin.Version)
	require.NotNil(t, adminView.AdminInfo.TaskPlugin.Author)
	assert.Equal(t, "Community Author", adminView.AdminInfo.TaskPlugin.Author.Name)
	assert.Equal(t, "https://plugins.example/author", adminView.AdminInfo.TaskPlugin.Author.URL)
	assert.Equal(t, "request-public", adminView.AdminInfo.RequestID)
	assert.Equal(t, "/v1/documents", adminView.AdminInfo.RequestPath)
	assert.Nil(t, adminView.RootInfo)

	rootView := tasksToDto([]*model.Task{task}, false, common.RoleRootUser)[0]
	require.NotNil(t, rootView.AdminInfo)
	require.NotNil(t, rootView.RootInfo)
	require.NotNil(t, rootView.RootInfo.TaskPlugin)
	assert.Equal(t, 1, rootView.RootInfo.TaskPlugin.APIVersion)
	assert.Equal(t, uint64(42), rootView.RootInfo.TaskPlugin.Generation)
	assert.Equal(t, "upstream-private", rootView.RootInfo.UpstreamTaskID)
	assert.Equal(t, "node-a", rootView.RootInfo.NodeName)

	adminJSON, err := common.Marshal(adminView)
	require.NoError(t, err)
	assert.Contains(t, string(adminJSON), `"platform":"ailingg-video"`)
	assert.Contains(t, string(adminJSON), `"channel_id":3`)
	assert.Contains(t, string(adminJSON), `"upstream_model_name":"mapped-model"`)
	assert.Contains(t, string(adminJSON), `"admin_info"`)
	assert.NotContains(t, string(adminJSON), "channel-secret-canary")
	assert.NotContains(t, string(adminJSON), "upstream-private")

	rootJSON, err := common.Marshal(rootView)
	require.NoError(t, err)
	assert.Contains(t, string(rootJSON), `"platform":"ailingg-video"`)
	assert.Contains(t, string(rootJSON), `"channel_id":3`)
	assert.Contains(t, string(rootJSON), `"upstream_model_name":"mapped-model"`)
	assert.Contains(t, string(rootJSON), `"root_info"`)
	assert.NotContains(t, string(rootJSON), "channel-secret-canary")
	assert.Contains(t, string(rootJSON), "upstream-private")
}

func TestTaskLogDTOMarksOnlySuccessfulSunoTasksForLegacyAudioPreview(t *testing.T) {
	for _, status := range []model.TaskStatus{model.TaskStatusSuccess, model.TaskStatusFailure} {
		t.Run(string(status), func(t *testing.T) {
			task := &model.Task{TaskID: "task_legacy_audio", Platform: constant.TaskPlatformSuno, Status: status}
			view := tasksToDto([]*model.Task{task}, false, common.RoleCommonUser)[0]
			encoded, err := common.Marshal(view)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), `"platform"`)
			assert.NotContains(t, string(encoded), `"legacy_video_available"`)
			if status == model.TaskStatusSuccess {
				assert.Contains(t, string(encoded), `"legacy_audio_available":true`)
			} else {
				assert.NotContains(t, string(encoded), `"legacy_audio_available"`)
			}
		})
	}
}

func TestGetUserTaskIgnoresPlatformFilter(t *testing.T) {
	task := setupGenericTaskTest(t)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Set("id", task.UserId)
	c.Set("role", common.RoleCommonUser)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/task/self?task_id="+task.TaskID+"&platform=ailingg-video", nil)

	GetUserTask(c)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Total int              `json:"total"`
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, 1, response.Data.Total)
	require.Len(t, response.Data.Items, 1)
	assert.Equal(t, task.TaskID, response.Data.Items[0]["task_id"])
	assert.NotContains(t, response.Data.Items[0], "platform")
}

func TestTaskLogDTODoesNotInventHistoricalPluginProvenance(t *testing.T) {
	task := &model.Task{
		TaskID:   "task_without_snapshot",
		Platform: "document-parser",
	}

	adminView := tasksToDto([]*model.Task{task}, false, common.RoleAdminUser)[0]

	assert.Nil(t, adminView.AdminInfo)
	assert.Nil(t, adminView.RootInfo)
}

func TestTaskLogDTOReplacesLegacyVideoURLWithAvailabilityFlag(t *testing.T) {
	task := &model.Task{
		TaskID:     "task_legacy_video",
		Platform:   "jimeng",
		Action:     constant.TaskActionTextToVideo,
		Status:     model.TaskStatusSuccess,
		FailReason: "https://private-upstream.invalid/video.mp4?signature=secret",
	}

	view := tasksToDto([]*model.Task{task}, false, common.RoleCommonUser)[0]
	assert.True(t, view.LegacyVideoAvailable)
	assert.Empty(t, view.ResultURL)
	assert.Empty(t, view.FailReason)
	encoded, err := common.Marshal(view)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "private-upstream.invalid")
	assert.NotContains(t, string(encoded), "result_url")
	assert.Contains(t, string(encoded), "legacy_video_available")
}

func TestTaskLogDTOKeepsFailureReasonAndDoesNotMarkPluginTaskLegacy(t *testing.T) {
	failed := &model.Task{
		TaskID:     "task_failed",
		Platform:   "jimeng",
		Action:     constant.TaskActionTextToVideo,
		Status:     model.TaskStatusFailure,
		FailReason: "provider rejected the request",
	}
	failedView := tasksToDto([]*model.Task{failed}, false, common.RoleCommonUser)[0]
	assert.Equal(t, "provider rejected the request", failedView.FailReason)
	assert.False(t, failedView.LegacyVideoAvailable)

	pluginTask := &model.Task{
		TaskID:     "task_plugin_video",
		Platform:   "community-video",
		Action:     constant.TaskActionTextToVideo,
		Status:     model.TaskStatusSuccess,
		FailReason: "https://stale-upstream.invalid/plugin-video.mp4",
		PrivateData: model.TaskPrivateData{
			ResultURL: "https://private-upstream.invalid/plugin-video.mp4",
			Execution: &model.TaskExecutionSnapshot{
				TaskPlugin: &model.TaskPluginSnapshot{Key: "community-video"},
			},
		},
	}
	pluginView := tasksToDto([]*model.Task{pluginTask}, false, common.RoleCommonUser)[0]
	assert.False(t, pluginView.LegacyVideoAvailable)
	assert.Empty(t, pluginView.ResultURL)
	assert.Empty(t, pluginView.FailReason)
}

func TestTaskLogDTOEnrichesGenericFailureAndStripsURLs(t *testing.T) {
	task := &model.Task{
		TaskID:     "task_failed_generic_reason",
		Platform:   "zhiyingai-video",
		Action:     constant.TaskActionTextToVideo,
		Status:     model.TaskStatusFailure,
		FailReason: "Upstream video generation failed",
		Data:       []byte(`{"status":"failed","error":{"code":"output_policy_rejected","message":"生成结果未通过内容审核 https://internal.example.com/detail?x=1，请调整提示词后重试"}}`),
	}
	view := tasksToDto([]*model.Task{task}, false, common.RoleCommonUser)[0]
	assert.Equal(t, "生成结果未通过内容审核，请调整提示词后重试", view.FailReason)
	assert.NotContains(t, view.FailReason, "https://")
	assert.NotContains(t, view.FailReason, "internal.example.com")
}

func TestTaskLogDTOExposesNeedsReviewToAdminsAndBackfillsLegacyReason(t *testing.T) {
	legacyTask := &model.Task{
		TaskID:   "task_legacy_needs_review",
		Platform: "manju",
		Status:   model.TaskStatusNotStart,
		Progress: "0%",
		Quota:    500000,
		PrivateData: model.TaskPrivateData{
			Submission: &model.TaskSubmissionState{
				Status:    model.TaskSubmissionNeedsReview,
				LastError: "request_cancelled: context canceled",
			},
		},
	}

	userView := tasksToDto([]*model.Task{legacyTask}, false, common.RoleCommonUser)[0]
	assert.Nil(t, userView.AdminInfo)
	assert.Contains(t, userView.FailReason, "request_cancelled: context canceled")

	adminView := tasksToDto([]*model.Task{legacyTask}, false, common.RoleAdminUser)[0]
	require.NotNil(t, adminView.AdminInfo)
	assert.Equal(t, model.TaskSubmissionNeedsReview, adminView.AdminInfo.SubmissionStatus)
	assert.Contains(t, adminView.FailReason, "Submission outcome unknown (pending review)")
}
