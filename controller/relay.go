package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	case relayconstant.RelayModeAlphaSearch:
		err = relay.AlphaSearchHelper(c, info)
	case relayconstant.RelayModeToolsSearch, relayconstant.RelayModeToolsFetch:
		err = relay.DeepSeekToolsHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	if strings.Contains(c.Request.URL.Path, "embed") {
		err = relay.GeminiEmbeddingHandler(c, info)
	} else {
		err = relay.GeminiHelper(c, info)
	}
	return err
}

// Relay 按指定协议校验并转发请求、结算渠道用量；Responses 输入错误返回不可重试的 400，请求体超限返回 413。
func Relay(c *gin.Context, relayFormat types.RelayFormat) {

	requestId := c.GetString(common.RequestIdKey)
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError *types.NewAPIError
		ws          *websocket.Conn
	)

	if relayFormat == types.RelayFormatOpenAIRealtime {
		var err error
		ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			helper.WssError(c, ws, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()).ToOpenAIError())
			return
		}
		defer ws.Close()
	}

	var relayInfo *relaycommon.RelayInfo
	var ingressRecord []relaycommon.RequestPluginRecord
	// Registered first so that it runs last: the request plugins' report
	// hooks receive the request once the client has the whole response and
	// the request has settled.
	defer func() {
		requestplugin.Report(c, relayFormat, relayInfo, ingressRecord, newAPIError)
	}()

	defer func() {
		if newAPIError != nil {
			service.RecordRequestPolicyTermination(c, newAPIError)
			logger.LogError(c, common.LogText("relay error: %s", common.LocalLogPreview(newAPIError.Error())))
			upstreamURLs := common.UpstreamAddresses(c)
			publicErr := service.SanitizePublicNewAPIError(newAPIError, upstreamURLs...)
			publicMsg := common.MessageWithRequestId(publicErr.Error(), requestId)
			publicErr.SetMessage(publicMsg)
			if oai, ok := publicErr.RelayError.(types.OpenAIError); ok {
				oai.Message = publicMsg
				publicErr.RelayError = oai
			} else if ce, ok := publicErr.RelayError.(types.ClaudeError); ok {
				ce.Message = publicMsg
				publicErr.RelayError = ce
			}
			if relayFormat != types.RelayFormatOpenAIRealtime && c.Writer.Written() &&
				strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/event-stream") {
				writeRelayStreamError(c, relayFormat, publicErr)
				return
			}
			if relayFormat != types.RelayFormatOpenAIRealtime {
				c.Header("Content-Type", "application/json; charset=utf-8")
			}
			switch relayFormat {
			case types.RelayFormatOpenAIRealtime:
				helper.WssError(c, ws, publicErr.ToOpenAIError(upstreamURLs...))
			case types.RelayFormatClaude:
				c.JSON(publicErr.StatusCode, gin.H{
					"type":  "error",
					"error": publicErr.ToClaudeError(upstreamURLs...),
				})
			default:
				c.JSON(publicErr.StatusCode, gin.H{
					"error": publicErr.ToOpenAIError(upstreamURLs...),
				})
			}
		}
	}()

	// Ingress takes the request plugin plan and may patch the stored body
	// before it is parsed. A Realtime session runs its instances on its
	// events instead.
	var ingressSteps []relaycommon.RequestPluginStep
	if relayFormat == types.RelayFormatOpenAIRealtime {
		requestplugin.StartRealtime(c)
	} else if ingressSteps, ingressRecord, newAPIError = requestplugin.Ingress(c, relayFormat); newAPIError != nil {
		// The request reached no channel; its error log shows what the
		// plugins did.
		ingress := &relaycommon.RelayInfo{}
		ingress.SetRequestPluginIngress(ingressSteps, ingressRecord)
		service.RecordRelayErrorLog(c, 0, newAPIError, ingress)
		return
	}

	request, err := helper.GetAndValidateRequest(c, relayFormat)
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else if relayFormat == types.RelayFormatOpenAIResponses || relayFormat == types.RelayFormatOpenAIResponsesCompaction {
			// 客户端参数错误在生成计费上下文与请求上游之前返回，不能让客户端按服务器故障重试。
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithStatusCode(http.StatusBadRequest), types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithStatusCode(http.StatusBadRequest), types.ErrOptionWithSkipRetry())
		}
		return
	}

	relayInfo, err = relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}
	relayInfo.SetRequestPluginIngress(ingressSteps, ingressRecord)

	defer func() {
		recovered := recover()
		resultErr := newAPIError
		if recovered != nil {
			resultErr = types.NewError(fmt.Errorf("relay panic: %v", recovered), types.ErrorCodeBadResponse)
		}
		if relayFormat != types.RelayFormatOpenAIRealtime {
			perfmetrics.RecordRelayResult(c.Request.Context(), relayInfo, resultErr)
		}
		if recovered != nil {
			panic(recovered)
		}
	}()

	generalSettings := operation_setting.GetGeneralSetting()
	if relayFormat == types.RelayFormatClaude && relayInfo.IsStream && generalSettings.PingIntervalEnabled {
		stopKeepAlive := helper.StartStreamKeepAlive(c, time.Duration(generalSettings.PingIntervalSeconds)*time.Second)
		defer stopKeepAlive()
	}

	if newAPIError = relay.PrepareRequestBilling(c, relayInfo); newAPIError != nil {
		return
	}
	defer func() {
		newAPIError = relay.RefundFailedRequestBilling(c, relayInfo, newAPIError)
	}()

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		relayInfo.StreamStatus = nil
		relayInfo.PerformanceBusinessRejection = false
		relayInfo.PerformanceOutputTokens = 0
		relayInfo.RetryIndex = retryParam.GetRetry()
		channel, channelErr := getChannel(c, relayInfo, retryParam)
		if channelErr != nil {
			logger.LogError(c, channelErr.Error())
			newAPIError = channelErr
			break
		}
		service.AppendUsedChannel(c, channel.Id)
		if billingErr := service.PrepareTieredBillingForSelectedGroup(c, relayInfo); billingErr != nil {
			newAPIError = billingErr
			break
		}

		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		// The request plugins' reply checks read the answer this attempt
		// writes; without a reply instance nothing changes.
		finishReply := requestplugin.Reply(c, relayFormat, relayInfo)
		switch relayFormat {
		case types.RelayFormatOpenAIRealtime:
			newAPIError = relay.WssHelper(c, relayInfo)
		case types.RelayFormatClaude:
			newAPIError = relay.ClaudeHelper(c, relayInfo)
		case types.RelayFormatGemini:
			newAPIError = geminiRelayHandler(c, relayInfo)
		default:
			newAPIError = relayHandler(c, relayInfo)
		}
		finishReply()

		if newAPIError == nil {
			service.MarkRequestPolicySuccess(c, relayInfo.StreamStatus)
			relayInfo.LastError = nil
			return
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		relayInfo.LastError = newAPIError

		decision := service.DecideRelayRetry(c, newAPIError, common.RetryTimes-retryParam.GetRetry())
		service.RecordPolicyFailure(c, channel.Id, newAPIError, decision)
		processChannelError(c, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()), newAPIError, relayInfo)

		if decision.Action != "retry" {
			break
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := common.LogText("retry: %s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
}

func writeRelayStreamError(c *gin.Context, format types.RelayFormat, apiError *types.NewAPIError) {
	// 心跳提交响应头后，最终错误继续通过同一个流返回。
	status, _ := common.GetContextKeyType[*relaycommon.StreamStatus](c, constant.ContextKeyResponseStreamStatus)
	if status == nil {
		status = relaycommon.NewStreamStatus()
		common.SetContextKey(c, constant.ContextKeyResponseStreamStatus, status)
	}
	status.MarkFailed(string(apiError.GetErrorCode()), string(apiError.GetErrorType()), apiError.StatusCode)
	upstreamURLs := common.UpstreamAddresses(c)
	if format == types.RelayFormatClaude {
		_ = helper.ClaudeData(c, dto.ClaudeResponse{Type: "error", Error: apiError.ToClaudeError(upstreamURLs...)})
		return
	}
	_ = helper.ObjectData(c, gin.H{"error": apiError.ToOpenAIError(upstreamURLs...)})
	helper.Done(c)
}

// CountClaudeTokens implements Anthropic's token-counting utility endpoint.
// It deliberately skips upstream generation and billing; callers use this
// endpoint to size prompts before creating a Message.
func CountClaudeTokens(c *gin.Context) {
	request, err := helper.GetAndValidateClaudeRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"type": "error",
			"error": gin.H{
				"type":    "invalid_request_error",
				"message": common.MessageWithRequestId(err.Error(), c.GetString(common.RequestIdKey)),
			},
		})
		return
	}

	info := relaycommon.GenRelayInfoClaude(c, request)
	inputTokens, err := service.CountRequestToken(c, request.GetTokenCountMeta(), info)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"type": "error",
			"error": gin.H{
				"type":    "api_error",
				"message": common.MessageWithRequestId(err.Error(), c.GetString(common.RequestIdKey)),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"input_tokens": inputTokens})
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime", "responses"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	if info.ChannelMeta == nil {
		autoBan := c.GetBool("auto_ban")
		autoBanInt := 1
		if !autoBan {
			autoBanInt = 0
		}
		channel := &model.Channel{
			Id:      c.GetInt("channel_id"),
			Type:    c.GetInt("channel_type"),
			Name:    c.GetString("channel_name"),
			AutoBan: &autoBanInt,
		}
		service.RequestPolicy(c).BeginAttempt(channel, info.UsingGroup)
		return channel, nil
	}
	channel, selectGroup, err := service.CacheGetRandomSatisfiedChannel(retryParam)
	if err != nil {
		return nil, types.NewError(errors.New(i18n.T(c, i18n.MsgRelayRetryGetChannelFailed, map[string]any{"Group": selectGroup, "Model": info.OriginModelName, "Error": err.Error()})), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if channel == nil {
		return nil, types.NewError(errors.New(i18n.T(c, i18n.MsgRelayRetryNoAvailableChannel, map[string]any{"Group": selectGroup, "Model": info.OriginModelName})), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}

	info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)

	service.RequestPolicy(c).BeginAttempt(channel, selectGroup)
	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	if newAPIError != nil {
		return nil, newAPIError
	}
	return channel, nil
}

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError, relayInfo *relaycommon.RelayInfo) {
	service.ProcessChannelError(c, channelError, err, relayInfo)
}

