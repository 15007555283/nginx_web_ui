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
	"slices"
	"strings"
	"time"
)

const cloudflareDNSRemoved = "removed"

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
		a.siteSaveMu.Lock()
		defer a.siteSaveMu.Unlock()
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
		var previous site.Site
		id := c.Param("id")
		if id != "" {
			var err error
			previous, err = a.Sites.Get(id)
			if err != nil {
				siteError(c, err)
				return
			}
			if version := c.Query("confirm_version"); version != "" && version != previous.UpdatedAt.Format(time.RFC3339Nano) {
				Fail(c, 409, "SITE_CHANGED", errors.New("站点已变更，请刷新后重新确认"))
				return
			}
			in.SSL = previous.SSL
			in.PreserveQuery = previous.PreserveQuery
		}
		if !decodeSiteInput(c, &in, previous.RedirectRules) {
			return
		}
		if id == "" && in.Type == "redirect" {
			pathOnly := len(in.RedirectRules) == 1 && in.RedirectURL == ""
			defaultOnly := len(in.RedirectRules) == 0 && in.RedirectURL != ""
			if pathOnly && in.RedirectRules[0].Name == "" {
				in.RedirectRules[0].Name = in.Name
			}
			if (pathOnly || defaultOnly) && a.addRedirectToDomain(c, in) {
				return
			}
		}
		in.Enabled = true
		in.Domains = previous.Domains
		// 旧版客户端未传路径字段时，保留已配置的规则；空数组表示清空。
		if in.RedirectRules == nil {
			in.RedirectRules = previous.RedirectRules
		}
		if previous.Type == "redirect" && len(previous.RedirectRules) > 0 && in.Type == "redirect" && len(in.RedirectRules) == 0 && in.RedirectURL == "" {
			a.deleteFinalRedirect(c, previous)
			return
		}
		if in.Type == "redirect" && in.RedirectURL == "" && len(in.RedirectRules) == 0 && (id == "" || previous.Type != "redirect") {
			siteError(c, errors.New("请填写默认跳转地址或添加路径规则"))
			return
		}
		if in.SSL && !previous.SSL && !a.Config.Cloudflare.Active() {
			siteError(c, errors.New("启用 SSL 前请在 config 中配置 Cloudflare API Token 和源站 IP"))
			return
		}
		client := cloudflare.New(a.Config.Cloudflare, a.Config.PublicIP)
		key := client.SyncKey(in.SSL)
		in.CloudflareSyncKey = key
		needSync := a.Config.Cloudflare.Active() && previous.CloudflareSyncKey != key
		routingChanged := previous.RedirectURL != in.RedirectURL || previous.PreserveQuery != in.PreserveQuery || !slices.EqualFunc(previous.RedirectRules, in.RedirectRules, func(a, b site.RedirectRule) bool {
			return a.Name == b.Name && a.Path == b.Path && a.Target == b.Target && a.PreserveQuery == b.PreserveQuery
		})
		if needSync && id != "" && previous.SSL == in.SSL && routingChanged {
			switch previous.CloudflareSyncKey {
			case "":
				// 升级前的站点沿用已有域名解析。
				needSync = false
			case cloudflareDNSRemoved:
				// 仅编辑跳转时，保留管理员主动移除解析的选择。
				in.CloudflareSyncKey = cloudflareDNSRemoved
				needSync = false
			}
		}
		if needSync {
			in.CloudflareSyncKey = "pending"
		}
		v, e := a.Nginx.Save(c.Request.Context(), id, in)
		if e != nil {
			siteError(c, e)
			return
		}
		c.Set("audit_target", v.PrimaryDomain)
		if !needSync {
			OK(c, v)
			return
		}
		if e := client.Sync(c.Request.Context(), v.PrimaryDomain, v.SSL); e != nil {
			message := fmt.Sprintf("站点已保存，但 Cloudflare 同步失败；请修正后重新保存：%v", e)
			c.Set("audit_error", message)
			c.AbortWithStatusJSON(502, gin.H{"success": false, "data": v, "message": message, "error": gin.H{"code": "CLOUDFLARE_SYNC_FAILED"}})
			return
		}
		if e := a.Sites.SetCloudflareSyncKey(v.ID, key); e != nil {
			message := fmt.Sprintf("站点和 Cloudflare 已保存，同步状态写入失败，请重新保存：%v", e)
			c.Set("audit_error", message)
			c.JSON(500, gin.H{"success": false, "data": v, "message": message, "error": gin.H{"code": "STORAGE_ERROR"}})
			return
		}
		v.CloudflareSyncKey = key
		OK(c, v)
	}
	g.POST("", save)
	g.GET("/dns-cleanups", a.listDNSCleanups)
	g.DELETE("/dns-cleanups/:id", a.retryDNSCleanup)
	g.PUT("/:id", save)
	g.PUT("/:id/redirect-rule", a.changeRedirectRule)
	g.DELETE("/:id/redirect-rule", a.changeRedirectRule)
	g.PUT("/:id/default-redirect", a.changeDefaultRedirect)
	g.DELETE("/:id/default-redirect", a.changeDefaultRedirect)
	g.DELETE("/:id", func(c *gin.Context) {
		a.siteSaveMu.Lock()
		defer a.siteSaveMu.Unlock()
		v, e := a.Sites.Get(c.Param("id"))
		if e != nil {
			siteError(c, e)
			return
		}
		c.Set("audit_target", v.PrimaryDomain)
		if version := c.Query("confirm_version"); version != "" && version != v.UpdatedAt.Format(time.RFC3339Nano) {
			Fail(c, 409, "SITE_CHANGED", errors.New("站点已变更，请刷新后重新确认删除"))
			return
		}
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
		// 先记录移除意图，避免远端请求中断后把解析误判为已同步。
		if e := a.Sites.SetCloudflareSyncKey(v.ID, cloudflareDNSRemoved); e != nil {
			siteError(c, e)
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

// 旧客户端批量编辑路径时可能省略参数选项。按原路径继承，显式 false 仍可关闭。
func decodeSiteInput(c *gin.Context, in *site.Input, previous []site.RedirectRule) bool {
	body := struct {
		*site.Input
		Rules []struct {
			site.RedirectRule
			PreserveQuery *bool `json:"preserve_query"`
		} `json:"redirect_rules"`
	}{Input: in}
	if !Decode(c, &body) {
		return false
	}
	if body.Rules != nil {
		preserved := make(map[string]bool, len(previous))
		for _, rule := range previous {
			preserved[rule.Path] = rule.PreserveQuery
		}
		in.RedirectRules = make([]site.RedirectRule, len(body.Rules))
		for i, item := range body.Rules {
			rule := item.RedirectRule
			rule.PreserveQuery = preserved[rule.Path]
			if item.PreserveQuery != nil {
				rule.PreserveQuery = *item.PreserveQuery
			}
			in.RedirectRules[i] = rule
		}
	}
	return true
}

// 按原路径定位规则，再用最新站点配置落盘，其他行的并发修改会保留。
func (a *App) changeRedirectRule(c *gin.Context) {
	a.siteSaveMu.Lock()
	defer a.siteSaveMu.Unlock()
	s, err := a.Sites.Get(c.Param("id"))
	if err != nil {
		siteError(c, err)
		return
	}
	path := c.Query("path")
	i := slices.IndexFunc(s.RedirectRules, func(rule site.RedirectRule) bool { return rule.Path == path })
	if s.Type != "redirect" || i < 0 {
		Fail(c, 404, "PATH_NOT_FOUND", errors.New("该跳转路径已不存在，请刷新列表"))
		return
	}
	c.Set("audit_target", s.PrimaryDomain+path)
	in := s.Input()
	if c.Request.Method == http.MethodDelete {
		if len(s.RedirectRules) == 1 && s.RedirectURL == "" {
			a.deleteFinalRedirect(c, s)
			return
		}
		in.RedirectRules = slices.Delete(in.RedirectRules, i, i+1)
	} else {
		rule := site.RedirectRule{Name: s.RedirectRules[i].Name, PreserveQuery: s.RedirectRules[i].PreserveQuery}
		if !Decode(c, &rule) {
			return
		}
		rule.SortOrder = s.RedirectRules[i].SortOrder
		in.RedirectRules[i] = rule
	}
	if _, err := a.Nginx.Save(c.Request.Context(), s.ID, in); err != nil {
		siteError(c, err)
		return
	}
	OK(c, nil)
}

// 默认跳转是列表中独立的一行。删除这一行时，只移除兜底跳转。
func (a *App) changeDefaultRedirect(c *gin.Context) {
	a.siteSaveMu.Lock()
	defer a.siteSaveMu.Unlock()
	s, err := a.Sites.Get(c.Param("id"))
	if err != nil {
		siteError(c, err)
		return
	}
	if s.Type != "redirect" || s.RedirectURL == "" {
		Fail(c, 404, "DEFAULT_NOT_FOUND", errors.New("该默认跳转已不存在，请刷新列表"))
		return
	}
	c.Set("audit_target", s.PrimaryDomain)
	in := s.Input()
	if c.Request.Method == http.MethodDelete {
		if len(s.RedirectRules) == 0 {
			Fail(c, 409, "SITE_CHANGED", errors.New("该域名已没有其他路径，请刷新后确认删除站点"))
			return
		}
		in.RedirectURL = ""
	} else {
		body := struct {
			Name          string `json:"name"`
			Target        string `json:"target"`
			PreserveQuery bool   `json:"preserve_query"`
		}{PreserveQuery: s.PreserveQuery}
		if !Decode(c, &body) {
			return
		}
		if body.Target == "" {
			siteError(c, errors.New("请填写跳转目标地址"))
			return
		}
		in.Name, in.RedirectURL = body.Name, body.Target
		in.PreserveQuery = body.PreserveQuery
	}
	if _, err := a.Nginx.Save(c.Request.Context(), s.ID, in); err != nil {
		siteError(c, err)
		return
	}
	OK(c, nil)
}

// 同一域名追加独立站点行，共用 Nginx 配置和已同步的解析。
func (a *App) addRedirectToDomain(c *gin.Context, addition site.Input) bool {
	rows, err := a.Sites.List()
	if err != nil {
		siteError(c, err)
		return true
	}
	for _, s := range rows {
		if !strings.EqualFold(s.PrimaryDomain, addition.PrimaryDomain) {
			continue
		}
		c.Set("audit_target", s.PrimaryDomain)
		if s.Type != "redirect" {
			Fail(c, 409, "SITE_TYPE_CONFLICT", errors.New("该域名已用于静态站点，无法添加跳转"))
			return true
		}
		in := s.Input()
		if len(addition.RedirectRules) == 1 {
			rule := addition.RedirectRules[0]
			c.Set("audit_action", "ADD_SITE_PATH")
			c.Set("audit_target", s.PrimaryDomain+rule.Path)
			in.RedirectRules = append(in.RedirectRules, rule)
		} else {
			if s.RedirectURL != "" {
				Fail(c, 409, "DEFAULT_EXISTS", errors.New("该域名已有默认跳转，请编辑已有站点"))
				return true
			}
			in.Name, in.RedirectURL = addition.Name, addition.RedirectURL
			in.PreserveQuery = addition.PreserveQuery
		}
		v, err := a.Nginx.Save(c.Request.Context(), s.ID, in)
		if err != nil {
			siteError(c, err)
			return true
		}
		OK(c, v)
		return true
	}
	return false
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
