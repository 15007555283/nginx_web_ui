package api

import (
	"errors"
	"github.com/gin-gonic/gin"
	"io/fs"
	"net/http"
	"strings"
)

func Frontend(r *gin.Engine, files fs.FS) error {
	index, e := fs.ReadFile(files, "index.html")
	if e != nil {
		return e
	}
	server := http.FileServer(http.FS(files))
	r.NoRoute(func(c *gin.Context) {
		if c.Request.URL.Path == "/api" || strings.HasPrefix(c.Request.URL.Path, "/api/") {
			Fail(c, 404, "NOT_FOUND", errors.New("接口不存在"))
			return
		}
		if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
			Fail(c, 405, "METHOD_NOT_ALLOWED", errors.New("不支持的请求方法"))
			return
		}
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
		name := strings.TrimPrefix(c.Request.URL.Path, "/")
		if name != "" && fs.ValidPath(name) {
			info, err := fs.Stat(files, name)
			if err == nil && !info.IsDir() {
				server.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		if strings.HasPrefix(name, "assets/") {
			Fail(c, 404, "NOT_FOUND", errors.New("静态资源不存在"))
			return
		}
		if c.Request.Method == "HEAD" {
			c.Header("Content-Type", "text/html; charset=utf-8")
			c.Status(200)
			return
		}
		c.Data(200, "text/html; charset=utf-8", index)
	})
	return nil
}
