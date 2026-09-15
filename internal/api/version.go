package api

import (
	"github.com/gin-gonic/gin"
	"nginx_web_ui/internal/update"
	"nginx_web_ui/internal/version"
	"runtime"
)

func (a *App) versionRoutes(r *gin.Engine) {
	g := r.Group("/api/system", a.Require)
	g.GET("/version", func(c *gin.Context) {
		OK(c, gin.H{"version": version.Version, "commit": version.Commit, "build_time": version.BuildTime, "platform": runtime.GOOS + "/" + runtime.GOARCH, "repository": "https://github.com/" + version.Repository})
	})
	g.GET("/check-update", func(c *gin.Context) {
		status, err := update.Check(c.Request.Context())
		if err != nil {
			Fail(c, 502, "UPDATE_CHECK_FAILED", err)
			return
		}
		OK(c, status)
	})
}