func RelayMidjourney(c *gin.Context) {
	policy := service.RequestPolicy(c)
	defer func() {
		if policy.Attempts > 0 && !policy.Successful {
			service.RecordRequestPolicyTermination(c, types.NewErrorWithStatusCode(errors.New("Midjourney submission failed"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway, types.ErrOptionWithSkipRetry()))
		}
	}()
	var relayInfo *relaycommon.RelayInfo
	var reportErr *types.NewAPIError
	// Registered first so that it runs last: the request plugins' report
	// hooks receive a submission once the client has the response.
	defer func() {
		requestplugin.Report(c, types.RelayFormatMjProxy, relayInfo, nil, reportErr)
	}()
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": fmt.Sprintf("failed to generate relay info: %s", err.Error()),
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}

	var mjErr *taskdto.MidjourneyResponse
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	default:
		if reportErr = midjourneyRequestPlugins(c, relayInfo); reportErr != nil {
			code := constant.MjRequestError
			if reportErr.StatusCode >= http.StatusInternalServerError {
				code = constant.MjErrorUnknown
			}
			c.JSON(reportErr.StatusCode, gin.H{
				"description": common.MessageWithRequestId(reportErr.Error(), c.GetString(common.RequestIdKey)),
				"type":        string(reportErr.GetErrorCode()),
				"code":        code,
			})
			return
		}
		if relayInfo.RelayMode == relayconstant.RelayModeSwapFace {
			mjErr = relay.RelaySwapFace(c, relayInfo)
		} else {
			mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
		}
	}
	//err = relayMidjourneySubmit(c, relayMode)
	log.Println(mjErr)
	if mjErr != nil {
		policy.Successful = false
		statusCode := http.StatusBadRequest
		if mjErr.Code == 30 {
			mjErr.Result = i18n.T(c, i18n.MsgRelayGroupSaturated)
			statusCode = http.StatusTooManyRequests
		}
		reportErr = types.NewErrorWithStatusCode(fmt.Errorf("%s %s", mjErr.Description, mjErr.Result), types.ErrorCodeBadResponseStatusCode, statusCode)
		rawDesc := fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)
		publicDesc := service.SanitizePublicErrorText(rawDesc)
		c.JSON(statusCode, gin.H{
			"description": publicDesc,
			"type":        "upstream_error",
			"code":        mjErr.Code,
		})
		channelId := c.GetInt("channel_id")
		logger.LogError(c, common.LogText("relay error (channel #%d, status code %d): %s", channelId, statusCode, rawDesc))
	}
}

