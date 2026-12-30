package controller

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/perf_metrics_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanvasMetricsAndCatalogExpose1hStatsForAuthorizedGroupOnly(t *testing.T) {
	db := setupCanvasBridgeDB(t, "sqlite")
	require.NoError(t, db.AutoMigrate(&model.PerfMetric{}))
	previousAutoGroups := setting.AutoGroups2JsonString()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(previousAutoGroups))
	})
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["default","vip"]`))

	const (
		visibleModel  = "canvas-metrics-visible"
		blockedModel  = "canvas-metrics-blocked"
		historicModel = "canvas-metrics-historic"
	)
	user := &model.User{Username: "metrics-owner", Status: common.UserStatusEnabled, Group: "default", AffCode: "metricsowner"}
	require.NoError(t, db.Create(user).Error)

	ch := canvasFixtureChannel(t, db, "vip", visibleModel, blockedModel)
	require.NoError(t, db.Model(ch).Update("type", constant.ChannelTypeAli).Error)
	otherCh := canvasFixtureChannel(t, db, "default", visibleModel)
	require.NoError(t, db.Model(otherCh).Update("type", constant.ChannelTypeAli).Error)
	model.InitChannelCache()
	require.NoError(t, db.Create(&model.Model{
		ModelName:   visibleModel,
		Description: "高质量视频生成模型",
		Status:      1,
		Endpoints:   `["image-generation"]`,
	}).Error)

	bucketSec := perf_metrics_setting.GetBucketSeconds()
	currentBucket := (time.Now().Unix() / bucketSec) * bucketSec
	require.NoError(t, db.Create(&model.PerfMetric{
		ModelName:      visibleModel,
		Group:          "vip",
		BucketTs:       currentBucket,
		RequestCount:   10,
		SuccessCount:   9,
		TotalLatencyMs: 120000,
	}).Error)
	require.NoError(t, db.Create(&model.PerfMetric{
		ModelName:      blockedModel,
		Group:          "vip",
		BucketTs:       currentBucket,
		RequestCount:   5,
		SuccessCount:   5,
		TotalLatencyMs: 50000,
	}).Error)
	require.NoError(t, db.Create(&model.PerfMetric{
		ModelName:      visibleModel,
		Group:          "default",
		BucketTs:       currentBucket,
		RequestCount:   100,
		SuccessCount:   10,
		TotalLatencyMs: 9000000,
	}).Error)
	require.NoError(t, db.Create(&model.PerfMetric{
		ModelName:    historicModel,
		Group:        "vip",
		BucketTs:     currentBucket,
		RequestCount: 2,
		SuccessCount: 2,
	}).Error)

	router := gin.New()
	router.GET("/v1/canvas/metrics", middleware.TokenAuth(), GetCanvasMetrics)
	router.GET("/v1/canvas/catalog", middleware.TokenAuth(), GetCanvasCatalog)

	expected := canvasModelMetrics1h{
		WindowHours:  1,
		RequestCount: 10,
		SuccessRate:  90,
		AvgLatencyMs: 12000,
	}
	for _, tc := range []struct {
		group      string
		key        string
		autoGroups []string
	}{
		{group: "vip", key: strings.Repeat("a", 48)},
		{group: "auto", key: strings.Repeat("b", 48), autoGroups: []string{"vip"}},
	} {
		t.Run(tc.group, func(t *testing.T) {
			token := &model.Token{
				UserId:             user.Id,
				Key:                tc.key,
				Group:              tc.group,
				Status:             common.TokenStatusEnabled,
				ExpiredTime:        -1,
				UnlimitedQuota:     true,
				ModelLimitsEnabled: true,
				ModelLimits:        visibleModel + "," + historicModel,
			}
			require.NoError(t, token.SetAutoGroups(tc.autoGroups))
			require.NoError(t, db.Create(token).Error)

			metricsResp := canvasBridgeRequest(t, router, http.MethodGet, "/v1/canvas/metrics", token.Key, nil)
			require.Equal(t, http.StatusOK, metricsResp.Code, metricsResp.Body.String())
			var metricsPayload struct {
				WindowHours int                             `json:"window_hours"`
				Models      map[string]canvasModelMetrics1h `json:"models"`
			}
			require.NoError(t, common.Unmarshal(metricsResp.Body.Bytes(), &metricsPayload))
			assert.Equal(t, 1, metricsPayload.WindowHours)
			assert.Equal(t, map[string]canvasModelMetrics1h{visibleModel: expected}, metricsPayload.Models)

			catalogResp := canvasBridgeRequest(t, router, http.MethodGet, "/v1/canvas/catalog", token.Key, nil)
			require.Equal(t, http.StatusOK, catalogResp.Code, catalogResp.Body.String())
			var catalogPayload struct {
				Models []canvasCatalogModel `json:"models"`
			}
			require.NoError(t, common.Unmarshal(catalogResp.Body.Bytes(), &catalogPayload))
			require.Len(t, catalogPayload.Models, 1)
			assert.Equal(t, visibleModel, catalogPayload.Models[0].ID)
			assert.Equal(t, "高质量视频生成模型", catalogPayload.Models[0].Description)
			require.NotNil(t, catalogPayload.Models[0].Metrics1h)
			assert.Equal(t, expected, *catalogPayload.Models[0].Metrics1h)
		})
	}
}
