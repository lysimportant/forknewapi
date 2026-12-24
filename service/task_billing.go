package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LogTaskConsumption 记录任务消费日志和统计信息（仅记录，不涉及实际扣费）。
// 实际扣费已由 BillingSession（PreConsumeBilling + SettleBilling）完成。
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo, task *model.Task) {
	tokenName := c.GetString("token_name")
	logContent := []*common.Message{common.NewMessage("Action {{action}}", map[string]any{"action": info.Action})}
	// 支持任务仅按次计费
	if common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		logContent = append(logContent, common.NewMessage("Billed per request"))
	} else {
		var contents []string
		if otherRatios := info.PriceData.OtherRatios(); len(otherRatios) > 0 {
			for key, ra := range otherRatios {
				if 1.0 != ra {
					contents = append(contents, fmt.Sprintf("%s: %.2f", key, ra))
				}
			}
		}
		if snap := info.TieredBillingSnapshot; snap != nil {
			for key, value := range snap.UsageFacts {
				contents = append(contents, fmt.Sprintf("%s: %v", key, value))
			}
		}
		if len(contents) > 0 {
			logContent = append(logContent, common.NewMessage("Billing parameters: {{params}}", map[string]any{"params": strings.Join(contents, ", ")}))
		}
	}
	other := model.NewLogOther()
	other.SetPublic("is_task", true)
	other.SetPublic("request_path", c.Request.URL.Path)
	if taskDeliveredInline(c, task) {
		other.SetPublic("task_sync", true)
	}
	other.SetPublic("model_price", info.PriceData.ModelPrice)
	if info.PriceData.ModelRatio > 0 {
		other.SetPublic("model_ratio", info.PriceData.ModelRatio)
	}
	other.SetPublic("group_ratio", info.PriceData.GroupRatioInfo.GroupRatio)
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other.SetPublic("user_group_ratio", info.PriceData.GroupRatioInfo.GroupSpecialRatio)
	}
	if info.IsModelMapped {
		other.SetPublic("is_model_mapped", true)
		other.SetPublic("upstream_model_name", info.UpstreamModelName)
	}
	if snap := info.TieredBillingSnapshot; snap != nil {
		other.SetPublic("billing_mode", "tiered_expr")
		other.SetPublic("expr_b64", base64.StdEncoding.EncodeToString([]byte(snap.ExprString)))
		other.SetPublic("matched_tier", snap.EstimatedTier)
		if len(snap.UsageFacts) > 0 {
			other.SetPublic("usage_facts", snap.UsageFacts)
		}
		setTaskImageCount(other, snap.UsageFacts["image_count"])
	} else {
		setTaskImageCount(other, info.PriceData.OtherRatios()["image_count"])
	}
	appendTaskLogInfo(task, other)
	attachQuotaSaturation(c, info, other)
	if len(info.RequestPluginSteps) > 0 {
		other.SetAdmin("request_plugins", info.RequestPluginSteps)
	}
	appendRequestPluginRecord(info, other)
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId: info.ChannelId,
		ModelName: info.OriginModelName,
		TokenName: tokenName,
		Quota:     info.PriceData.Quota,
		Content:   logContent,
		TokenId:   info.TokenId,
		Group:     info.UsingGroup,
		Other:     other,
	})
	model.UpdateUserUsedQuotaAndRequestCount(info.UserId, info.PriceData.Quota)
	model.UpdateChannelUsedQuota(info.ChannelId, info.PriceData.Quota)
}

// ---------------------------------------------------------------------------
// 异步任务计费辅助函数
// ---------------------------------------------------------------------------

// resolveTokenKey 通过 TokenId 运行时获取令牌 Key（用于 Redis 缓存操作）。
// 如果令牌已被删除或查询失败，返回空字符串。
func resolveTokenKey(ctx context.Context, tokenId int, taskID string) string {
	token, err := model.GetTokenById(tokenId)
	if err != nil {
		logger.LogWarn(ctx, common.LogText("failed to get token key (tokenId=%d, task=%s): %s", tokenId, taskID, err.Error()))
		return ""
	}
	return token.Key
}

// taskIsSubscription 判断任务是否通过订阅计费。
func taskIsSubscription(task *model.Task) bool {
	return task.PrivateData.BillingSource == BillingSourceSubscription && task.PrivateData.SubscriptionId > 0
}

