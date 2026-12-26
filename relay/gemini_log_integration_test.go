package relay

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestNanoBananaChatRecordsPrivateImagePreview(t *testing.T) {
	const (
		chatPath         = "/v1/chat/completions"
		modelName        = "Nano-banana-Pro"
		prompt           = "Draw the synthetic integration-test flower"
		requestID        = "nano-image-integration-request"
		openingQuota     = 100_000
		promptTokens     = 7
		completionTokens = 16
		totalTokens      = promptTokens + completionTokens
	)
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", t.TempDir())
	t.Setenv("CANVAS_BRIDGE_ENABLED", "false")

	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "usage.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Channel{}, &model.Token{}, &model.Log{}))

	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousBatch := common.RedisEnabled, common.BatchUpdateEnabled
	previousLogging, previousExport, previousDebug := common.LogConsumeEnabled, common.DataExportEnabled, common.DebugEnabled
	settings := model_setting.GetGlobalSettings()
	previousPassThrough, previousResponsesPolicy := settings.PassThroughRequestEnabled, settings.ChatCompletionsToResponsesPolicy
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.RedisEnabled, common.BatchUpdateEnabled = previousRedis, previousBatch
		common.LogConsumeEnabled, common.DataExportEnabled, common.DebugEnabled = previousLogging, previousExport, previousDebug
		settings.PassThroughRequestEnabled, settings.ChatCompletionsToResponsesPolicy = previousPassThrough, previousResponsesPolicy
	})
	model.DB, model.LOG_DB = database, database
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled, common.BatchUpdateEnabled = false, false
	common.LogConsumeEnabled, common.DataExportEnabled, common.DebugEnabled = true, false, false
	settings.PassThroughRequestEnabled = false
	settings.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{}

	owner := model.User{Username: "preview-owner", AffCode: "preview-owner", Quota: openingQuota, Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, database.Create(&owner).Error)
	channel := model.Channel{Name: "preview-upstream", Type: constant.ChannelTypeOpenAI, Key: "fixture-upstream"}
	require.NoError(t, database.Create(&channel).Error)
	token := model.Token{UserId: owner.Id, Name: "preview-token", Key: "fixture-relay-token", Status: common.TokenStatusEnabled, RemainQuota: openingQuota}
	require.NoError(t, database.Create(&token).Error)

	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	encodedImage := base64.StdEncoding.EncodeToString(pngBytes.Bytes())
	markdown := "![Generated flower](data:image/png;base64," + encodedImage + ")"
	upstreamJSON, err := common.Marshal(map[string]any{
		"id": "chat-preview-fixture", "object": "chat.completion", "model": modelName,
		"choices": []any{map[string]any{
			"index": 0, "finish_reason": "stop",
			"message": map[string]any{"role": "assistant", "content": markdown},
		}},
		"usage": map[string]int{"prompt_tokens": promptTokens, "completion_tokens": completionTokens, "total_tokens": totalTokens},
	})
	require.NoError(t, err)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, chatPath, r.URL.Path)
		var request dto.GeneralOpenAIRequest
		if err := common.DecodeJson(r.Body, &request); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		assert.Equal(t, modelName, request.Model)
		if assert.Len(t, request.Messages, 1) {
			assert.Equal(t, prompt, request.Messages[0].StringContent())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(upstreamJSON)
	}))
	t.Cleanup(upstream.Close)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	requestJSON := `{"model":"` + modelName + `","messages":[{"role":"user","content":"` + prompt + `"}]}`
	c.Request = httptest.NewRequest(http.MethodPost, chatPath, strings.NewReader(requestJSON))
	c.Request.Header.Set("Content-Type", "application/json")
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, channel.Key)
	common.SetContextKey(c, constant.ContextKeyUserId, owner.Id)
	common.SetContextKey(c, constant.ContextKeyUserQuota, openingQuota)
	common.SetContextKey(c, constant.ContextKeyUserGroup, owner.Group)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, owner.Group)
	common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
	common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
	common.SetContextKey(c, common.RequestIdKey, requestID)
	c.Set("username", owner.Username)
	c.Set("token_name", token.Name)

	request, err := helper.GetAndValidateTextRequest(c, relayconstant.RelayModeChatCompletions)
	require.NoError(t, err)
	info := relaycommon.GenRelayInfoOpenAI(c, request)
	info.UserSetting.QuotaWarningEnabled = common.GetPointer(false)
	info.PriceData = hosttypes.PriceData{ModelRatio: 1, CompletionRatio: 1, GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}}
	require.Nil(t, TextHelper(c, info))
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.JSONEq(t, string(upstreamJSON), recorder.Body.String())

	logs, total, err := model.GetUserLogs(owner.Id, model.LogFilter{Type: model.LogTypeConsume, RequestId: requestID}, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, logs, 1)
	log := logs[0]
	assert.Equal(t, modelName, log.ModelName)
	assert.Equal(t, promptTokens, log.PromptTokens)
	assert.Equal(t, completionTokens, log.CompletionTokens)
	assert.Equal(t, totalTokens, log.Quota)

	var other struct {
		GeneratedMedia []relaycommon.GeneratedMediaItem `json:"generated_media"`
	}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	require.Len(t, other.GeneratedMedia, 1)
	item := other.GeneratedMedia[0]
	assert.Equal(t, "image", item.Type)
	require.Regexp(t, `^/api/log/media/[0-9a-f]{32}$`, item.URL)
	previewID := strings.TrimPrefix(item.URL, "/api/log/media/")
	imageData, mime := service.ReadLogImagePreview(previewID, owner.Id, false)
	assert.Equal(t, "image/png", mime)
	assert.Equal(t, pngBytes.Bytes(), imageData)

	var stored model.Log
	require.NoError(t, database.Where("request_id = ?", requestID).First(&stored).Error)
	for _, contents := range []string{stored.Content, stored.Other, log.Content, log.Other} {
		assert.NotContains(t, contents, "data:image/")
		assert.NotContains(t, contents, encodedImage)
		assert.NotContains(t, contents, prompt)
	}

	var billedOwner model.User
	require.NoError(t, database.First(&billedOwner, owner.Id).Error)
	assert.EqualValues(t, openingQuota-totalTokens, billedOwner.Quota)
	var billedToken model.Token
	require.NoError(t, database.First(&billedToken, token.Id).Error)
	assert.Equal(t, openingQuota-totalTokens, billedToken.RemainQuota)
}
