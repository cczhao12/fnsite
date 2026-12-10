// 命令入口：fnsite run|admin|core|version|doctor
//
// 进程模型（对应委托书 4.1「管理面与转发面分离」）：
//
//	run   监督进程：分别拉起 core 与 admin，崩了自动重启（有退避）
//	admin 控制面：app.sock 上的管理 API、ACME、状态与密钥
//	core  数据面：监听用户端口，进程内跑 Caddy，只读证书文件
//
// 三者同一个二进制、同一个非 root uid；core 与 admin 只经 core.sock（0600）通信。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"fnsite/internal/acme"
	"fnsite/internal/admin"
	"fnsite/internal/core"
	"fnsite/internal/platform"
	"fnsite/internal/platform/dev"
	"fnsite/internal/platform/fnos"
	"fnsite/internal/procguard"
	"fnsite/internal/runlock"
	"fnsite/internal/secret"
	"fnsite/internal/store"
	"fnsite/internal/webui"
)

// 构建期注入（见 scripts/build.sh 的 -ldflags）。
var (
	version   = "dev"
	buildTime = "unknown"
	commit    = "unknown"
	channel   = ""
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "version", "--version", "-v":
		fmt.Printf("fnSite %s\n  build   %s\n  commit  %s\n  channel %s\n", version, buildTime, commit, channel)
	case "doctor":
		doctor()
	case "run":
		err = run(ctx)
	case "admin":
		procguard.WatchParent(ctx)
		err = runAdmin(ctx, os.Args[2:])
	case "core":
		procguard.WatchParent(ctx)
		err = runCore(ctx, os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误："+err.Error())
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `fnSite - fnOS 原生 HTTPS 网关

用法：
  fnsite run                  启动 core 与 admin（由 fpk 启停脚本调用）
  fnsite admin [--data 目录] [--addr 127.0.0.1:8787]
                              只启动控制面（--addr 仅本地调试用）
  fnsite core  [--data 目录]   只启动数据面
  fnsite version              打印版本
  fnsite doctor               打印运行环境自检信息
`)
}

// ---- 监督进程 ----
//
// core 与 admin 各自独立监督：一个挂掉只重启它自己，避免「管理面小故障把正在服务的站点一起拉停」。
// 失败退避 1s→2s→…→60s，连续失败超过 3 次会打印一次排障提示；稳定运行 60s 后退避重置。
func run(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位自身可执行文件：%w", err)
	}

	// 单实例锁：fnOS 的启停脚本若误判「没在运行」会重复 start，
	// 这里兜住，绝不叠加第二套 core/admin。
	dir, err := resolveDataDir("")
	if err != nil {
		return err
	}
	lock, err := runlock.Acquire(filepath.Join(dir, "run.lock"))
	if err != nil {
		if errors.Is(err, runlock.ErrHeld) {
			fmt.Fprintln(os.Stderr, "[fnsite] 已有实例在运行（run.lock 被占用），本次启动忽略")
			return nil
		}
		return fmt.Errorf("获取单实例锁失败：%w", err)
	}
	defer lock.Release()

	var wg sync.WaitGroup
	var mu sync.Mutex
	children := map[string]*os.Process{}

	stopAll := func() {
		mu.Lock()
		defer mu.Unlock()
		for name, p := range children {
			if p != nil {
				_ = p.Signal(syscall.SIGTERM)
				_ = name
			}
		}
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		supervise(ctx, self, "core", children, &mu)
	}()
	// 让数据面先把端口绑上，再起控制面
	select {
	case <-ctx.Done():
		stopAll()
		wg.Wait()
		return nil
	case <-time.After(800 * time.Millisecond):
	}
	supervise(ctx, self, "admin", children, &mu)

	stopAll()
	// 给子进程 5 秒优雅退出，超时强杀
	done := make(chan struct{})
	go func() { time.Sleep(5 * time.Second); close(done) }()
	wg.Wait()
	return nil
}

