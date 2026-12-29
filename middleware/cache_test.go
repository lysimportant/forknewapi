package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestCacheHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(Cache())
	engine.GET("/*any", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	cases := []struct {
		path string
		want string
	}{
		{path: "/version.json", want: "no-cache, no-store, must-revalidate"},
		{path: "/", want: "no-cache"},
		{path: "/index.html", want: "no-cache"},
		{path: "/assets/app.js", want: "max-age=604800"},
	}

	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		engine.ServeHTTP(rec, req)
		assert.Equal(t, tc.want, rec.Header().Get("Cache-Control"), tc.path)
	}
}
