package api

import (
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/url"
	"nginx_web_ui/internal/audit"
	"nginx_web_ui/internal/auth"
	"nginx_web_ui/internal/config"
	"nginx_web_ui/internal/nginx"
	"nginx_web_ui/internal/site"
	"nginx_web_ui/internal/store"
	"path/filepath"
	"sync"
	"time"
)

type App struct {
	siteSaveMu sync.Mutex
	Config     config.Config
	Auth       *auth.Service
	Sites      *site.Service
	Nginx      *nginx.Manager
	Audit      *audit.Service
}

func Open(cfg config.Config) (*App, error) {
	users := store.New[auth.User](filepath.Join(cfg.Storage.DBDir, "users.json"))
	if _, e := users.Load(); e != nil {
		return nil, e
	}
	sites := store.New[site.Site](filepath.Join(cfg.Storage.DBDir, "sites.json"))
	if _, e := sites.Load(); e != nil {
		return nil, e
	}
	app := &App{Config: cfg, Auth: auth.New(users, time.Duration(cfg.Session.ExpireHours)*time.Hour), Sites: site.New(sites)}
	app.Nginx = nginx.New(cfg, app.Sites, nginx.CommandRunner{})
	logs := store.New[audit.Entry](filepath.Join(cfg.Storage.DBDir, "audit_logs.json"))
	if _, e := logs.Load(); e != nil {
		return nil, e
	}
	app.Audit = &audit.Service{Rows: logs}
	return app, nil
}
func Decode(c *gin.Context, v any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	d := json.NewDecoder(c.Request.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		Fail(c, 400, "INVALID_REQUEST", errors.New("请求 JSON 格式或字段无效"))
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		Fail(c, 400, "INVALID_REQUEST", errors.New("请求包含多余内容"))
		return false
	}
	return true
}
func CSRF(c *gin.Context) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Cache-Control", "no-store")
	if c.Request.Method != "GET" && c.Request.Method != "HEAD" && c.Request.Method != "OPTIONS" {
		origin := c.GetHeader("Origin")
		valid := c.GetHeader("X-Requested-With") == "nginx-web-ui"
		if origin != "" {
			u, e := url.Parse(origin)
			valid = valid && e == nil && u.Host == c.Request.Host && (u.Scheme == "http" || u.Scheme == "https")
		}
		if !valid {
			Fail(c, 403, "CSRF_REJECTED", errors.New("请求来源校验失败"))
			return
		}
	}
	c.Next()
}
func (a *App) cookie(c *gin.Context, value string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: "nginx_session", Value: value, Path: "/", HttpOnly: true, Secure: a.Config.Session.Secure, SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func (a *App) Require(c *gin.Context) {
	token, _ := c.Cookie("nginx_session")
	u, e := a.Auth.Resolve(token)
	if e != nil {
		if errors.Is(e, auth.ErrUnauthorized) {
			Fail(c, 401, "UNAUTHORIZED", auth.ErrUnauthorized)
		} else {
			Fail(c, 500, "STORAGE_ERROR", e)
		}
		return
	}
	u = a.userPermissions(u, u)
	c.Set("user", u)
	c.Next()
}
func current(c *gin.Context) auth.PublicUser { return c.MustGet("user").(auth.PublicUser) }
func (a *App) Routes(r *gin.Engine) {
	r.Use(a.auditMiddleware, CSRF, authLimit())
	a.siteRoutes(r)
	a.nginxRoutes(r)
	a.versionRoutes(r)
	a.auditRoutes(r)
	r.GET("/api/system/status", func(c *gin.Context) {
		users, e := a.Auth.List()
		if e != nil {
			Fail(c, 500, "STORAGE_ERROR", e)
			return
		}
		OK(c, gin.H{"initialized": len(users) > 0, "cloudflare_enabled": a.Config.Cloudflare.Active()})
	})
	r.POST("/api/auth/init", func(c *gin.Context) {
		var in struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if !Decode(c, &in) {
			return
		}
		u, e := a.Auth.Create(in.Username, in.Password, true)
		if e != nil {
			Fail(c, 400, "INIT_FAILED", e)
			return
		}
		c.Set("audit_target", u.Username)
		OK(c, u)
	})
	r.POST("/api/auth/login", func(c *gin.Context) {
		var in struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if !Decode(c, &in) {
			return
		}
		token, u, e := a.Auth.Login(in.Username, in.Password)
		if e != nil {
			Fail(c, 401, "LOGIN_FAILED", e)
			return
		}
		u = a.userPermissions(u, u)
		c.Set("user", u)
		a.cookie(c, token, a.Config.Session.ExpireHours*3600)
		c.Set("audit_target", u.Username)
		OK(c, u)
	})
	g := r.Group("/api", a.Require)
	g.GET("/auth/me", func(c *gin.Context) { OK(c, current(c)) })
	g.POST("/auth/logout", func(c *gin.Context) {
		token, _ := c.Cookie("nginx_session")
		a.Auth.Logout(token)
		a.cookie(c, "", -1)
		OK(c, nil)
	})
	g.GET("/users", func(c *gin.Context) {
		u, e := a.Auth.List()
		if e != nil {
			Fail(c, 500, "STORAGE_ERROR", e)
			return
		}
		for i := range u {
			u[i] = a.userPermissions(u[i], current(c))
		}
		OK(c, u)
	})
	g.POST("/users", func(c *gin.Context) {
		if a.Config.UserAdmin == "" || current(c).Username != a.Config.UserAdmin {
			Fail(c, 403, "FORBIDDEN", errors.New("当前账户无权新增用户"))
			return
		}
		var in struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if !Decode(c, &in) {
			return
		}
		u, e := a.Auth.Create(in.Username, in.Password, false)
		if e != nil {
			Fail(c, 400, "CREATE_USER_FAILED", e)
			return
		}
		c.Set("audit_target", u.Username)
		OK(c, u)
	})
	g.DELETE("/users/:id", func(c *gin.Context) {
		if !a.canManageUser(c) {
			return
		}
		if e := a.Auth.Delete(c.Param("id")); e != nil {
			Fail(c, 400, "DELETE_USER_FAILED", e)
			return
		}
		OK(c, nil)
	})
	change := func(self bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			if !self && !a.canManageUser(c) {
				return
			}
			var in struct {
				Password    string `json:"password"`
				OldPassword string `json:"old_password"`
			}
			if !Decode(c, &in) {
				return
			}
			id := c.Param("id")
			if self {
				id = current(c).ID
			}
			if e := a.Auth.ChangePassword(id, in.OldPassword, in.Password, self); e != nil {
				Fail(c, 400, "CHANGE_PASSWORD_FAILED", e)
				return
			}
			OK(c, nil)
		}
	}
	g.PUT("/users/:id/password", change(false))
	g.PUT("/account/password", change(true))
}

// 防止通过重置密码或删除重建接管唯一有新增权限的账户。
func (a *App) canManageUser(c *gin.Context) bool {
	if a.Config.UserAdmin != "" && current(c).Username == a.Config.UserAdmin {
		return true
	}
	users, err := a.Auth.List()
	if err != nil {
		Fail(c, 500, "STORAGE_ERROR", err)
		return false
	}
	for _, user := range users {
		if user.ID == c.Param("id") && user.Username == a.Config.UserAdmin {
			Fail(c, 403, "FORBIDDEN", errors.New("当前账户无权管理该用户"))
			return false
		}
	}
	return true
}

func (a *App) userPermissions(user, actor auth.PublicUser) auth.PublicUser {
	owner := a.Config.UserAdmin
	user.CanCreateUsers = owner != "" && user.ID == actor.ID && actor.Username == owner
	user.CanManage = owner != "" && actor.Username == owner || user.Username != owner
	return user
}
