package controller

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
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestGetLogImagePreviewRequiresOwnerOrAdminSession(t *testing.T) {
	t.Setenv("LOG_IMAGE_PREVIEW_DIR", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "sessions.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.UserAccessToken{}, &model.Token{}, &model.AuditLog{}))
	require.NoError(t, i18n.Init())

	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousSecret := common.RedisEnabled, common.SessionSecret
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.RedisEnabled, common.SessionSecret = previousRedis, previousSecret
	})

	// The production token lookup uses the quoted key column initialized by InitDB.
	initModelListColumnNames(t)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.SessionSecret = "log-image-preview-session-fixture"

	browser := func(name string, role int) (int, *service.AuthBundle) {
		t.Helper()
		user := model.User{
			Username: name, AffCode: name, Group: "default", Role: role,
			Status: common.UserStatusEnabled, AuthVersion: 1,
		}
		require.NoError(t, db.Create(&user).Error)
		bundle, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "log-image-test")
		require.NoError(t, err)
		return user.Id, bundle
	}
	ownerID, owner := browser("preview-owner", common.RoleCommonUser)
	_, other := browser("preview-other", common.RoleCommonUser)
	adminID, admin := browser("preview-admin", common.RoleAdminUser)

	adminPAT, _ := createScopedAccessToken(t, adminID, time.Now().Add(time.Hour).Unix(), "log:read")
	proxyToken := model.Token{UserId: ownerID, Name: "relay-fixture", Key: "relay-fixture-only", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}
	require.NoError(t, db.Create(&proxyToken).Error)
	_, err = model.ValidateUserToken(proxyToken.Key)
	require.NoError(t, err)
	revoked, err := service.CreateLoginSession(ownerID, "password", "127.0.0.1", "revoked-preview")
	require.NoError(t, err)
	changed, err := model.RevokeUserSession(ownerID, revoked.Session.SID, "preview test")
	require.NoError(t, err)
	require.True(t, changed)

	var imageBytes bytes.Buffer
	require.NoError(t, png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	preview := service.SaveLogImagePreview(ownerID, base64.StdEncoding.EncodeToString(imageBytes.Bytes()))
	require.NotEmpty(t, preview)

	engine := gin.New()
	engine.GET("/api/log/media/:id", middleware.DisableCache(), middleware.UserAuth(), GetLogImagePreview)
	for _, tt := range []struct {
		name, path, accessToken string
		status                  int
	}{
		{"owner", preview, owner.AccessToken, http.StatusOK},
		{"other user", preview, other.AccessToken, http.StatusNotFound},
		{"administrator", preview, admin.AccessToken, http.StatusOK},
		{"absent preview", "/api/log/media/" + strings.Repeat("0", 32), owner.AccessToken, http.StatusNotFound},
		{"invalid identifier", "/api/log/media/invalid", owner.AccessToken, http.StatusNotFound},
		{"no session", preview, "", http.StatusUnauthorized},
		{"revoked session", preview, revoked.AccessToken, http.StatusUnauthorized},
		{"administrator PAT with log permission", preview, adminPAT, http.StatusForbidden},
		{"relay token", preview, "sk-" + proxyToken.Key, http.StatusUnauthorized},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.accessToken != "" {
				request.Header.Set("Authorization", "Bearer "+tt.accessToken)
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			require.Equal(t, tt.status, recorder.Code)
			assert.Contains(t, recorder.Header().Get("Cache-Control"), "no-store")
			if tt.status == http.StatusOK {
				assert.Equal(t, "private, no-store", recorder.Header().Get("Cache-Control"))
				assert.Equal(t, "nosniff", recorder.Header().Get("X-Content-Type-Options"))
				assert.Equal(t, "image/png", recorder.Header().Get("Content-Type"))
				assert.Equal(t, imageBytes.Bytes(), recorder.Body.Bytes())
			} else if tt.status == http.StatusNotFound {
				assert.Empty(t, recorder.Body.Bytes())
			}
		})
	}
}
