package runlock

import (
	"errors"
	"strconv"
)

// ErrHeld 表示锁已被其它进程持有（已有实例在运行）。
var ErrHeld = errors.New("已有实例在运行")

func pidString() string { return strconv.Itoa(osGetpid()) }

func osGetpid() int { return getpid() }
