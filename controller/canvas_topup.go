package controller

import (
	"github.com/gin-gonic/gin"
)

// CanvasGrantUserAuth 校验 Canvas Grant Bearer 令牌并注入对应用户上下文，供画布内充值等桥接接口复用现有控制器。
func CanvasGrantUserAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		configs, ok := canvasAccountConfiguration(c)
		if !ok {
			c.Abort()
			return
		}
		_, user, ok := canvasGrantAuthority(c, configs)
		if !ok {
			c.Abort()
			return
		}
		c.Set("id", user.Id)
		c.Set("username", user.Username)
		c.Set("role", user.Role)
		c.Set("status", user.Status)
		c.Set("group", user.Group)
		c.Next()
	}
}
