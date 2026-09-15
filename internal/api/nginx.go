package api

import (
	"github.com/gin-gonic/gin"
)

func (a *App) nginxRoutes(r *gin.Engine) {
	g := r.Group("/api/nginx", a.Require)
	g.GET("/status", func(c *gin.Context) {
		v, e := a.Nginx.Status()
		if e != nil {
			Fail(c, 500, "NGINX_STATUS_FAILED", e)
			return
		}
		OK(c, v)
	})
	for _, action := range []string{"test", "reload", "restart"} {
		g.POST("/"+action, func(c *gin.Context) {
			v, e := a.Nginx.Command(c.Request.Context(), action)
			if e != nil {
				c.Set("audit_error", e.Error())
				c.JSON(500, gin.H{"success": false, "data": nil, "message": e.Error(), "error": gin.H{"code": "NGINX_COMMAND_FAILED", "detail": v}})
				return
			}
			OK(c, v)
		})
	}
}