// taskAdjustFunding 调整任务的资金来源（钱包或订阅），delta > 0 表示扣费，delta < 0 表示退还。
func taskAdjustFunding(task *model.Task, delta int) error {
	if taskIsSubscription(task) {
		return model.PostConsumeUserSubscriptionDelta(task.PrivateData.SubscriptionId, int64(delta))
	}
	if delta > 0 {
		return model.DecreaseUserQuota(task.UserId, delta, false)
	}
	return model.RefundUserQuota(task.UserId, -delta)
}

// taskAdjustTokenQuota 调整任务的令牌额度，delta > 0 表示扣费，delta < 0 表示退还。
// 需要通过 resolveTokenKey 运行时获取 key（不从 PrivateData 中读取），失败返回错误供回执判定。
func taskAdjustTokenQuota(ctx context.Context, task *model.Task, delta int) error {
	if task.PrivateData.TokenId <= 0 || delta == 0 {
		return nil
	}
	tokenKey := resolveTokenKey(ctx, task.PrivateData.TokenId, task.TaskID)
	if tokenKey == "" {
		return fmt.Errorf("task token is unavailable")
	}
	var err error
	if delta > 0 {
		err = model.DecreaseTokenQuota(task.PrivateData.TokenId, tokenKey, delta)
	} else {
		err = model.IncreaseTokenQuota(task.PrivateData.TokenId, tokenKey, -delta)
	}
	if err != nil {
		logger.LogWarn(ctx, common.LogText("failed to adjust token quota (delta=%d, task=%s): %s", delta, task.TaskID, err.Error()))
	}
	return err
}

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) *model.LogOther {
	other := model.NewLogOther()
	// 前端列表按 is_task 选择任务档位渲染分支,缺失会把差额/退款日志误判成普通 relay 动态计费
	other.SetPublic("is_task", true)
	if bc := task.PrivateData.BillingContext; bc != nil {
		other.SetPublic("model_price", bc.ModelPrice)
		if bc.ModelRatio > 0 {
			other.SetPublic("model_ratio", bc.ModelRatio)
		}
		other.SetPublic("group_ratio", bc.GroupRatio)
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for k, v := range priceData.OtherRatios() {
				if !other.SetPublic(k, v) {
					common.SysError(common.LogText("task billing other ratio key rejected: %s", k))
				}
			}
		}
		if snap := bc.TieredSnapshot; snap != nil {
			other.SetPublic("billing_mode", "tiered_expr")
			other.SetPublic("expr_b64", base64.StdEncoding.EncodeToString([]byte(snap.ExprString)))
			other.SetPublic("matched_tier", snap.EstimatedTier)
			if len(snap.UsageFacts) > 0 {
				other.SetPublic("usage_facts", snap.UsageFacts)
			}
			setTaskImageCount(other, snap.UsageFacts["image_count"])
		} else if priceData := taskBillingContextPriceData(bc); priceData != nil {
			setTaskImageCount(other, priceData.OtherRatios()["image_count"])
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other.SetPublic("is_model_mapped", true)
		other.SetPublic("upstream_model_name", props.UpstreamModelName)
	}
	appendTaskLogInfo(task, other)
	return other
}

// setTaskImageCount publishes the billed image quantity of an image task as
// other.image_count, the same field the HTTP image relay writes, so the log
// detail shows one "billable image count" regardless of the serving path. The
// value is a host-validated count fact (at most dto.MaxImageN), never a quota.
func setTaskImageCount(other *model.LogOther, value any) {
	count, ok := value.(float64)
	if !ok || count < 0 || count > float64(dto.MaxImageN) {
		return
	}
	other.SetPublic("image_count", common.QuotaRound(count))
}

// taskDeliveredInline reports whether the submitting HTTP request itself
// returns the task deliverable: the upstream completed immediately, or the
// request came through the synchronous OpenAI Images protocol, where the host
// waits for an asynchronous upstream task before answering. The usage log
// presents such requests as synchronous instead of as asynchronous jobs.
func taskDeliveredInline(c *gin.Context, task *model.Task) bool {
	if task != nil && (task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure) {
		return true
	}
	pinnedValue, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint)
	if !exists {
		return false
	}
	pinned, ok := pinnedValue.(jsplugin.PinnedEndpoint)
	return ok && pinned.Protocol == jsplugin.ProtocolOpenAIImage
}

