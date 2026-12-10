//go:build unix

package runlock

import (
	"errors"
	"os"
	"syscall"
)

// Lock 是持有中的单实例锁。
type Lock struct{ f *os.File }

// Acquire 尝试获取独占锁；已被其它进程持有时返回 ErrHeld。
// 进程退出（含被 kill -9）时内核自动释放，不会留下死锁。
func Acquire(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrHeld
		}
		return nil, err
	}
	// 把当前 pid 写进去，方便现场 `cat run.lock` 看是谁在跑
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(pidString()), 0)
	return &Lock{f: f}, nil
}

// Release 释放锁。
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	return l.f.Close()
}