// midjourneyRequestPlugins runs the request plugins of a Midjourney
// submission on its client body before the body is read: the request's
// ingress, then the late ingress of its channel. A Midjourney submission
// has one attempt, so the late record stays with the request's. A stop is
// written to the error log.
func midjourneyRequestPlugins(c *gin.Context, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	_, steps, record, apiErr := requestplugin.SubmitIngress(c, types.RelayFormatMjProxy, common.GetContextKeyString(c, constant.ContextKeyOriginalModel))
	relayInfo.SetRequestPluginIngress(steps, record)
	channelID := 0
	if apiErr == nil {
		relayInfo.InitChannelMeta(c)
		channelID = relayInfo.ChannelId
		_, apiErr = requestplugin.TaskAttempt(c, relayInfo)
		relayInfo.SetRequestPluginIngress(relayInfo.RequestPluginSteps, relayInfo.RequestPluginRecord)
	}
	if apiErr != nil {
		service.RecordRelayErrorLog(c, channelID, apiErr, relayInfo)
	}
	return apiErr
}

func RelayNotImplemented(c *gin.Context) {
	err := types.OpenAIError{
		Message: "API not implemented",
		Type:    "new_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	// The web fallback may already have applied static-asset cache headers.
	// A missing API or asset can appear after an upgrade; never cache its 404.
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, private, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")
	err := types.OpenAIError{
		Message: fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}

// RelayTaskPluginEndpoint keeps unclaimed shared-endpoint traffic on its
// existing handler while claimed requests enter the generation-pinned
// host-owned protocol bridge.
func RelayTaskPluginEndpoint(c *gin.Context, fallback gin.HandlerFunc) {
	pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint)
	if !exists {
		fallback(c)
		return
	}
	pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint)
	if !ok || pinned.Plugin == nil || pinned.Generation == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": "Task protocol request failed",
				"type":    "new_api_error",
				"code":    "task_protocol_error",
			},
		})
		return
	}
	switch pinned.Protocol {
	case "openai_responses":
		serveTaskPluginProtocol(c, pinned, defaultPluginProtocolBridgeDeps())
	case pluginruntime.ProtocolOpenAIImage:
		serveTaskPluginImageProtocol(c, pinned, defaultPluginProtocolBridgeDeps())
	default:
		fallback(c)
	}
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

type taskSubmissionOutcome struct {
	Result    *relay.TaskSubmitResult
	Task      *model.Task
	RelayInfo *relaycommon.RelayInfo
}

func RelayTask(c *gin.Context) {
	var relayInfo *relaycommon.RelayInfo
	var taskErr *taskdto.TaskError
	// Registered first so that it runs last: the request plugins' report
	// hooks receive the submission once the client has the response.
	defer func() {
		requestplugin.Report(c, types.RelayFormatTask, relayInfo, nil, taskReportError(taskErr))
	}()
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskSubmissionError(c, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if action := c.GetString("task_action"); action != "" {
		relayInfo.Action = action
	}

	if taskErr = relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}
	if taskErr = relay.ApplyOriginTaskAffinity(c, relayInfo); taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}

	var outcome *taskSubmissionOutcome
	outcome, taskErr = executeTaskSubmission(c, relayInfo)
	if taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}
	presentTaskSubmission(c, outcome)
}

// taskReportError is the error a task submission's client received, as the
// request plugins' report record shows it; nil when it succeeded.
func taskReportError(taskErr *taskdto.TaskError) *types.NewAPIError {
	if taskErr == nil {
		return nil
	}
	err := taskErr.Error
	if err == nil {
		err = errors.New(taskErr.Message)
	}
	return types.NewErrorWithStatusCode(err, types.ErrorCode(taskErr.Code), taskErr.StatusCode)
}

// executeTaskSubmission owns the retry, billing, and persistence lifecycle.
// It deliberately performs no client response writes so JSON and protocol
// presenters share the same durable task barrier. Its cancellation semantics
// come from c.Request.Context: native task endpoints use the client context,
// while the Responses bridge supplies an independently bounded context.
func executeTaskSubmission(c *gin.Context, relayInfo *relaycommon.RelayInfo) (*taskSubmissionOutcome, *taskdto.TaskError) {
	return executeTaskSubmissionWith(c, relayInfo, relay.RelayTaskSubmit)
}

type taskSubmitAttempt func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *taskdto.TaskError)