func appendTaskLogInfo(task *model.Task, other *model.LogOther) {
	if task == nil || other == nil {
		return
	}
	if task.TaskID != "" {
		other.SetPublic("task_id", task.TaskID)
	}
	if task.PrivateData.ResultDiscarded {
		// The result was delivered inline and the upstream snapshot was not
		// persisted, so no artifact can be retrieved for this task.
		other.SetPublic("result_discarded", true)
	}
	if media := extractTaskGeneratedMedia(task); len(media) > 0 {
		other.SetPublic("generated_media", media)
	}
	if task.PrivateData.Execution != nil {
		AppendTaskPluginAuditInfo(other, task.PrivateData.Execution.TaskPlugin)
	}
	if task.PrivateData.UpstreamTaskID == "" && task.PrivateData.NodeName == "" {
		return
	}
	if task.PrivateData.UpstreamTaskID != "" {
		other.SetRoot("upstream_task_id", task.PrivateData.UpstreamTaskID)
	}
	if task.PrivateData.NodeName != "" {
		other.SetRoot("node_name", task.PrivateData.NodeName)
	}
}

const (
	maxTaskLogGeneratedMediaItems = 24
	maxTaskLogGeneratedMediaURL   = 2048
)

func isAuthGatedVideoProxyURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	path := strings.ToLower(parsed.Path)
	const prefix = "/v1/videos/"
	idx := strings.Index(path, prefix)
	if idx < 0 {
		return false
	}
	rest := path[idx+len(prefix):]
	taskSeg, ok := strings.CutSuffix(rest, "/content")
	return ok && taskSeg != "" && !strings.Contains(taskSeg, "/")
}

// ExtractGeneratedMediaFromJSON 从 JSON 响应或任务快照中提取可公开预览的媒体直链（图片/视频/音频），
// 仅保留合法且无需 Bearer 鉴权即可预览的 http(s) URL。
func ExtractGeneratedMediaFromJSON(raw []byte, defaultType string) []relaycommon.GeneratedMediaItem {
	if len(raw) == 0 {
		return nil
	}
	var payload map[string]any
	if err := common.Unmarshal(raw, &payload); err != nil || payload == nil {
		return nil
	}
	items := make([]relaycommon.GeneratedMediaItem, 0, 5)
	seen := make(map[string]struct{}, 5)
	add := newGeneratedMediaCollector(defaultType, &items, seen)
	collectGeneratedMediaFromMap(payload, defaultType, add)
	return items
}

func newGeneratedMediaCollector(defaultType string, items *[]relaycommon.GeneratedMediaItem, seen map[string]struct{}) func(rawURL, mediaType string) {
	return func(rawURL, mediaType string) {
		if len(*items) >= maxTaskLogGeneratedMediaItems {
			return
		}
		trimmed := strings.TrimSpace(rawURL)
		if trimmed == "" || len(trimmed) > maxTaskLogGeneratedMediaURL || strings.ContainsAny(trimmed, " \t\r\n") {
			return
		}
		lower := strings.ToLower(trimmed)
		if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
			return
		}
		if isAuthGatedVideoProxyURL(trimmed) {
			return
		}
		if _, dup := seen[trimmed]; dup {
			return
		}
		seen[trimmed] = struct{}{}
		kind := mediaType
		if kind == "" {
			kind = inferTaskMediaTypeFromURL(lower, defaultType)
		}
		*items = append(*items, relaycommon.GeneratedMediaItem{Type: kind, URL: trimmed})
	}
}

// extractTaskGeneratedMedia 从已完成的任务快照中提取可公开预览的媒体直链（图片/视频/音频），
// 仅保留合法的 http(s) URL，避免把 base64 数据写入日志。
func extractTaskGeneratedMedia(task *model.Task) []relaycommon.GeneratedMediaItem {
	if task == nil {
		return nil
	}
	defaultType := inferTaskMediaTypeFromAction(task.Action)
	items := ExtractGeneratedMediaFromJSON(task.Data, defaultType)
	seen := make(map[string]struct{}, len(items)+2)
	for _, item := range items {
		seen[item.URL] = struct{}{}
	}
	add := newGeneratedMediaCollector(defaultType, &items, seen)
	if task.PrivateData.ResultURL != "" {
		add(task.PrivateData.ResultURL, "")
	}
	if len(items) == 0 && task.Status == model.TaskStatusSuccess && task.ResultRetrievable() && task.TaskID != "" && defaultType == "video" {
		if signedURL, err := BuildTaskArtifactContentURL(task.TaskID, "video"); err == nil && signedURL != "" {
			add(signedURL, "video")
		}
	}
	return items
}

