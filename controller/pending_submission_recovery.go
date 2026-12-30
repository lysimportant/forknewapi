package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	relaychannel "github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const pendingSubmissionRecoveryInterval = time.Minute

// pendingSubmissionInFlightGrace protects live submissions from the recovery
// loop. A submission row stays "pending" until the provider response is
// finalized, and a provider may legitimately take tens of seconds to accept a
// task. Replaying the persisted body while the original request is still in
// flight creates a duplicate upstream task and a duplicate charge, so only
// submissions that have been pending longer than this grace period are
// treated as crash leftovers.
const pendingSubmissionInFlightGrace = 5 * time.Minute

// StartPendingTaskRecovery continuously repairs the crash window between a
// provider accepting a task and the normal task row being finalized.
func StartPendingTaskRecovery(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		RecoverPendingTaskSubmissions(ctx)
		ticker := time.NewTicker(pendingSubmissionRecoveryInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				RecoverPendingTaskSubmissions(ctx)
			}
		}
	}()
}

// RecoverPendingTaskSubmissions claims and replays at most one bounded batch.
// Recovery refunds explicit rejections and HTTP 524 without acceptance or
// charging signals. Ambiguous outcomes remain available for review.
func RecoverPendingTaskSubmissions(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	tasks, err := model.GetPendingSubmissionTasks(100)
	if err != nil {
		logger.LogError(ctx, "query pending task submissions failed: "+err.Error())
		return
	}
	for _, task := range tasks {
		if ctx.Err() != nil {
			return
		}
		submission := task.PrivateData.Submission
		if submission == nil || submission.UpdatedAt >= time.Now().Add(-pendingSubmissionInFlightGrace).UnixMilli() {
			continue
		}
		body, spooled, openErr := service.OpenVideoSubmissionFile(task.TaskID, submission)
		if errors.Is(openErr, service.ErrVideoSubmissionBusy) {
			// The original sender or another recovery worker still owns it.
			continue
		}
		claimed, ok, claimErr := claimPendingSubmission(task.ID)
		if body != nil && (claimErr != nil || !ok) {
			body.Release()
		}
		if claimErr != nil {
			logger.LogError(ctx, fmt.Sprintf("claim pending task submission %d failed: %v", task.ID, claimErr))
			continue
		}
		if !ok {
			continue
		}
		recoverPendingTaskSubmission(ctx, claimed, body, spooled, openErr)
	}
	service.CleanupTerminalVideoSubmissions(ctx)
}

func claimPendingSubmission(id int64) (*model.Task, bool, error) {
	if model.DB == nil {
		return nil, false, nil
	}
	var claimed *model.Task
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		var task model.Task
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, id).Error; err != nil {
			return err
		}
		submission := task.PrivateData.Submission
		if submission == nil {
			return nil
		}
		now := time.Now().UnixMilli()
		recoverAfter := now - pendingSubmissionInFlightGrace.Milliseconds()
		if submission.Status == model.TaskSubmissionRecovering && submission.UpdatedAt >= recoverAfter {
			return nil
		}
		if submission.Status == model.TaskSubmissionPending && submission.UpdatedAt > recoverAfter {
			// The original request may still be in flight; only replay a
			// pending submission once no live request can own it any more.
			return nil
		}
		if submission.Status != model.TaskSubmissionPending && submission.Status != model.TaskSubmissionRecovering {
			return nil
		}
		if task.Status == model.TaskStatusSuccess || (task.CanvasCancelReason != "" && task.Status == model.TaskStatusFailure) {
			return nil
		}
		submission.Status = model.TaskSubmissionRecovering
		submission.UpdatedAt = now
		if err := tx.Save(&task).Error; err != nil {
			return err
		}
		claimed = &task
		return nil
	})
	return claimed, claimed != nil, err
}

