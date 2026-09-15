package api

import (
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"log"
)

func New() *gin.Engine {
	r := gin.New()
	r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) {
		log.Printf("请求异常 method=%s route=%s", c.Request.Method, c.FullPath())
		Fail(c, 500, "INTERNAL_ERROR", errors.New("服务内部错误，请查看应用日志"))
	}))
	_ = r.SetTrustedProxies(nil)
	r.GET("/api/health", func(c *gin.Context) { OK(c, gin.H{"status": "ok"}) })
	return r
}
func OK(c *gin.Context, data any) { c.JSON(200, gin.H{"success": true, "data": data, "message": ""}) }
func Fail(c *gin.Context, status int, code string, err error) {
	c.Set("audit_error", err.Error())
	c.AbortWithStatusJSON(status, gin.H{"success": false, "data": nil, "message": err.Error(), "error": gin.H{"code": code, "detail": err.Error()}})
}
