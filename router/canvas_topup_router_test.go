package router

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanvasTopUpRoutesRequireGrantAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousGlobalEnabled := common.GlobalApiRateLimitEnable
	previousCriticalEnabled := common.CriticalRateLimitEnable
	common.GlobalApiRateLimitEnable = false
	common.CriticalRateLimitEnable = false
	t.Cleanup(func() {
		common.GlobalApiRateLimitEnable = previousGlobalEnabled
		common.CriticalRateLimitEnable = previousCriticalEnabled
	})

	t.Setenv("CANVAS_ACCOUNT_ENABLED", "true")
	t.Setenv("CANVAS_ACCOUNT_ADDITIONAL_CLIENTS", "")
	t.Setenv("CANVAS_ACCOUNT_ISSUER", "http://127.0.0.1:13000")
	t.Setenv("CANVAS_ACCOUNT_CLIENT_ID", "canvas")
	t.Setenv("CANVAS_ACCOUNT_INSTANCE_ID", "router-test")
	t.Setenv("CANVAS_ACCOUNT_REDIRECT_URI", "http://localhost:5173/v1/auth/newapi/callback")

	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(nil))
	SetApiRouter(engine)

	for _, request := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/canvas/topup/info"},
		{http.MethodPost, "/api/canvas/topup/redeem"},
		{http.MethodPost, "/api/canvas/topup/amount"},
		{http.MethodPost, "/api/canvas/topup/pay"},
		{http.MethodPost, "/api/canvas/topup/stripe/amount"},
		{http.MethodPost, "/api/canvas/topup/stripe/pay"},
		{http.MethodPost, "/api/canvas/topup/creem/pay"},
		{http.MethodPost, "/api/canvas/topup/waffo/amount"},
		{http.MethodPost, "/api/canvas/topup/waffo/pay"},
		{http.MethodPost, "/api/canvas/topup/waffo-pancake/amount"},
		{http.MethodPost, "/api/canvas/topup/waffo-pancake/pay"},
	} {
		response := performCanvasAccountRouterRequest(engine, request.method, request.path, "198.51.100.77:51000")
		assert.Equal(t, http.StatusUnauthorized, response.Code, "%s %s", request.method, request.path)
		assert.Contains(t, response.Header().Get("Cache-Control"), "no-store")
	}
}