func recoverPendingTaskSubmission(ctx context.Context, task *model.Task, video *service.VideoSubmissionFile, spooled bool, videoErr error) {
	if video != nil {
		defer video.Release()
	}
	if task == nil || task.PrivateData.Submission == nil {
		return
	}
	submission := task.PrivateData.Submission
	var body io.Reader = bytes.NewReader(submission.Body)
	if spooled {
		if videoErr != nil || video == nil || !video.MatchesSnapshot(submission) {
			markSubmissionNeedsReview(ctx, task, "video submission body missing or inconsistent during recovery")
			return
		}
		body = video
	} else if len(submission.Body) == 0 && (submission.NoRetry || strings.HasPrefix(submission.Headers["Content-Type"], "multipart/form-data")) {
		markSubmissionNeedsReview(ctx, task, "submission body missing during recovery")
		return
	}
	adaptor := relay.GetTaskAdaptorByPluginKey(submission.PluginKey)
	if adaptor == nil {
		markSubmissionNeedsReview(ctx, task, "task plugin unavailable during recovery")
		return
	}
	channelModel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil || channelModel == nil {
		markSubmissionNeedsReview(ctx, task, "task channel unavailable during recovery")
		return
	}
	recoverable, ok := adaptor.(relaychannel.TaskSubmissionRecoveryAdaptor)
	if !ok {
		markSubmissionNeedsReview(ctx, task, "task plugin does not support submission recovery")
		return
	}
	baseURL := channelModel.GetBaseURL()
	if baseURL == "" {
		baseURL = constant.GetChannelBaseURL(channelModel.Type)
	}
	info := &relaycommon.RelayInfo{
		UserId:          task.UserId,
		UsingGroup:      task.Group,
		OriginModelName: task.Properties.OriginModelName,
		BillingSource:   task.PrivateData.BillingSource,
		SubscriptionId:  task.PrivateData.SubscriptionId,
		TokenId:         task.PrivateData.TokenId,
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{Action: task.Action, PublicTaskID: task.TaskID},
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:          channelModel.Type,
			ChannelId:            channelModel.Id,
			UpstreamModelName:    task.Properties.UpstreamModelName,
			ChannelBaseUrl:       baseURL,
			ApiKey:               channelModel.Key,
			ChannelSetting:       channelModel.GetSetting(),
			ChannelOtherSettings: channelModel.GetOtherSettings(),
			ParamOverride:        channelModel.GetParamOverride(),
			HeadersOverride:      channelModel.GetHeaderOverride(),
		},
	}
	if task.PrivateData.Execution != nil {
		info.RequestId = task.PrivateData.Execution.RequestID
		info.RequestURLPath = task.PrivateData.Execution.RequestPath
	}
	if bc := task.PrivateData.BillingContext; bc != nil {
		info.PriceData.ModelPrice = bc.ModelPrice
		info.PriceData.ModelRatio = bc.ModelRatio
		info.PriceData.GroupRatioInfo.GroupRatio = bc.GroupRatio
		info.PriceData.ReplaceOtherRatios(bc.OtherRatios)
		info.TieredBillingSnapshot = bc.TieredSnapshot
	}
	snapshot := &relaychannel.TaskSubmissionSnapshot{
		PluginKey: submission.PluginKey, PluginVersion: submission.PluginVersion,
		URL: submission.URL, Method: submission.Method, Headers: submission.Headers,
		ResponseType: submission.ResponseType, NoRetry: submission.NoRetry,
		Context: submission.Context,
	}
	if err := recoverable.RestoreSubmissionSnapshot(snapshot); err != nil {
		markSubmissionNeedsReview(ctx, task, "restore task submission descriptor failed: "+err.Error())
		return
	}
	requestPath := info.RequestURLPath
	if requestPath == "" {
		requestPath = "/v1/videos"
	}
	recoveryCtx := newTaskRecoveryContext(ctx, submission.Method, requestPath)
	resp, err := recoverable.DoRequest(recoveryCtx, info, body)
	if err != nil {
		markSubmissionNeedsReview(ctx, task, "recovery request outcome unknown: "+err.Error())
		return
	}
	if resp == nil {
		markSubmissionNeedsReview(ctx, task, "recovery returned no response")
		return
	}
	if isAutoRefundableSubmissionErrorStatus(resp.StatusCode) {
		handleRecoveredSubmissionTimeout(ctx, task, resp)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		if isDefinitiveTaskSubmissionRejection(task, &taskdto.TaskError{StatusCode: resp.StatusCode}) {
			markSubmissionRejected(ctx, task, fmt.Sprintf("provider rejected recovered submission (HTTP %d)", resp.StatusCode))
			return
		}
		markSubmissionNeedsReview(ctx, task, fmt.Sprintf("recovery response may be ambiguous (HTTP %d)", resp.StatusCode))
		return
	}
	parsed, taskErr := recoverable.ParseResponse(recoveryCtx, resp, info)
	if taskErr != nil || parsed == nil || strings.TrimSpace(parsed.UpstreamTaskID) == "" {
		reason := "recovery response could not be parsed"
		if taskErr != nil {
			reason += ": " + taskErr.Message
		}
		markSubmissionNeedsReview(ctx, task, reason)
		return
	}
	finishRecoveredTask(ctx, task, parsed)
}

