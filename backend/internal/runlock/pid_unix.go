//go:build unix

package runlock

import "os"

func getpid() int { return os.Getpid() }
