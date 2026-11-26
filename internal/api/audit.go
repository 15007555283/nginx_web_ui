package api

import (
	"github.com/gin-gonic/gin"
	"nginx_web_ui/internal/audit"
	"nginx_web_ui/internal/auth"
	"strconv"
)

var auditActions = map[string]string{
	"DELETE /api/sites/dns-cleanups/:id":     "DELETE_CLOUDFLARE_DNS",
	"PUT /api/sites/:id/redirect-rule":       "UPDATE_SITE_PATH",
	"DELETE /api/sites/:id/redirect-rule":    "DELETE_SITE_PATH",
	"PUT /api/sites/:id/default-redirect":    "UPDATE_DEFAULT_REDIRECT",
	"DELETE /api/sites/:id/default-redirect": "DELETE_DEFAULT_REDIRECT",
	"DELETE /api/sites/:id/cloudflare-dns":   "DELETE_CLOUDFLARE_DNS",
	"POST /api/sites/sync":                   "SYNC_SITES",
	"POST /api/auth/init":                    "CREATE_USER", "POST /api/auth/login": "LOGIN", "POST /api/auth/logout": "LOGOUT", "POST /api/users": "CREATE_USER", "DELETE /api/users/:id": "DELETE_USER", "PUT /api/users/:id/password": "CHANGE_PASSWORD", "PUT /api/account/password": "CHANGE_PASSWORD", "POST /api/sites": "CREATE_SITE", "PUT /api/sites/:id": "UPDATE_SITE", "DELETE /api/sites/:id": "DELETE_SITE", "POST /api/sites/:id/enable": "ENABLE_SITE", "POST /api/sites/:id/disable": "DISABLE_SITE", "POST /api/sites/:id/upload": "UPLOAD_SITE_ZIP", "POST /api/nginx/test": "NGINX_TEST", "POST /api/nginx/reload": "NGINX_RELOAD", "POST /api/nginx/restart": "NGINX_RESTART",
}

func (a *App) auditMiddleware(c *gin.Context) {
	c.Next()
	action := auditActions[c.Request.Method+" "+c.FullPath()]
	if action == "" {
		return
	}
	if actual := c.GetString("audit_action"); actual != "" {
		action = actual
	}
	username := "anonymous"
	if v, ok := c.Get("user"); ok {
		username = v.(auth.PublicUser).Username
	}
	target := c.Param("id")
	if v, ok := c.Get("audit_target"); ok {
		target = v.(string)
	}
	if target == "" {
		target = c.FullPath()
	}
	message := ""
	if v, ok := c.Get("audit_error"); ok {
		message = v.(string)
	}
	a.Audit.Record(audit.Entry{User: username, IP: c.ClientIP(), Action: action, Target: target, Success: c.Writer.Status() < 400, Error: message})
}
func (a *App) auditRoutes(r *gin.Engine) {
	r.GET("/api/audit-logs", a.Require, func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
		v, e := a.Audit.List(page, size)
		if e != nil {
			Fail(c, 500, "AUDIT_READ_FAILED", e)
			return
		}
		OK(c, v)
	})
}
