//go:build !unix

package runlock

// Lock 在非 Unix 平台是空实现：本地调试不涉及多实例守护。
type Lock struct{}

// Acquire 在非 Unix 平台直接成功。
func Acquire(path string) (*Lock, error) { return &Lock{}, nil }

// Release 无操作。
func (l *Lock) Release() error { return nil }