func executeTaskSubmissionWith(
	c *gin.Context,
	relayInfo *relaycommon.RelayInfo,
	submit taskSubmitAttempt,
) (*taskSubmissionOutcome, *taskdto.TaskError) {
	// Keep the command's video file locked until the success or failure
	// transition below has finished persisting its final submission state.
	defer service.ReleaseVideoSubmissionFile(c)
	policy := service.RequestPolicy(c)
	diagnostics := newTaskPluginSubmitDiagnostics(c)
	diagnostics.start(relayInfo)
	var result *relay.TaskSubmitResult
	var taskErr *taskdto.TaskError
	var submissionTimeout *taskdto.TaskError
	durable := false
	stage := "start"
	defer func() {
		if !durable {
			if submissionTimeout != nil {
				if resolveTaskSubmissionTimeout(c, relayInfo, submissionTimeout, result == nil && !c.Writer.Written()) {
					if !c.Writer.Written() {
						c.Header(taskSubmissionOutcomeHeader, taskSubmissionOutcomeRefundedNotAccepted)
					}
					diagnostics.refund(stage)
				}
				return
			}
			if pending, ok := pendingSubmissionFromContext(c); ok {
				if isDefinitiveTaskSubmissionRejection(pending, taskErr) && markPendingSubmissionRejected(pending, taskErr, stage) {
					// A definitive provider rejection means no paid task was accepted. Settle
					// to zero through the original billing session so the refund is
					// idempotent and the Canvas receipt can be finalized as refunded.
					if relayInfo.Billing != nil {
						if settleErr := service.SettleBilling(c, relayInfo, 0); settleErr != nil {
							logger.LogError(c, "refund rejected task submission failed: "+settleErr.Error())
						}
					}
					service.FinalizeCanvasImmediateTaskReceipt(c, relayInfo, pending)
					diagnostics.refund(stage)
				} else {
					// The provider may have accepted the request even when the HTTP
					// response was lost. Keep the charge for reconciliation, mark the
					// task failed so it does not appear queued or clog polling, and
					// flag the durable receipt as unverified.
					markPendingSubmissionNeedsReview(pending, taskErr, stage)
					service.MarkCanvasReceiptUnverified(relayInfo)
				}
				durable = true
			} else if relayInfo.Billing != nil && !c.Writer.Written() {
				// A relayed stream has already delivered paid work to the client.
				diagnostics.refund(stage)
				relayInfo.Billing.Refund(c)
			}
		}
	}()
	stage = "before_attempt"
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_attempt", 0)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	// The request plugins' ingress runs once, on the client body, before the
	// submission is validated, priced or reserved; a changed body is decoded
	// again.
	stage = "request_plugins"
	var format types.RelayFormat = types.RelayFormatTask
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint); ok && (pinned.Protocol == string(types.RelayFormatOpenAIResponses) || pinned.Protocol == pluginruntime.ProtocolOpenAIImage) {
			format = types.RelayFormat(pinned.Protocol)
		}
	}
	ingressModel := relayInfo.OriginModelName
	if ingressModel == "" {
		ingressModel = common.GetContextKeyString(c, constant.ContextKeyOriginalModel)
	}
	changed, ingressSteps, ingressRecord, ingressErr := requestplugin.SubmitIngress(c, format, ingressModel)
	relayInfo.SetRequestPluginIngress(ingressSteps, ingressRecord)
	if ingressErr != nil {
		// The submission reached no channel and reserved nothing; its error
		// log shows what the plugins did.
		service.RecordRelayErrorLog(c, 0, ingressErr, relayInfo)
		taskErr = requestplugin.TaskError(ingressErr)
		diagnostics.failed(stage, "request_plugin", taskErr, false)
		return nil, taskErr
	}
	if changed {
		if taskErr = middleware.RefreshTaskPluginRequest(c); taskErr != nil {
			diagnostics.failed(stage, "request_decode", taskErr, false)
			return nil, taskErr
		}
	}

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		relayInfo.RetryIndex = retryParam.GetRetry()
		relayInfo.RuntimeHeadersOverride = nil
		relayInfo.UseRuntimeHeadersOverride = false

		stage = "select_channel"
		if requestErr := c.Request.Context().Err(); requestErr != nil {
			diagnostics.cancelled("before_attempt", retryParam.GetRetry()+1)
			taskErr = service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
			break
		}
		var channel *model.Channel

		if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
			channel = lockedCh
			policy.BeginAttempt(channel, relayInfo.UsingGroup)
			if retryParam.GetRetry() > 0 {
				if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
					taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
					break
				}
			}
		} else {
			var channelErr *types.NewAPIError
			channel, channelErr = getChannel(c, relayInfo, retryParam)
			if channelErr != nil {
				logger.LogError(c, channelErr.Error())
				taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", channelErr.StatusCode)
				break
			}
		}
		diagnostics.attempt(retryParam.GetRetry()+1, channel, relayInfo.LockedChannel != nil)

		service.AppendUsedChannel(c, channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			stage = "read_body"
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
			} else {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		submissionTimeout = nil
		stage = "submit"
		result, taskErr = submit(c, relayInfo)
		if taskErr != nil && !taskErr.LocalError && isAutoRefundableSubmissionErrorStatus(taskErr.StatusCode) {
			switch taskErr.Code {
			case "fail_to_fetch_task", "read_response_body_failed":
				submissionTimeout = taskErr
				body := taskErr.Message
				if taskErr.Error != nil {
					body = taskErr.Error.Error()
				}
				pending, _ := pendingSubmissionFromContext(c)
				if taskErr.Code != "fail_to_fetch_task" || !canRefundSubmissionTimeout(pending, body) {
					taskErr.NoRetry = true
				}
			}
		}
		if requestErr := c.Request.Context().Err(); requestErr != nil {
			diagnostics.cancelled("after_submit", retryParam.GetRetry()+1)
			taskErr = service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
			service.RecordRelayErrorLog(c, channel.Id, taskSubmissionAPIError(taskErr), relayInfo)
			break
		}
		if taskErr == nil {
			diagnostics.attemptSucceeded(retryParam.GetRetry()+1, result)
			break
		}

		taskAPIError := taskSubmissionAPIError(taskErr)
		relayInfo.LastError = taskAPIError
		decision := decideTaskRetry(c, taskErr, common.RetryTimes-retryParam.GetRetry())
		service.RecordPolicyFailure(c, channel.Id, taskAPIError, decision)
		if !taskErr.LocalError {
			processChannelError(c,
				*types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
					common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()),
				taskAPIError,
				relayInfo)
		} else if requestplugin.Stopped(taskErr) {
			// A request plugin stopped the attempt; its error log shows what
			// the plugins did.
			service.RecordRelayErrorLog(c, channel.Id, taskReportError(taskErr), relayInfo)
		}

		willRetry := decision.Action == "retry"
		diagnostics.attemptFailed(retryParam.GetRetry()+1, channel, taskErr, willRetry)
		if !willRetry {
			break
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := common.LogText("retry: %s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	if taskErr != nil {
		diagnostics.failed(stage, "task_error", taskErr, false)
		return nil, taskErr
	}
	if result == nil {
		taskErr = service.TaskErrorWrapperLocal(errors.New("task submission returned no result"), "task_submit_failed", http.StatusInternalServerError)
		diagnostics.failed("submit", "missing_result", taskErr, false)
		return nil, taskErr
	}
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_reserve", retryParam.GetRetry()+1)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	// Reserve any submit-time upward billing adjustment before persistence.
	// This keeps insertion failures fully refundable while ensuring settlement
	// after the barrier normally has a zero positive delta. A relayed event
	// stream is billed even when this reserve fails: settlement then charges
	// past the available quota, as it does for any usage above its reservation.
	if relayInfo.Billing != nil {
		stage = "reserve"
		diagnostics.reserve("reserve_start", result.Quota)
		if reserveErr := relayInfo.Billing.Reserve(result.Quota); reserveErr != nil {
			common.SysError(common.LogText("reserve adjusted task billing error: %s", reserveErr.Error()))
			if !c.Writer.Written() {
				taskErr = service.TaskErrorWrapperLocal(errors.New("insufficient quota for adjusted task cost"), string(types.ErrorCodeInsufficientUserQuota), http.StatusForbidden)
				diagnostics.failed("reserve", "insufficient_quota", taskErr, false)
				return nil, taskErr
			}
		} else {
			diagnostics.reserve("reserve_complete", result.Quota)
		}
	}
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_insert", retryParam.GetRetry()+1)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	stage = "insert"
	task, hasPending := pendingSubmissionFromContext(c)
	if !hasPending {
		task = model.InitTask(result.Platform, relayInfo)
	}
	previousStatus := task.Status
	task.PrivateData.Execution = service.TaskExecutionSnapshotFromContext(c)
	task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
	task.PrivateData.BillingSource = relayInfo.BillingSource
	task.PrivateData.SubscriptionId = relayInfo.SubscriptionId
	task.PrivateData.TokenId = relayInfo.TokenId
	task.PrivateData.NodeName = common.NodeName
	task.PrivateData.BillingContext = &model.TaskBillingContext{
		ModelPrice:      relayInfo.PriceData.ModelPrice,
		GroupRatio:      relayInfo.PriceData.GroupRatioInfo.GroupRatio,
		ModelRatio:      relayInfo.PriceData.ModelRatio,
		OtherRatios:     relayInfo.PriceData.OtherRatios(),
		OriginModelName: relayInfo.OriginModelName,
		PerCallBilling:  common.StringsContains(constant.TaskPricePatches, relayInfo.OriginModelName) || relayInfo.PriceData.UsePrice,
		TieredSnapshot:  relayInfo.TieredBillingSnapshot,
	}
	task.Quota = result.Quota
	task.Data = result.TaskData
	if len(result.PluginState) > 0 {
		task.PrivateData.PluginState = result.PluginState
	}
	// A request plugin instance that may report the task gets it once, at
	// its final state.
	task.PrivateData.RequestPlugins = requestplugin.TaskReport(c, relayInfo)
	task.Action = relayInfo.Action
	if immediate := result.Immediate; immediate != nil {
		task.Status = model.TaskStatus(immediate.Status)
		task.Progress = immediate.Progress
		if immediate.Status == model.TaskStatusSuccess || immediate.Status == model.TaskStatusFailure {
			task.FinishTime = time.Now().Unix()
		}
		if immediate.Status == model.TaskStatusFailure {
			task.FailReason = service.ResolveTaskFailReason(immediate.Reason, result.TaskData)
		}
		if immediate.Url != "" {
			task.PrivateData.ResultURL = immediate.Url
		} else if immediate.Status == model.TaskStatusSuccess {
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		}
	}
	// The presenter reads the in-memory snapshot. Asynchronous tasks also
	// need it in storage for polling and retrieval.
	var insertOmits []string
	immediateTerminal := result.Immediate != nil && (result.Immediate.Status == model.TaskStatusSuccess || result.Immediate.Status == model.TaskStatusFailure)
	if pluginruntime.DiscardsImmediateResult(c) {
		if immediateTerminal {
			task.PrivateData.ResultDiscarded = true
			insertOmits = append(insertOmits, "data")
		} else if pinned, ok := common.GetContextKeyType[pluginruntime.PinnedRoute](c, pluginruntime.ContextKeyPinnedRoute); ok {
			logger.LogWarn(c, common.LogText("task plugin route %s %s declares retainResult: false but returned an asynchronous result; retaining task %s", pinned.Route.Method, pinned.Route.Path, task.TaskID))
		}
	}
	diagnostics.insertStart(task)
	if receiptErr := service.PrepareCanvasTaskReceipt(relayInfo); receiptErr != nil {
		common.SysError("initialize task receipt error: " + receiptErr.Error())
		taskErr = service.TaskErrorWrapperLocal(errors.New("failed to initialize task billing receipt"), "task_billing_receipt_failed", http.StatusInternalServerError)
		diagnostics.failed("insert", "database_error", taskErr, false)
		return nil, taskErr
	}
	var persistenceErr error
	if hasPending {
		if task.PrivateData.Submission == nil {
			taskErr = service.TaskErrorWrapperLocal(errors.New("pending task submission state is missing"), "task_insert_failed", http.StatusInternalServerError)
			diagnostics.failed("insert", "database_error", taskErr, false)
			return nil, taskErr
		}
		task.PrivateData.Submission.Status = model.TaskSubmissionCompleted
		task.PrivateData.Submission.LastError = ""
		task.PrivateData.Submission.UpdatedAt = time.Now().UnixMilli()
		// The body and headers are only needed while replaying an unknown
		// submission. Drop them after the provider returned a parseable result.
		task.PrivateData.Submission.Body = nil
		task.PrivateData.Submission.Headers = nil
		task.PrivateData.Submission.Context = nil
		persistedTask := *task
		if task.PrivateData.ResultDiscarded {
			persistedTask.Data = nil
		}
		won, updateErr := persistedTask.UpdateWithStatus(previousStatus)
		persistenceErr = updateErr
		if updateErr == nil && !won {
			persistenceErr = errors.New("task status changed before submission result was persisted")
		}
	} else {
		persistenceErr = task.InsertWithContext(c.Request.Context(), insertOmits...)
	}
	if persistenceErr != nil {
		common.SysError("persist task after submission error: " + persistenceErr.Error())
		taskErr = service.TaskErrorWrapperLocal(errors.New("failed to persist task"), "task_insert_failed", http.StatusInternalServerError)
		diagnostics.failed("insert", "database_error", taskErr, false)
		// The client of a relayed event stream already holds the vendor's
		// work, so it is settled and logged without a task row.
		if c.Writer.Written() {
			if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
				common.SysError(common.LogText("settle task billing error: %s", settleErr.Error()))
				return nil, taskErr
			}
			service.LogTaskConsumption(c, relayInfo, task)
		}
		return nil, taskErr
	}
	durable = true
	requestplugin.TaskCreated(c)
	if immediateTerminal {
		// Reported once settled, whatever the settlement did.
		defer requestplugin.ReportTask(task)
	}
	stage = "settle"
	diagnostics.durable(task)
	diagnostics.settleStart(task, result.Quota)

	if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
		common.SysError(common.LogText("settle task billing error: %s", settleErr.Error()))
		taskErr = service.TaskErrorWrapperLocal(errors.New("failed to settle task billing"), "task_billing_settlement_failed", http.StatusInternalServerError)
		diagnostics.failed("settle", "billing_error", taskErr, true)
		return nil, taskErr
	}
	if result.Immediate != nil {
		service.FinalizeCanvasImmediateTaskReceipt(c, relayInfo, task)
	}
	perfmetrics.RecordImmediateTaskResult(relayInfo, result.Immediate)
	if task.Status != model.TaskStatusFailure {
		service.MarkRequestPolicySuccess(c, nil)
	} else {
		policy.AddEvent(service.PolicyEvent{Decision: service.PolicyDecision{Action: "stop", Reason: "task_failed", Source: "upstream"}})
	}
	service.LogTaskConsumption(c, relayInfo, task)
	diagnostics.complete(task, result.Quota)

	return &taskSubmissionOutcome{Result: result, Task: task, RelayInfo: relayInfo}, nil
}

