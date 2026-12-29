package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupMaintenanceTestDB(t *testing.T) {
	t.Helper()
	prevDB := model.DB
	prevOpt := common.OptionMap
	t.Cleanup(func() {
		model.DB = prevDB
		common.OptionMapRWMutex.Lock()
		common.OptionMap = prevOpt
		common.OptionMapRWMutex.Unlock()
	})

	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.AuditLog{}, &model.SystemTask{}))
	model.DB = db

	common.OptionMapRWMutex.Lock()
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
}

func TestSetModelMaintenancePersistenceAndMatching(t *testing.T) {
	setupMaintenanceTestDB(t)

	assert.Empty(t, model.GetMaintenanceModels())
	assert.False(t, model.IsModelInMaintenance("gpt-4o"))

	models, err := model.SetModelMaintenance("gpt-4o", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-4o"}, models)
	assert.True(t, model.IsModelInMaintenance("gpt-4o"))
	assert.True(t, model.IsModelInMaintenance("gpt-4o@thinking:on"))
	assert.False(t, model.IsModelInMaintenance("gpt-4.1"))

	models, err = model.SetModelMaintenance("seedance-2.5", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"seedance-2.5", "gpt-4o"}, models)

	models, err = model.SetModelMaintenance("gpt-4o", false)
	require.NoError(t, err)
	assert.Equal(t, []string{"seedance-2.5"}, models)
	assert.False(t, model.IsModelInMaintenance("gpt-4o"))
	assert.True(t, model.IsModelInMaintenance("seedance-2.5"))

	var opt model.Option
	require.NoError(t, model.DB.Where("key = ?", model.MaintenanceModelsOptionKey).First(&opt).Error)
	assert.Equal(t, `["seedance-2.5"]`, opt.Value)
}

func TestUpdateMaintenanceModelHandler(t *testing.T) {
	setupMaintenanceTestDB(t)
	gin.SetMode(gin.TestMode)

	makeRouter := func(role int) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("id", 1)
			c.Set("username", "tester")
			c.Set("role", role)
			c.Set("group", "default")
			c.Next()
		})
		r.PUT("/api/pricing/maintenance", func(c *gin.Context) {
			if c.GetInt("role") < common.RoleAdminUser {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "forbidden"})
				return
			}
			UpdateMaintenanceModel(c)
		})
		return r
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/pricing/maintenance", bytes.NewBufferString(`{"model_name":"seedance-2.5","maintenance":true}`))
	req.Header.Set("Content-Type", "application/json")
	makeRouter(common.RoleCommonUser).ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/pricing/maintenance", bytes.NewBufferString(`{"model_name":"seedance-2.5","maintenance":true}`))
	req.Header.Set("Content-Type", "application/json")
	makeRouter(common.RoleAdminUser).ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"seedance-2.5"}, model.GetMaintenanceModels())

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/pricing/maintenance", bytes.NewBufferString(`{"model_name":"  ","maintenance":true}`))
	req.Header.Set("Content-Type", "application/json")
	makeRouter(common.RoleAdminUser).ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestMaintenanceIsolatesDistributorAndSelectChannel(t *testing.T) {
	setupMaintenanceTestDB(t)
	gin.SetMode(gin.TestMode)

	_, err := model.SetModelMaintenance("maint-model", true)
	require.NoError(t, err)

	// SelectChannelForRequest rejects maintenance models directly.
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ch, _, selErr := service.SelectChannelForRequest(ctx, "maint-model", &service.RetryParam{Ctx: ctx, TokenGroup: "default", ModelName: "maint-model"})
	assert.Nil(t, ch)
	require.NotNil(t, selErr)
	assert.Equal(t, http.StatusServiceUnavailable, selErr.StatusCode)
	assert.Equal(t, "model_under_maintenance", string(selErr.Code))

	// Distribute rejects new generation requests for maintenance models with 503.
	r := gin.New()
	r.POST("/v1/chat/completions", middleware.Distribute(), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	r.GET("/v1/videos/:task_id", middleware.Distribute(), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"maint-model"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "model_under_maintenance")

	// Existing task polling (shouldSelectChannel == false) is not blocked.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/videos/task-123", nil)
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestCanvasCatalogVersionChangesOnMaintenanceAndRecommendation(t *testing.T) {
	setupMaintenanceTestDB(t)

	v0 := canvasCatalogVersion("default")
	require.NotEmpty(t, v0)

	_, err := model.SetModelRecommended("demo-video", true)
	require.NoError(t, err)
	v1 := canvasCatalogVersion("default")
	assert.NotEqual(t, v0, v1)

	_, err = model.SetModelMaintenance("demo-video", true)
	require.NoError(t, err)
	v2 := canvasCatalogVersion("default")
	assert.NotEqual(t, v1, v2)

	_, err = model.SetModelMaintenance("demo-video", false)
	require.NoError(t, err)
	v3 := canvasCatalogVersion("default")
	assert.NotEqual(t, v2, v3)
}
