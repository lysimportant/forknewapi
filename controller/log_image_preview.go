package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// GetLogImagePreview serves a validated image to its owner or a log administrator.
func GetLogImagePreview(c *gin.Context) {
	identity, authenticated := middleware.GetSessionAuthIdentity(c)
	if !authenticated {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	data, mime := service.ReadLogImagePreview(c.Param("id"), identity.UserID, c.GetInt("role") >= common.RoleAdminUser)
	if len(data) == 0 {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, mime, data)
	default:
		c.AbortWithStatus(http.StatusNotFound)
	}
}