// backfillTaskConsumeLogGeneratedMedia 在异步任务完成时将生成媒体链接回写到对应的消费日志中。
func backfillTaskConsumeLogGeneratedMedia(ctx context.Context, task *model.Task) {
	if task == nil || task.Status != model.TaskStatusSuccess || task.PrivateData.Execution == nil {
		return
	}
	requestID := strings.TrimSpace(task.PrivateData.Execution.RequestID)
	if requestID == "" {
		return
	}
	media := extractTaskGeneratedMedia(task)
	if len(media) == 0 {
		return
	}
	if err := model.UpdateConsumeLogGeneratedMedia(task.UserId, requestID, media); err != nil {
		logger.LogWarn(ctx, common.LogText("failed to backfill generated_media on consume log (task=%s): %s", task.TaskID, err.Error()))
	}
}

func collectGeneratedMediaFromMap(payload map[string]any, defaultType string, add func(url, mediaType string)) {
	if dataList, ok := payload["data"].([]any); ok {
		for _, entry := range dataList {
			obj, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			for _, pair := range []struct {
				key  string
				kind string
			}{
				{"url", ""},
				{"image_url", "image"},
				{"imageUrl", "image"},
				{"video_url", "video"},
				{"videoUrl", "video"},
				{"audio_url", "audio"},
				{"audioUrl", "audio"},
			} {
				if val, ok := obj[pair.key].(string); ok {
					add(val, pair.kind)
				}
			}
		}
	}
	for _, pair := range []struct {
		key  string
		kind string
	}{
		{"grid_image_url", "image"},
		{"gridImageUrl", "image"},
		{"image_url", "image"},
		{"imageUrl", "image"},
		{"video_url", "video"},
		{"videoUrl", "video"},
		{"audio_url", "audio"},
		{"audioUrl", "audio"},
		{"url", ""},
	} {
		if val, ok := payload[pair.key].(string); ok {
			add(val, pair.kind)
		}
	}
	for _, nestedKey := range []string{"output", "result", "data"} {
		if nested, ok := payload[nestedKey].(map[string]any); ok {
			collectGeneratedMediaFromMap(nested, defaultType, add)
		}
	}
}

func inferTaskMediaTypeFromAction(action string) string {
	lower := strings.ToLower(strings.TrimSpace(action))
	switch {
	case strings.Contains(lower, "video"):
		return "video"
	case strings.Contains(lower, "audio") || strings.Contains(lower, "music"):
		return "audio"
	default:
		return "image"
	}
}

func inferTaskMediaTypeFromURL(lowerURL, fallback string) string {
	path := lowerURL
	if idx := strings.IndexAny(path, "?#"); idx >= 0 {
		path = path[:idx]
	}
	switch {
	case strings.HasSuffix(path, ".mp4") || strings.HasSuffix(path, ".webm") || strings.HasSuffix(path, ".mov"):
		return "video"
	case strings.HasSuffix(path, ".mp3") || strings.HasSuffix(path, ".wav") || strings.HasSuffix(path, ".ogg") || strings.HasSuffix(path, ".m4a"):
		return "audio"
	case strings.HasSuffix(path, ".png") || strings.HasSuffix(path, ".jpg") || strings.HasSuffix(path, ".jpeg") || strings.HasSuffix(path, ".webp") || strings.HasSuffix(path, ".gif"):
		return "image"
	default:
		if fallback != "" {
			return fallback
		}
		return "image"
	}
}

func taskBillingContextPriceData(bc *model.TaskBillingContext) *types.PriceData {
	if bc == nil || len(bc.OtherRatios) == 0 {
		return nil
	}
	priceData := &types.PriceData{}
	if !priceData.ReplaceOtherRatios(bc.OtherRatios) {
		return nil
	}
	return priceData
}

// taskModelName 从 BillingContext 或 Properties 中获取模型名称。
func taskModelName(task *model.Task) string {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.OriginModelName != "" {
		return bc.OriginModelName
	}
	return task.Properties.OriginModelName
}

