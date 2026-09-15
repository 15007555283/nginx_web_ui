package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"log"
	"net"
	"net/http"
	"nginx_web_ui/internal/api"
	"nginx_web_ui/internal/config"
	"nginx_web_ui/internal/store"
	"nginx_web_ui/internal/update"
	"nginx_web_ui/internal/version"
	"nginx_web_ui/web"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Printf("nginx_web_ui %s\ncommit: %s\nbuilt: %s\n", version.Version, version.Commit, version.BuildTime)
			return
		case "update":
			if err := update.Command(os.Args[2:]); err != nil {
				log.Fatal(err)
			}
			return
		}
	}
	path := flag.String("config", "config.json", "JSON 配置文件")
	showVersion := flag.Bool("version", false, "显示程序版本")
	checkConfig := flag.Bool("check-config", false, "只检查配置与 JSON 数据")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Version)
		return
	}
	cfg, err := config.Load(*path)
	if err != nil {
		log.Fatal(err)
	}
	if *checkConfig {
		if _, err = api.Open(cfg); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err = cfg.InitDirs(); err != nil {
		log.Fatal(err)
	}
	lock, err := store.LockDir(cfg.Storage.DBDir)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	file, err := os.OpenFile(cfg.Log.File, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	log.SetOutput(io.MultiWriter(os.Stderr, file))
	app, err := api.Open(cfg)
	if err != nil {
		log.Fatal(err)
	}
	gin.SetMode(gin.ReleaseMode)
	router := api.New()
	app.Routes(router)
	assets, err := web.Dist()
	if err != nil {
		log.Fatal(err)
	}
	if err = api.Frontend(router, assets); err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port)), Handler: router, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 5 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Print(err)
		}
	}()
	log.Printf("监听 %s", srv.Addr)
	if err = srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
	<-stopped
}
