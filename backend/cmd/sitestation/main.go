package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"sitestation/internal/engine"
	"sitestation/internal/platform/fnos"
	"sitestation/internal/server"
	"sitestation/internal/store"
)

// 构建时用 -ldflags -X 注入；buildTime 为 UTC RFC 3339，go run 时为空。
// channel 是发布渠道：商店版为 store，由商店负责更新；其他为空。
var (
	version   = "dev"
	buildTime = ""
	channel   = ""
)

func main() {
	showVersion := flag.Bool("version", false, "显示版本号后退出")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	p, err := fnos.New()
	if err != nil {
		log.Fatal(err)
	}
	if err := run(p); err != nil {
		p.ReportStartupError(err)
		log.Fatal(err)
	}
	log.Print("已停止")
}

func run(p *fnos.FnOS) error {
	log.Printf("sitestation %s 启动", version)
	st, err := store.New(p.DataDir())
	if err != nil {
		return fmt.Errorf("准备数据目录失败：%w", err)
	}
	eng, err := engine.New(filepath.Join(p.DataDir(), "home"))
	if err != nil {
		return fmt.Errorf("准备 Caddy 运行环境失败：%w", err)
	}
	srv, err := server.New(p, st, eng, version, buildTime, channel)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return srv.Run(ctx)
}
