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
	"runtime/debug"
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
	// 常驻进程默认 GOGC=100（堆长到存活对象的 2 倍），对「配好就不动」的网关没意义。
	// 调到 50：实测级收益是每个进程少几 MB～十几 MB，代价是 GC 更频繁（CPU 仍是 0% 量级）。
	// 也可用环境变量覆盖，便于现场对比。
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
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
		err = run(ctx, os.Args[2:])
	case "admin":
		if os.Getenv("FNSITE_CHILD") == "1" {
			procguard.WatchParent(ctx)
		}
		err = runAdmin(ctx, os.Args[2:])
	case "core":
		if os.Getenv("FNSITE_CHILD") == "1" {
			procguard.WatchParent(ctx)
		}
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
// 失败退避 1s→2s→…→60s，稳定运行 60s 后重置；连续 3 次快速退出打印一次排障提示。
//
// 关键：不能用 cmd.Wait() 直接阻塞在循环里——那样 ctx 被取消（收到停止信号）时，
// 监督进程会卡在 Wait 上，既发不出信号给子进程、又退不出来，父子互相死等。
// 所以 Wait 放到 goroutine，循环用 select 同时等「子进程退出」与「ctx 结束」。
func run(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("run", flag.ExitOnError)
	dataDir := fl.String("data", "", "数据目录（生产取 TRIM_PKGVAR；本地调试可指定）")
	addr := fl.String("addr", "", "本地调试时的管理面监听地址，例如 127.0.0.1:18899")
	_ = fl.Parse(args)

	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位自身可执行文件：%w", err)
	}
	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	// 单实例锁：启停脚本若误判「没在运行」会重复 start，这里兜住。
	lock, err := runlock.Acquire(filepath.Join(dir, "run.lock"))
	if err != nil {
		if errors.Is(err, runlock.ErrHeld) {
			fmt.Fprintln(os.Stderr, "[fnsite] 已有实例在运行（run.lock 被占用），本次启动忽略")
			return nil
		}
		return fmt.Errorf("获取单实例锁失败：%w", err)
	}
	defer lock.Release()

	// 结构：本进程 = 管理面(admin) + core 的监督者；core 单独进程，只做转发。
	// 这样比「run 再拉 admin」少一个 Go 运行时（现场实测约 37MB），
	// 也少一层「父进程被强杀后留孤儿」的链路。
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		supervise(ctx, self, "core")
	}()

	// 让数据面先把端口绑上，再开管理 API
	select {
	case <-ctx.Done():
		wg.Wait()
		return nil
	case <-time.After(800 * time.Millisecond):
	}

	err = serveAdmin(ctx, dir, *addr)
	wg.Wait()
	return err
}

func supervise(ctx context.Context, self, name string) {
	backoff := time.Second
	fails := 0
	for {
		if ctx.Err() != nil {
			return
		}
		cmd := exec.Command(self, name)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		// 只有被监督者拉起的子进程才挂父进程看护；手动执行 fnsite admin 不受影响
		cmd.Env = append(os.Environ(), "FNSITE_CHILD=1")
		started := time.Now()
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "[fnsite] 启动 %s 失败：%v\n", name, err)
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		fmt.Fprintf(os.Stderr, "[fnsite] 已启动 %s（pid %d）\n", name, cmd.Process.Pid)

		waitCh := make(chan error, 1)
		go func() { waitCh <- cmd.Wait() }()

		var waitErr error
		select {
		case waitErr = <-waitCh:
			// 子进程自己退出了，走重启逻辑
		case <-ctx.Done():
			// 收到停止信号：先礼后兵，然后把 waitCh 收掉再返回
			fmt.Fprintf(os.Stderr, "[fnsite] 收到停止信号，正在停止 %s（pid %d）\n", name, cmd.Process.Pid)
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-waitCh:
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				<-waitCh
			}
			return
		}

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
	return serveAdmin(ctx, dir, *addr)
}

// serveAdmin 是控制面的实体（run 与 admin 两个入口共用）。
func serveAdmin(ctx context.Context, dir, addr string) error {
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		return err
	}
	st, err := store.New(dir, sec)
	if err != nil {
		return err
	}
	plat, err := platformFor(dir, addr)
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

// platformFor 选择平台实现。
//
// 安全要求：**绝不静默退化成「无鉴权的开发模式」**。
// 开发实现不做任何身份校验（它假设只有本机开发者会用），一旦在正式安装里被误用，
// 等于把管理 API 裸奔出去。所以只有显式 --addr 或 FNSITE_DEV=1 时才允许。
func platformFor(dir, addr string) (platform.Platform, error) {
	if os.Getenv("TRIM_APPDEST") != "" {
		return fnos.New()
	}
	if addr == "" && os.Getenv("FNSITE_DEV") != "1" {
		return nil, errors.New("缺少 fnOS 环境变量（TRIM_APPDEST），且未显式启用开发模式。" +
			"本地调试请加 --addr 127.0.0.1:8787 或设置 FNSITE_DEV=1")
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