const (
	taskSubmissionTimeoutStatus              = 524
	taskSubmissionOutcomeHeader              = "X-NewAPI-Submission-Outcome"
	taskSubmissionOutcomeRefundedNotAccepted = "refunded_not_accepted"
)

func isAutoRefundableSubmissionErrorStatus(statusCode int) bool {
	return statusCode == http.StatusRequestTimeout ||
		statusCode == http.StatusTooManyRequests ||
		statusCode >= http.StatusInternalServerError
}

func resolveTaskSubmissionTimeout(c *gin.Context, info *relaycommon.RelayInfo, taskErr *taskdto.TaskError, noDeliveredResult bool) bool {
	body := taskErr.Message
	if taskErr.Error != nil {
		body = taskErr.Error.Error()
	}
	canRefund := noDeliveredResult && taskErr.Code == "fail_to_fetch_task" && !taskErr.LocalError && isAutoRefundableSubmissionErrorStatus(taskErr.StatusCode) && canRefundSubmissionTimeout(nil, body)
	pending, hasPending := pendingSubmissionFromContext(c)
	reason := submissionErrorReason(taskErr.StatusCode, body, taskErr.Message)
	if hasPending {
		canRefund = canRefund && (info.Billing != nil || pending.Quota == 0)
		if _, updated := claimSubmissionTimeout(c, pending, model.TaskSubmissionPending, reason, canRefund); !updated {
			return false
		}
		if pending.PrivateData.Submission.Status == model.TaskSubmissionNeedsReview {
			service.MarkCanvasReceiptUnverified(info)
			return false
		}
	} else {
		if !canRefund {
			service.MarkCanvasReceiptUnverified(info)
			return false
		}
		if info.Billing == nil {
			return false
		}
	}
	if err := service.SettleBilling(c, info, 0); err != nil {
		logger.LogError(c, fmt.Sprintf("refund HTTP %d task submission failed: %s", taskErr.StatusCode, err.Error()))
		service.MarkCanvasReceiptUnverified(info)
		if hasPending && info.Billing != nil && info.Billing.NeedsRefund() {
			markSubmissionTimeoutRefundFailed(c, pending, info.Billing.GetPreConsumedQuota(), "refund failed after "+reason)
		}
		return false
	}
	if hasPending {
		service.FinalizeCanvasImmediateTaskReceipt(c, info, pending)
		return true
	}
	if info.IsPlayground {
		return true
	}
	if common.CanvasBridgeEnabled() {
		if err := model.FinalizeCanvasReceipt(info.TokenId, info.UserId, info.RequestId, model.CanvasReceiptRefunded, 0); err != nil {
			logger.LogError(c, "finalize submission refund receipt failed: "+err.Error())
			return false
		}
		return true
	}
	// A nonzero token refund may still be queued for a later database write.
	return !common.BatchUpdateEnabled || info.Billing.GetPreConsumedQuota() == 0
}