func handleRecoveredSubmissionTimeout(ctx context.Context, task *model.Task, resp *http.Response) {
	if resp == nil || !isAutoRefundableSubmissionErrorStatus(resp.StatusCode) {
		return
	}
	if resp.Body != nil {
		defer resp.Body.Close()
	}
	if task == nil {
		return
	}
	var body string
	canRefund := false
	if resp.Body != nil {
		payload, err := io.ReadAll(io.LimitReader(resp.Body, jsplugin.MaxRejectedBodyBytes+1))
		if err == nil && len(payload) <= jsplugin.MaxRejectedBodyBytes && resp.ContentLength <= int64(len(payload)) {
			body = string(payload)
			canRefund = canRefundSubmissionTimeout(nil, body)
		}
	}

	reason := submissionErrorReason(resp.StatusCode, body, body)
	claimed := *task
	reserved, updated := claimSubmissionTimeout(ctx, &claimed, model.TaskSubmissionRecovering, reason, canRefund)
	if !updated {
		return
	}
	fundingRefunded, err := service.SettleRecoveredSubmissionTimeout(ctx, &claimed, reserved, reason)
	if err == nil {
		return
	}
	reviewReason := "refund failed after " + reason
	if fundingRefunded {
		reserved = 0
		reviewReason = "token refund could not be confirmed after " + reason
	}
	markSubmissionTimeoutRefundFailed(ctx, &claimed, reserved, reviewReason)
}

func newTaskRecoveryContext(parent context.Context, method, path string) *gin.Context {
	if method == "" {
		method = http.MethodPost
	}
	if path == "" {
		path = "/v1/videos"
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(strings.ToUpper(method), path, nil).WithContext(parent)
	return c
}

func finishRecoveredTask(ctx context.Context, task *model.Task, result *relaychannel.TaskSubmitResponse) {
	oldStatus := task.Status
	task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
	task.Data = result.TaskData
	if len(result.PluginState) > 0 {
		task.PrivateData.PluginState = result.PluginState
	}
	if result.Immediate != nil {
		task.Status = model.TaskStatus(result.Immediate.Status)
		task.Progress = result.Immediate.Progress
		if result.Immediate.Status == model.TaskStatusFailure {
			task.Status = model.TaskStatusFailure
			task.FailReason = result.Immediate.Reason
			task.Progress = "100%"
		}
		if result.Immediate.Status == model.TaskStatusSuccess || result.Immediate.Status == model.TaskStatusFailure {
			task.FinishTime = time.Now().Unix()
		}
	}
	if task.PrivateData.Submission != nil {
		task.PrivateData.Submission.Status = model.TaskSubmissionCompleted
		task.PrivateData.Submission.LastError = ""
		task.PrivateData.Submission.UpdatedAt = time.Now().UnixMilli()
		task.PrivateData.Submission.Body = nil
		task.PrivateData.Submission.Headers = nil
		task.PrivateData.Submission.Context = nil
	}
	if won, err := task.UpdateWithStatus(oldStatus); err != nil || !won {
		if err != nil {
			logger.LogError(ctx, "persist recovered task failed: "+err.Error())
		}
		return
	}
	if task.Status == model.TaskStatusFailure {
		service.RefundTaskQuota(ctx, task, task.FailReason)
	}
	logger.LogInfo(ctx, fmt.Sprintf("recovered task submission task=%s upstream=%s", task.TaskID, result.UpstreamTaskID))
}

func markSubmissionNeedsReview(ctx context.Context, task *model.Task, reason string) {
	if task == nil || task.PrivateData.Submission == nil {
		return
	}
	oldStatus := task.Status
	task.Status = model.TaskStatusFailure
	task.Progress = "100%"
	if task.FinishTime == 0 {
		task.FinishTime = time.Now().Unix()
	}
	task.FailReason = formatNeedsReviewFailReason(reason)
	task.PrivateData.Submission.Status = model.TaskSubmissionNeedsReview
	task.PrivateData.Submission.LastError = reason
	task.PrivateData.Submission.UpdatedAt = time.Now().UnixMilli()
	if won, err := task.UpdateWithStatus(oldStatus); err != nil {
		logger.LogError(ctx, "persist needs_review task submission failed: "+err.Error())
	} else if !won {
		logger.LogWarn(ctx, "skip needs_review recovery update for already transitioned task: "+task.TaskID)
	}
}

func markSubmissionRejected(ctx context.Context, task *model.Task, reason string) {
	if task == nil || task.PrivateData.Submission == nil {
		return
	}
	oldStatus := task.Status
	task.Status = model.TaskStatusFailure
	task.Progress = "100%"
	task.FailReason = reason
	task.FinishTime = time.Now().Unix()
	task.PrivateData.Submission.Status = model.TaskSubmissionFailed
	task.PrivateData.Submission.LastError = reason
	task.PrivateData.Submission.UpdatedAt = time.Now().UnixMilli()
	if won, err := task.UpdateWithStatus(oldStatus); err != nil || !won {
		if err != nil {
			logger.LogError(ctx, "persist rejected task submission failed: "+err.Error())
		}
		return
	}
	service.RefundTaskQuota(ctx, task, reason)
}