func supervise(ctx context.Context, self, name string, children map[string]*os.Process, mu *sync.Mutex) {
	backoff := time.Second
	fails := 0
	for {
		if ctx.Err() != nil {
			return
		}
		cmd := exec.Command(self, name)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		started := time.Now()
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "[fnsite] 启动 %s 失败：%v\n", name, err)
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		mu.Lock()
		children[name] = cmd.Process
		mu.Unlock()
		fmt.Fprintf(os.Stderr, "[fnsite] 已启动 %s（pid %d）\n", name, cmd.Process.Pid)

		waitErr := cmd.Wait()

		mu.Lock()
		children[name] = nil
		mu.Unlock()

		if ctx.Err() != nil {
			return
		}
		ran := time.Since(started)
		if ran > time.Minute {
			backoff = time.Second
			fails = 0
		} else {
			fails++
		}
		fmt.Fprintf(os.Stderr, "[fnsite] %s 已退出（运行 %s，%v），%s 后重启\n",
			name, ran.Round(time.Second), waitErr, backoff)
		if fails == 3 {
			fmt.Fprintf(os.Stderr, "[fnsite] %s 连续快速退出，排障建议：\n"+
				"  1) 端口是否被旧服务占用：ss -ltnp | grep -E ':(80|443)\\b'\n"+
				"  2) 数据目录与日志权限：ls -ld /vol1/@appdata/fnsite /vol1/@appdata/fnsite/logs\n"+
				"  3) 管理 socket 是否被占：ls -l /vol1/@appcenter/fnsite/app.sock\n"+
				"  4) 上面几行应该有带「错误：」的那条真正原因\n", name)
		}
		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff)
	}
}

func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > time.Minute {
		d = time.Minute
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// ---- 控制面 ----

func runAdmin(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("admin", flag.ExitOnError)
	dataDir := fl.String("data", "", "数据目录（默认取 TRIM_PKGVAR，再退回 ./data）")
	addr := fl.String("addr", "", "本地调试监听地址，例如 127.0.0.1:8787")
	_ = fl.Parse(args)

	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		return err
	}
	st, err := store.New(dir, sec)
	if err != nil {
		return err
	}
	plat, err := platformFor(dir, *addr)
	if err != nil {
		return err
	}
	newACME := func(email string, staging bool) (*acme.Manager, error) {
		return acme.New(acme.Options{
			CertRoot:  st.CertsDir(),
			Email:     email,
			Staging:   staging,
			UserAgent: "fnsite/" + version,
			Secrets:   sec,
		})
	}
	srv, err := admin.New(admin.Config{
		Store:   st,
		Secrets: sec,
		NewACME: newACME,
		Plat:    plat,
		Core:    &core.Client{Path: coreEndpoint(dir)},
		UI:      webui.FS(),
		Version: version,
	})
	if err != nil {
		return err
	}

	ln, err := plat.Listen()
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	srv.StartBackground(ctx)
	// 若设置里开着本机 agent 接口，跟着启动（关闭时不会占用端口）
	srv.AgentReconcile(ctx)
	defer srv.StopAgent()

	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// ---- 数据面 ----

func runCore(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("core", flag.ExitOnError)
	dataDir := fl.String("data", "", "数据目录（默认取 TRIM_PKGVAR，再退回 ./data）")
	_ = fl.Parse(args)

	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		return err
	}
	st, err := store.New(dir, sec)
	if err != nil {
		return err
	}
	return core.Run(ctx, st, coreEndpoint(dir))
}

// coreEndpoint 返回 core 的控制通道地址：生产是 unix socket，本地调试可用 TCP。
func coreEndpoint(dir string) string {
	if v := os.Getenv("FNSITE_CORE_ADDR"); v != "" {
		return v
	}
	return filepath.Join(dir, "core.sock")
}

// ---- 环境探测 ----

func resolveDataDir(flagVal string) (string, error) {
	if flagVal != "" {
		return filepath.Abs(flagVal)
	}
	if v := os.Getenv("TRIM_PKGVAR"); v != "" {
		return v, nil
	}
	return filepath.Abs("./data")
}

// platformFor 优先用 fnOS 网关实现；没有 fnOS 环境变量时退回开发实现。
func platformFor(dir, addr string) (platform.Platform, error) {
	if os.Getenv("TRIM_APPDEST") != "" {
		return fnos.New()
	}
	return dev.New(addr, dir)
}

// doctor 用于现场排障：把“我们依赖的平台事实”一次性打出来。
func doctor() {
	fmt.Printf("fnSite %s (commit %s, built %s)\n\n", version, buildTime, commit)
	for _, k := range []string{
		"TRIM_APPNAME", "TRIM_APPDEST", "TRIM_PKGVAR", "TRIM_PKGMETA",
		"TRIM_USERNAME", "TRIM_GROUPNAME", "TRIM_DATA_SHARE_PATHS", "TRIM_TEMP_LOGFILE",
	} {
		v := os.Getenv(k)
		if v == "" {
			v = "(未设置)"
		}
		fmt.Printf("%-22s %s\n", k+":", v)
	}
	fmt.Printf("%-22s %d\n", "uid:", os.Getuid())
}