// RefundTaskQuota 统一的任务失败退款逻辑。
// 当异步任务失败时，退还资金与令牌额度，并回减用户和渠道用量。
// 返回资金来源是否已成功退还；失败时保留 quota，供显式重试或人工对账。
func RefundTaskQuota(ctx context.Context, task *model.Task, reason string) bool {
	if !beginCanvasTaskReceipt(ctx, task) {
		return false
	}
	quota := task.Quota
	if quota == 0 {
		finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptRefunded, 0, true)
		return true
	}

	// 1. 退还资金来源（钱包或订阅）
	if err := taskAdjustFunding(task, -quota); err != nil {
		finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptRefunded, 0, false)
		logger.LogWarn(ctx, common.LogText("failed to refund the funding source, task %s: %s", task.TaskID, err.Error()))
		return false
	}

	// 2. 退还令牌额度
	tokenErr := taskAdjustTokenQuota(ctx, task, -quota)

	// 3. 回减预扣时累计的用户和渠道用量，请求次数保持不变
	model.UpdateUserUsedQuota(task.UserId, -quota)
	model.UpdateChannelUsedQuota(task.ChannelId, -quota)

	// 4. 记录日志
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("reason", reason)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   model.LogTypeRefund,
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     quota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
	})

	// 5. 资金退款完成后再清除持久化标记。
	// 回写失败必须显式告警，避免漏掉潜在的重复退款风险。
	task.Quota = 0
	updateErr := task.UpdateQuota()
	if updateErr != nil {
		logger.LogError(ctx, common.LogText("refund succeeded but clearing the task quota failed, task %s: %s", task.TaskID, updateErr.Error()))
	}
	finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptRefunded, 0, tokenErr == nil && updateErr == nil)
	return true
}

// RecalculateTaskQuota 通用的异步差额结算。
// actualQuota 是任务完成后的实际应扣额度，与预扣额度 (task.Quota) 做差额结算。
// reason 写入日志内容（例如按 token 重算或 adaptor 调整）。
// clamps 可选：若计算 actualQuota 时发生额度饱和，将其记入日志 admin_info（仅管理员可见）。
func RecalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason *common.Message, clamps ...*common.QuotaClamp) {
	if !beginCanvasTaskReceipt(ctx, task) {
		return
	}
	if actualQuota < 0 {
		finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptSettled, actualQuota, false)
		return
	}
	preConsumedQuota := task.Quota
	quotaDelta := actualQuota - preConsumedQuota

	if quotaDelta == 0 {
		finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptSettled, actualQuota, true)
		logger.LogInfo(ctx, common.LogText("task %s pre-consumed quota matches the actual quota (%s, %s)",
			task.TaskID, logger.LogQuota(actualQuota), reason.Error()))
		return
	}

	logger.LogInfo(ctx, common.LogText("task %s settles the difference: delta=%s (actual %s, pre-consumed %s, %s)",
		task.TaskID,
		logger.LogQuota(quotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(preConsumedQuota),
		reason.Error(),
	))

	// 调整资金来源
	if err := taskAdjustFunding(task, quotaDelta); err != nil {
		finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptSettled, actualQuota, false)
		logger.LogError(ctx, common.LogText("failed to adjust funding for the difference, task %s: %s", task.TaskID, err.Error()))
		return
	}

	// 调整令牌额度
	tokenErr := taskAdjustTokenQuota(ctx, task, quotaDelta)

	task.Quota = actualQuota
	updateErr := task.UpdateQuota()
	if updateErr != nil {
		logger.LogError(ctx, common.LogText("failed to write back the settled task quota, task %s: %s", task.TaskID, updateErr.Error()))
	}
	finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptSettled, actualQuota, tokenErr == nil && updateErr == nil)

	// 提交阶段已经累计过一次请求；结算阶段只调整最终用量。
	model.UpdateUserUsedQuota(task.UserId, quotaDelta)
	model.UpdateChannelUsedQuota(task.ChannelId, quotaDelta)

	var logType int
	var logQuota int
	if quotaDelta > 0 {
		logType = model.LogTypeConsume
		logQuota = quotaDelta
	} else {
		logType = model.LogTypeRefund
		logQuota = -quotaDelta
	}
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("pre_consumed_quota", preConsumedQuota)
	other.SetPublic("actual_quota", actualQuota)
	for _, clamp := range clamps {
		attachQuotaSaturationToOther(other, clamp)
	}
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   logType,
		Content:   []*common.Message{reason},
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     logQuota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
		NodeName:  task.PrivateData.NodeName,
	})
}