func submissionErrorReason(statusCode int, body, fallback string) string {
	reason := fmt.Sprintf("provider submission failed (HTTP %d)", statusCode)
	if statusCode == taskSubmissionTimeoutStatus {
		reason = "provider timed out during submission (HTTP 524)"
	}
	if len(body) <= pluginruntime.MaxRejectedBodyBytes {
		trimmed := strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
		upstreamReason := service.ExtractUpstreamErrorReason([]byte(body))
		if upstreamReason == "" && !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
			upstreamReason = fallback
		}
		if sanitized := service.SanitizePublicErrorText(upstreamReason); sanitized != "" {
			reason += ": " + sanitized
		}
	}
	return reason
}

func claimSubmissionTimeout(ctx context.Context, task *model.Task, expectedStatus, reason string, canRefund bool) (reserved int, updated bool) {
	if task == nil || task.ID <= 0 || task.CanvasCancelReason != "" || task.Status == model.TaskStatusFailure || task.Status == model.TaskStatusSuccess {
		return 0, false
	}
	submission := task.PrivateData.Submission
	if submission == nil || submission.Status != expectedStatus ||
		(expectedStatus == model.TaskSubmissionPending && task.Status != model.TaskStatusNotStart) ||
		(expectedStatus == model.TaskSubmissionRecovering && submission.UpdatedAt <= 0) {
		return 0, false
	}
	updated, err := task.UpdateSubmissionWithSnapshot(func(current *model.Task) {
		refundable := canRefund && current.Quota >= 0 && canRefundSubmissionTimeout(current, "")
		current.Status = model.TaskStatusFailure
		current.Progress = "100%"
		if current.FinishTime == 0 {
			current.FinishTime = time.Now().Unix()
		}
		submission := current.PrivateData.Submission
		submission.UpdatedAt = time.Now().UnixMilli()
		submission.LastError = reason
		submission.Body = nil
		submission.Headers = nil
		submission.Context = nil
		if refundable {
			reserved = current.Quota
			current.Quota = 0
			current.FailReason = reason
			submission.Status = model.TaskSubmissionFailed
		} else {
			current.FailReason = formatNeedsReviewFailReason(reason)
			submission.Status = model.TaskSubmissionNeedsReview
		}
	})
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("could not persist HTTP 524 for task %d: %v", task.ID, err))
		return 0, false
	}
	return reserved, updated
}

func markSubmissionTimeoutRefundFailed(ctx context.Context, task *model.Task, quota int, reason string) {
	updated, err := task.UpdateSubmissionWithSnapshot(func(current *model.Task) {
		current.Quota = quota
		current.FailReason = formatNeedsReviewFailReason(reason)
		submission := current.PrivateData.Submission
		submission.Status = model.TaskSubmissionNeedsReview
		submission.UpdatedAt = time.Now().UnixMilli()
		submission.LastError = current.FailReason
	})
	if err != nil || !updated {
		logger.LogError(ctx, fmt.Sprintf("could not retain HTTP 524 refund for review for task %d", task.ID))
	}
}

const (
	submissionBillingVerb    = `(?:charged|billed|paid|deducted)`
	submissionPositiveAmount = `(?:[0-9]*[1-9][0-9]*(?:\.[0-9]+)?|[0-9]*\.[0-9]*[1-9][0-9]*)`
)

var submissionTimeoutEvidenceText = regexp.MustCompile(`(?i)(?:` +
	`\b(?:task|job|operation)[ _-]?id\s*[:=]\s*["']?[a-z0-9]` +
	`|\b(?:task|job|operation|generation)\s+(?:(?:was|has been)\s+)?(?:already\s+)?(?:accepted|submitted|queued)\b` +
	`|\b(?:already|was|has been)\s+` + submissionBillingVerb + `\b` +
	`|\b` + submissionBillingVerb + `\s*[:=]\s*true\b` +
	`|\b` + submissionBillingVerb + `(?:\s*[:=]\s*|\s+)\$?\s*` + submissionPositiveAmount + `\b` +
	`|任务已受理|已扣费|已扣款)`)

