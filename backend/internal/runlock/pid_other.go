//go:build !unix

package runlock

func getpid() int { return 0 }