// RecalculateTaskQuotaByTokens 根据实际 token 消耗重新计费（异步差额结算）。
// 当任务成功且返回了 totalTokens 时，根据模型倍率和分组倍率重新计算实际扣费额度，
// 与预扣费的差额进行补扣或退还。支持钱包和订阅计费来源。
func RecalculateTaskQuotaByTokens(ctx context.Context, task *model.Task, totalTokens int) bool {
	if totalTokens <= 0 {
		return false
	}

	modelName := taskModelName(task)

	// 获取模型价格和倍率
	modelRatio, hasRatioSetting, _ := ratio_setting.GetModelRatio(modelName)
	// 只有配置了倍率(非固定价格)时才按 token 重新计费
	if !hasRatioSetting || modelRatio <= 0 {
		return false
	}

	// 获取用户和组的倍率信息
	group := task.Group
	if group == "" {
		user, err := model.GetUserById(task.UserId, false)
		if err == nil {
			group = user.Group
		}
	}
	if group == "" {
		return false
	}

	groupRatio := ratio_setting.GetGroupRatio(group)
	userGroupRatio, hasUserGroupRatio := ratio_setting.GetGroupGroupRatio(group, group)

	var finalGroupRatio float64
	if hasUserGroupRatio {
		finalGroupRatio = userGroupRatio
	} else {
		finalGroupRatio = groupRatio
	}

	// 计算 OtherRatios 乘积（视频折扣、时长等）
	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(task.PrivateData.BillingContext); priceData != nil {
		otherMultiplier = priceData.OtherRatioMultiplier()
	}

	// 计算实际应扣费额度: totalTokens * modelRatio * groupRatio * otherMultiplier（饱和转换，防止溢出成负数）
	actualQuota, clamp := common.QuotaFromFloatChecked(float64(totalTokens) * modelRatio * finalGroupRatio * otherMultiplier)

	reason := common.NewMessage("Recalculated from tokens: tokens {{tokens}}, model ratio {{model_ratio}}, group ratio {{group_ratio}}, other multiplier {{other_multiplier}}", map[string]any{
		"tokens":           totalTokens,
		"model_ratio":      fmt.Sprintf("%.2f", modelRatio),
		"group_ratio":      fmt.Sprintf("%.2f", finalGroupRatio),
		"other_multiplier": fmt.Sprintf("%.4f", otherMultiplier),
	})
	RecalculateTaskQuota(ctx, task, actualQuota, reason, clamp)
	return true
}

// EvaluateTaskCompletionUsage evaluates actual facts against the frozen task
// expression. It neither mutates the snapshot nor moves funds: synchronous
// submission and polling have different persistence and settlement barriers.
func EvaluateTaskCompletionUsage(snap *billingexpr.BillingSnapshot, facts map[string]any) (billingexpr.TieredResult, map[string]any, error) {
	if snap == nil {
		return billingexpr.TieredResult{}, nil, fmt.Errorf("task billing snapshot is missing")
	}
	usage := make(map[string]any, len(snap.UsageFacts)+len(facts))
	maps.Copy(usage, snap.UsageFacts)
	maps.Copy(usage, facts)
	result, err := billingexpr.ComputeTieredQuotaWithRequest(snap, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: usage})
	if err == nil && (result.ActualQuotaBeforeGroup < 0 || math.IsNaN(result.ActualQuotaBeforeGroup)) {
		err = fmt.Errorf("task completion expression produced an invalid cost")
	}
	return result, usage, err
}

var (
	ErrNeedsReviewTaskNotFound = errors.New("task not found")
	ErrNeedsReviewTaskInvalid  = errors.New("task is not pending submission review")
)