// canRefundSubmissionTimeout applies to a confirmed HTTP 524 on a submit request.
// A task ID, upstream work, or nonzero billing evidence makes the outcome ambiguous.
func canRefundSubmissionTimeout(task *model.Task, body string) bool {
	if task != nil {
		if task.Status != model.TaskStatusNotStart || task.StartTime != 0 || task.FinishTime != 0 || task.CanvasCancelReason != "" {
			return false
		}
		private := task.PrivateData
		if private.UpstreamTaskID != "" || private.ResultURL != "" || private.ResultDiscarded || len(private.PluginState) != 0 {
			return false
		}
		if sub := private.Submission; sub != nil && sub.Status != model.TaskSubmissionPending && sub.Status != model.TaskSubmissionRecovering {
			return false
		}
		if data := strings.TrimSpace(string(task.Data)); data != "" && data != "null" {
			return false
		}
	}

	if len(body) > pluginruntime.MaxRejectedBodyBytes {
		return false
	}
	body = strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	if body == "" || !strings.ContainsRune(`{["`, rune(body[0])) {
		return !submissionTimeoutEvidenceText.MatchString(body)
	}
	var response any
	// An incomplete structured response may have omitted acceptance evidence.
	return common.UnmarshalJsonStr(body, &response) == nil && !hasSubmissionAcceptanceEvidence(response, false)
}

func hasSubmissionAcceptanceEvidence(response any, withinResult bool) bool {
	switch value := response.(type) {
	case map[string]any:
		for key, field := range value {
			name := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(key), "_", ""), "-", "")
			resultField := withinResult
			switch name {
			case "data", "output", "outputs", "result", "results", "artifacts":
				resultField = true
			case "url":
				if url, ok := field.(string); withinResult && ok && strings.TrimSpace(url) != "" {
					return true
				}
			case "id", "taskid", "upstreamtaskid", "jobid", "operationid", "generationid", "videoid", "responseid",
				"pollurl", "statusurl", "resulturl", "outputurl", "videourl", "imageurl", "audiourl", "b64json":
				switch identifier := field.(type) {
				case string:
					if id := strings.TrimSpace(identifier); id != "" && id != "0" && !strings.EqualFold(id, "null") {
						return true
					}
				case float64:
					if identifier > 0 {
						return true
					}
				}
			case "status", "state", "taskstatus", "jobstatus", "billingstatus":
				if status, ok := field.(string); ok {
					switch strings.ToLower(strings.TrimSpace(status)) {
					case "accepted", "created", "submitted", "pending", "queued", "running", "processing", "in_progress", "in-progress", "in progress",
						"completed", "complete", "success", "succeeded", "done", "charged", "paid", "billed", "settled", "deducted":
						return true
					}
				}
			case "accepted", "success", "billed", "charged", "paid", "deducted", "consumed", "isaccepted", "ischarged", "isbilled", "ispaid",
				"usage", "billing", "charge", "chargedamount", "billedamount", "cost", "deduction", "finalunitdeduction",
				"creditsused", "usedcredits", "chargedcredits", "consumedcredits":
				if hasPositiveSubmissionUsage(field) {
					return true
				}
			}
			if hasSubmissionAcceptanceEvidence(field, resultField) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if hasSubmissionAcceptanceEvidence(item, withinResult) {
				return true
			}
		}
	case string:
		return submissionTimeoutEvidenceText.MatchString(value)
	}
	return false
}

func hasPositiveSubmissionUsage(value any) bool {
	switch amount := value.(type) {
	case bool:
		return amount
	case float64:
		return amount > 0
	case string:
		trimmed := strings.TrimSpace(amount)
		if strings.EqualFold(trimmed, "true") {
			return true
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		return err == nil && parsed > 0
	case map[string]any:
		for _, field := range amount {
			if hasPositiveSubmissionUsage(field) {
				return true
			}
		}
	case []any:
		for _, field := range amount {
			if hasPositiveSubmissionUsage(field) {
				return true
			}
		}
	}
	return false
}

func isDefinitiveSubmissionRejection(taskErr *taskdto.TaskError) bool {
	if taskErr == nil || taskErr.LocalError {
		return false
	}
	// 408/429 and all 5xx responses can occur after provider-side acceptance
	// or while a gateway is retrying, so their outcome remains recoverable.
	return taskErr.StatusCode >= http.StatusBadRequest &&
		taskErr.StatusCode < http.StatusInternalServerError &&
		taskErr.StatusCode != http.StatusRequestTimeout &&
		taskErr.StatusCode != http.StatusTooManyRequests
}

func isDefinitiveTaskSubmissionRejection(task *model.Task, taskErr *taskdto.TaskError) bool {
	if !isDefinitiveSubmissionRejection(taskErr) {
		return false
	}
	if taskErr.StatusCode == http.StatusConflict && task != nil && task.PrivateData.Submission != nil &&
		task.PrivateData.Submission.PluginKey == "klong-video-partner" && task.Properties.UpstreamModelName == "视频超分" {
		// An idempotency conflict can indicate that the upload was accepted
		// earlier. Keep the reservation until its provider outcome is known.
		return false
	}
	return true
}

func markPendingSubmissionRejected(task *model.Task, taskErr *taskdto.TaskError, stage string) bool {
	if task == nil || task.PrivateData.Submission == nil {
		return false
	}
	oldStatus := task.Status
	task.Status = model.TaskStatusFailure
	task.Progress = "100%"
	task.FinishTime = time.Now().Unix()
	task.FailReason = stage
	if taskErr != nil {
		task.FailReason = service.SanitizePublicErrorText(taskErr.Code + ": " + taskErr.Message)
	}
	task.Quota = 0
	task.PrivateData.Submission.Status = model.TaskSubmissionFailed
	task.PrivateData.Submission.UpdatedAt = time.Now().UnixMilli()
	task.PrivateData.Submission.LastError = task.FailReason
	won, err := task.UpdateWithStatus(oldStatus)
	if err != nil {
		logger.LogError(nil, "persist rejected task submission state failed: "+err.Error())
		return false
	}
	return won
}

func pendingSubmissionFromContext(c *gin.Context) (*model.Task, bool) {
	if c == nil {
		return nil, false
	}
	value, exists := c.Get("task_submission_pending")
	if !exists {
		return nil, false
	}
	task, ok := value.(*model.Task)
	return task, ok && task != nil && task.PrivateData.Submission != nil
}

func formatNeedsReviewFailReason(raw string) string {
	sanitized := service.SanitizePublicErrorText(raw)
	if sanitized == "" {
		return "Submission outcome unknown (pending review)"
	}
	return "Submission outcome unknown (pending review): " + sanitized
}

func markPendingSubmissionNeedsReview(task *model.Task, taskErr *taskdto.TaskError, stage string) {
	if task == nil || task.PrivateData.Submission == nil {
		return
	}
	oldStatus := task.Status
	submission := task.PrivateData.Submission
	submission.Status = model.TaskSubmissionNeedsReview
	submission.UpdatedAt = time.Now().UnixMilli()
	submission.LastError = stage
	if taskErr != nil {
		submission.LastError = taskErr.Code + ": " + taskErr.Message
	}
	task.Status = model.TaskStatusFailure
	task.Progress = "100%"
	if task.FinishTime == 0 {
		task.FinishTime = time.Now().Unix()
	}
	task.FailReason = formatNeedsReviewFailReason(submission.LastError)
	if won, err := task.UpdateWithStatus(oldStatus); err != nil {
		logger.LogError(nil, "persist unknown task submission state failed: "+err.Error())
	} else if !won {
		logger.LogWarn(nil, "skip needs_review state update for already transitioned task: "+task.TaskID)
	}
}

func presentTaskSubmission(c *gin.Context, outcome *taskSubmissionOutcome) {
	diagnostics := newTaskPluginSubmitDiagnostics(c)
	// A native route that relayed the vendor's event stream has answered.
	if c.Writer.Written() {
		diagnostics.present(outcome.Task, "native_stream")
		return
	}
	otherRatios := outcome.RelayInfo.PriceData.OtherRatios()
	if otherRatios == nil {
		otherRatios = map[string]float64{}
	}
	if ratiosJSON, err := common.Marshal(otherRatios); err == nil {
		c.Header("X-New-Api-Other-Ratios", string(ratiosJSON))
	}
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedRoute); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedRoute); ok && pinned.Plugin != nil && pinned.Route.Render != "" {
			view, err := service.BuildTaskPluginView(outcome.Task)
			requestValue, _ := c.Get(pluginruntime.ContextKeyRouteRequest)
			requestContext, _ := requestValue.(pluginruntime.RouteRequestContext)
			if err == nil {
				viewValue, valueErr := taskPluginProtocolJSONValue(view)
				if valueErr == nil {
					if body, callErr := pinned.Plugin.Engine.CallPath(c.Request.Context(), "native", []string{pinned.Route.Render}, requestContext.JSValue(), viewValue); callErr == nil {
						if replyErr := middleware.WriteNativeReply(c, http.StatusOK, body); replyErr == nil {
							diagnostics.present(outcome.Task, "native_presenter")
							return
						} else {
							logger.LogError(c, common.LogText("task plugin native submit presenter failed: %s", replyErr.Error()))
						}
					} else {
						logger.LogError(c, common.LogText("task plugin native submit presenter failed: %s", callErr.Error()))
					}
				} else {
					logger.LogError(c, common.LogText("encode task plugin native submit view failed: %s", valueErr.Error()))
				}
			} else {
				logger.LogError(c, common.LogText("build task plugin native submit view failed: %s", err.Error()))
			}
		}
	}
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint); ok && pinned.Operation.Name == "create" {
			switch pinned.Protocol {
			case "openai_video":
				diagnostics.present(outcome.Task, "openai_video_create")
				c.JSON(http.StatusOK, outcome.Task.ToOpenAIVideo())
				return
			}
		}
	}
	createdAt := outcome.Task.CreatedAt
	if createdAt == 0 {
		createdAt = outcome.Task.SubmitTime
	}
	diagnostics.present(outcome.Task, "host_fallback")
	c.JSON(http.StatusOK, map[string]any{
		"id":         outcome.Task.TaskID,
		"task_id":    outcome.Task.TaskID,
		"status":     "queued",
		"model":      outcome.RelayInfo.OriginModelName,
		"created_at": createdAt,
	})
}

