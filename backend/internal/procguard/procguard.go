// Package procguard 负责「子进程不要变成孤儿」。
//
// 背景：现场出现过 run 被平台 kill 掉、但 core/admin 还在跑的情况，
// 结果反复启停叠出 4 套进程（core.sock 被老 core 占着、443 却是新 core 在服务）。
//
// 为什么不用 PR_SET_PDEATHSIG：它是「父线程」退出时触发，而 Go 的 goroutine 会在多个
// M 之间迁移，父进程里调 fork/exec 的那个线程可能先退出，导致子进程被误杀或该杀没杀。
// 这里改用轮询 getppid：父进程消失后 ppid 会被 init/subreaper 接管（变成 1 或别的值），
// 一旦发现与启动时不一致就自尽。简单、可预测、跨平台。
package procguard

import (
	"context"
	"os"
	"time"
)

// WatchParent 在 ctx 结束或父进程消失时让当前进程退出。
//
// 只应在「被 run 拉起的子进程」里调用（core / admin），别在用户直接执行的命令里用。
func WatchParent(ctx context.Context) {
	ppid := os.Getppid()
	if ppid <= 1 {
		// 一开始就是被收养的孤儿：没有父可依附，直接退出，避免叠加
		os.Exit(0)
	}
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if os.Getppid() != ppid {
				os.Exit(0)
			}
		}
	}()
}