// RefundNeedsReviewTask performs an explicit, idempotent admin reconciliation
// refund for a task whose upstream submission outcome was marked needs_review.
// The task row is claimed inside a transaction before moving funds so
// concurrent operator clicks can never double-refund.
func RefundNeedsReviewTask(ctx context.Context, taskID string, reason string) (int, error) {
	trimmedID := strings.TrimSpace(taskID)
	if trimmedID == "" {
		return 0, ErrNeedsReviewTaskNotFound
	}
	if model.DB == nil {
		return 0, errors.New("database is unavailable")
	}
	refundReason := SanitizePublicErrorText(reason)
	if refundReason == "" {
		refundReason = "Admin reconciled unconfirmed submission"
	}

	var claimed model.Task
	var refundQuota int
	var prevStatus model.TaskStatus
	var prevProgress string
	var prevFinishTime int64
	var prevFailReason string
	var prevSubStatus string
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		var task model.Task
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("task_id = ?", trimmedID).
			First(&task).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNeedsReviewTaskNotFound
			}
			return err
		}
		sub := task.PrivateData.Submission
		if sub == nil || sub.Status != model.TaskSubmissionNeedsReview {
			return ErrNeedsReviewTaskInvalid
		}
		prevStatus = task.Status
		prevProgress = task.Progress
		prevFinishTime = task.FinishTime
		prevFailReason = task.FailReason
		prevSubStatus = sub.Status
		refundQuota = task.Quota

		now := time.Now().Unix()
		task.Status = model.TaskStatusFailure
		task.Progress = "100%"
		if task.FinishTime == 0 {
			task.FinishTime = now
		}
		if strings.TrimSpace(task.FailReason) == "" && strings.TrimSpace(sub.LastError) != "" {
			task.FailReason = SanitizePublicErrorText(sub.LastError)
		}
		task.Quota = 0
		sub.Status = model.TaskSubmissionFailed
		sub.UpdatedAt = time.Now().UnixMilli()
		sub.Body = nil
		sub.Headers = nil
		sub.Context = nil
		if err := tx.Save(&task).Error; err != nil {
			return err
		}
		claimed = task
		return nil
	})
	if err != nil {
		return 0, err
	}
	if refundQuota <= 0 {
		return 0, nil
	}

	if fundingRefunded, err := refundUnconfirmedTaskFunding(ctx, &claimed, refundQuota, refundReason); !fundingRefunded {
		// Restore claim state so the operator can retry after fixing funding.
		claimed.Status = prevStatus
		claimed.Progress = prevProgress
		claimed.FinishTime = prevFinishTime
		claimed.FailReason = prevFailReason
		claimed.Quota = refundQuota
		if claimed.PrivateData.Submission != nil {
			claimed.PrivateData.Submission.Status = prevSubStatus
		}
		if saveErr := model.DB.Save(&claimed).Error; saveErr != nil {
			logger.LogError(ctx, common.LogText("failed to rollback needs_review refund claim for task %s: %v", claimed.TaskID, saveErr))
		}
		return 0, err
	}

	if common.CanvasBridgeEnabled() && claimed.PrivateData.Execution != nil && claimed.PrivateData.TokenId > 0 {
		requestID := strings.TrimSpace(claimed.PrivateData.Execution.RequestID)
		if requestID != "" {
			nowMs := time.Now().UnixMilli()
			_ = model.DB.Model(&model.CanvasReceipt{}).
				Where("token_id = ? AND user_id = ? AND request_id = ? AND status = ?",
					claimed.PrivateData.TokenId, claimed.UserId, requestID, model.CanvasReceiptPending).
				Updates(map[string]any{
					"status":     model.CanvasReceiptRefunded,
					"quota":      0,
					"settled_at": nowMs,
					"updated_at": nowMs,
				}).Error
		}
	}

	return refundQuota, nil
}

// SettleRecoveredSubmissionTimeout runs after the recovery worker commits its
// submission transition. The caller of a claimed refund supplies the quota
// reserved before the transition cleared it.
func SettleRecoveredSubmissionTimeout(ctx context.Context, task *model.Task, quota int, reason string) (fundingRefunded bool, err error) {
	sub := task.PrivateData.Submission
	if sub != nil && sub.Status == model.TaskSubmissionNeedsReview {
		finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptRefunded, 0, false)
		return false, nil
	}
	if sub == nil || sub.Status != model.TaskSubmissionFailed || task.Quota != 0 || quota < 0 {
		return false, errors.New("recovered submission has no refund claim")
	}
	if quota > 0 {
		fundingRefunded, err = refundUnconfirmedTaskFunding(ctx, task, quota, reason)
	}
	finishCanvasTaskReceipt(ctx, task, model.CanvasReceiptRefunded, 0, err == nil)
	return fundingRefunded, err
}

func refundUnconfirmedTaskFunding(ctx context.Context, task *model.Task, quota int, reason string) (bool, error) {
	if err := taskAdjustFunding(task, -quota); err != nil {
		return false, err
	}
	tokenErr := taskAdjustTokenQuota(ctx, task, -quota)
	// Unconfirmed submissions have reserved funds, but LogTaskConsumption
	// has not recorded user or channel usage to reverse.
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("reason", reason)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   model.LogTypeRefund,
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     quota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
	})
	return true, tokenErr
}
