package api

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"nginx_web_ui/internal/cloudflare"
	"nginx_web_ui/internal/deploy"
	"nginx_web_ui/internal/nginx"
	"nginx_web_ui/internal/site"
	"os"
)

func siteError(c *gin.Context, e error) {
	status := 400
	if errors.Is(e, site.ErrNotFound) {
		status = 404
	}
	code := "SITE_OPERATION_FAILED"
	var commandError *nginx.CommandError
	if errors.As(e, &commandError) {
		status = 500
		code = commandError.Code
	}
	var pathError *os.PathError
	if errors.As(e, &pathError) {
		status = 500
		code = "STORAGE_ERROR"
	}
	Fail(c, status, code, e)
}
func (a *App) siteRoutes(r *gin.Engine) {
	g := r.Group("/api/sites", a.Require)
	g.GET("", func(c *gin.Context) {
		v, e := a.Sites.List()
		if e != nil {
			siteError(c, e)
			return
		}
		OK(c, v)
	})
	g.POST("/sync", func(c *gin.Context) {
		result, err := a.Nginx.Sync()
		if err != nil {
			siteError(c, err)
			return
		}
		OK(c, result)
	})
	g.GET("/:id", func(c *gin.Context) {
		v, e := a.Sites.Get(c.Param("id"))
		if e != nil {
			siteError(c, e)
			return
		}
		OK(c, v)
	})
	save := func(c *gin.Context) {
		a.siteSaveMu.Lock()
		defer a.siteSaveMu.Unlock()
		in := site.Input{SSL: c.Request.Method == http.MethodPost && a.Config.Cloudflare.Active()}
		if !Decode(c, &in) {
			return
		}
		in.Enabled = true
		in.Domains = nil
		if in.SSL && !a.Config.Cloudflare.Active() {
			siteError(c, errors.New("启用 SSL 前请在 config 中配置 Cloudflare API Token 和源站 IP"))
			return
		}
		v, e := a.Nginx.Save(c.Request.Context(), c.Param("id"), in)
		if e != nil {
			siteError(c, e)
			return
		}
		c.Set("audit_target", v.PrimaryDomain)
		if e := cloudflare.New(a.Config.Cloudflare, a.Config.PublicIP).Sync(c.Request.Context(), v.PrimaryDomain, v.SSL); e != nil {
			message := fmt.Sprintf("站点已保存，但 Cloudflare 同步失败；请修正后重新保存：%v", e)
			c.Set("audit_error", message)
			c.AbortWithStatusJSON(502, gin.H{"success": false, "data": v, "message": message, "error": gin.H{"code": "CLOUDFLARE_SYNC_FAILED"}})
			return
		}
		OK(c, v)
	}
	g.POST("", save)
	g.PUT("/:id", save)
	g.DELETE("/:id", func(c *gin.Context) {
		a.siteSaveMu.Lock()
		defer a.siteSaveMu.Unlock()
		v, e := a.Sites.Get(c.Param("id"))
		if e != nil {
			siteError(c, e)
			return
		}
		c.Set("audit_target", v.PrimaryDomain)
		if e := a.Nginx.Delete(c.Request.Context(), v.ID); e != nil {
			siteError(c, e)
			return
		}
		OK(c, nil)
	})
	g.DELETE("/:id/cloudflare-dns", func(c *gin.Context) {
		a.siteSaveMu.Lock()
		defer a.siteSaveMu.Unlock()
		v, e := a.Sites.Get(c.Param("id"))
		if e != nil {
			siteError(c, e)
			return
		}
		c.Set("audit_target", v.PrimaryDomain)
		if !a.Config.Cloudflare.Active() {
			Fail(c, 400, "CLOUDFLARE_DISABLED", errors.New("Cloudflare 未启用"))
			return
		}
		if e := cloudflare.New(a.Config.Cloudflare, a.Config.PublicIP).Delete(c.Request.Context(), v.PrimaryDomain); e != nil {
			Fail(c, 502, "CLOUDFLARE_DELETE_FAILED", e)
			return
		}
		OK(c, nil)
	})
	g.POST("/:id/upload", a.upload)
}

func (a *App) upload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, (a.Config.Upload.MaxSizeMB<<20)+(1<<20))
	if e := c.Request.ParseMultipartForm(1 << 20); e != nil {
		Fail(c, 400, "UPLOAD_INVALID", e)
		return
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	file, _, e := c.Request.FormFile("file")
	if e != nil {
		Fail(c, 400, "UPLOAD_INVALID", e)
		return
	}
	defer file.Close()
	a.Sites.Mu.Lock()
	defer a.Sites.Mu.Unlock()
	rows, e := a.Sites.Rows.Load()
	if e != nil {
		siteError(c, e)
		return
	}
	for _, v := range rows {
		if v.ID == c.Param("id") {
			if v.Type != "static" {
				Fail(c, 400, "UPLOAD_INVALID", errors.New("只有静态站点支持上传 ZIP"))
				return
			}
			if e = (deploy.Deployer{Config: a.Config}).Upload(c.Request.Context(), v.PrimaryDomain, file); e != nil {
				Fail(c, 400, "DEPLOY_FAILED", e)
				return
			}
			OK(c, nil)
			return
		}
	}
	siteError(c, site.ErrNotFound)
}
