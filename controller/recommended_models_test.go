package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupRecommendedTestDB(t *testing.T) {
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
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.AuditLog{}))
	model.DB = db

	common.OptionMapRWMutex.Lock()
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
}

func TestSetModelRecommendedPersistence(t *testing.T) {
	setupRecommendedTestDB(t)

	assert.Empty(t, model.GetRecommendedModels())

	models, err := model.SetModelRecommended("gpt-4o", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-4o"}, models)

	models, err = model.SetModelRecommended("seedance-2.5", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"seedance-2.5", "gpt-4o"}, models)

	models, err = model.SetModelRecommended("gpt-4o", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-4o", "seedance-2.5"}, models)

	models, err = model.SetModelRecommended("gpt-4o", false)
	require.NoError(t, err)
	assert.Equal(t, []string{"seedance-2.5"}, models)
	assert.Equal(t, []string{"seedance-2.5"}, model.GetRecommendedModels())

	var opt model.Option
	require.NoError(t, model.DB.Where("key = ?", model.RecommendedModelsOptionKey).First(&opt).Error)
	assert.Equal(t, `["seedance-2.5"]`, opt.Value)
}

func TestUpdateRecommendedModelHandler(t *testing.T) {
	setupRecommendedTestDB(t)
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
		r.PUT("/api/pricing/recommended", func(c *gin.Context) {
			if c.GetInt("role") < common.RoleAdminUser {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "forbidden"})
				return
			}
			UpdateRecommendedModel(c)
		})
		return r
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/pricing/recommended", bytes.NewBufferString(`{"model_name":"seedance-2.5","recommended":true}`))
	req.Header.Set("Content-Type", "application/json")
	makeRouter(common.RoleCommonUser).ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/pricing/recommended", bytes.NewBufferString(`{"model_name":"seedance-2.5","recommended":true}`))
	req.Header.Set("Content-Type", "application/json")
	makeRouter(common.RoleAdminUser).ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"seedance-2.5"}, model.GetRecommendedModels())

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/pricing/recommended", bytes.NewBufferString(`{"model_name":"  ","recommended":true}`))
	req.Header.Set("Content-Type", "application/json")
	makeRouter(common.RoleAdminUser).ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	_ = middleware.AdminAuth
}