func respondTaskSubmissionError(c *gin.Context, taskErr *taskdto.TaskError) {
	service.RecordRequestPolicyTermination(c, taskSubmissionAPIError(taskErr))
	newTaskPluginSubmitDiagnostics(c).presentError(taskErr)
	// The client of a relayed event stream already has the vendor's events,
	// including any error event; nothing can follow them.
	if c.Writer.Written() {
		return
	}
	publicTaskErr := taskErr
	if taskErr != nil && !taskErr.LocalError {
		copied := *taskErr
		copied.Message = service.SanitizePublicErrorText(copied.Message)
		if service.IsUpstreamQuotaErrorText(copied.Code) {
			copied.Code = "fail_to_fetch_task"
		}
		publicTaskErr = &copied
	}
	if middleware.RespondTaskPluginError(c, publicTaskErr) {
		return
	}
	respondTaskError(c, publicTaskErr)
}

// respondTaskError 统一输出 Task 错误响应（含 429 限流提示改写）
func respondTaskError(c *gin.Context, taskErr *taskdto.TaskError) {
	if taskErr.StatusCode == http.StatusTooManyRequests {
		taskErr.Message = i18n.T(c, i18n.MsgRelayGroupUpstreamSaturated)
	}
	c.JSON(taskErr.StatusCode, taskErr)
}

// taskSubmissionAPIError adapts a task error for the shared relay error paths.
// TaskError.Error is nil for many local rejections, so fall back to the message.
func taskSubmissionAPIError(taskErr *taskdto.TaskError) *types.NewAPIError {
	err := taskErr.Error
	if err == nil {
		err = errors.New(taskErr.Message)
	}
	return types.NewOpenAIError(err, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode)
}

// decideTaskRetry is the single retry decision for task submissions. The
// reason is recorded in the request policy decision events of the log details.
func decideTaskRetry(c *gin.Context, taskErr *taskdto.TaskError, retryTimes int) service.PolicyDecision {
	stop := service.PolicyDecision{Action: "stop", Source: "system"}
	retry := service.PolicyDecision{Action: "retry", Reason: "retry_status_matched", Source: "system"}
	switch {
	case taskErr == nil:
		stop.Reason = "request_completed"
	case taskErr.NoRetry:
		stop.Reason = "task_accepted"
	case requestplugin.Stopped(taskErr):
		stop.Reason, stop.Source = "local_rejection", "plugin"
	case service.ShouldSkipRetryAfterChannelAffinityFailure(c):
		stop.Reason, stop.Source = "strict_session", "session_rule"
		if source := service.RequestPolicy(c).SessionModeSource; source != "" {
			stop.Source = source
		}
	case retryTimes <= 0:
		stop.Reason, stop.Source = "attempt_budget_exhausted", "global"
	case service.GetChannelConstraints(c).SuppressesRetry():
		stop.Reason, stop.Source = "pinned_channel", "channel_constraint"
	case taskErr.StatusCode == http.StatusTooManyRequests, taskErr.StatusCode == 307:
		return retry
	case taskErr.StatusCode/100 == 5:
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			stop.Reason = "system_retry_exclusion"
			break
		}
		return retry
	case taskErr.StatusCode == http.StatusBadRequest, taskErr.StatusCode == 408:
		// azure处理超时不重试
		stop.Reason = "status_not_retryable"
	case taskErr.LocalError:
		stop.Reason = "local_rejection"
	case taskErr.StatusCode/100 == 2:
		stop.Reason = "system_retry_exclusion"
	default:
		return retry
	}
	return stop
}
