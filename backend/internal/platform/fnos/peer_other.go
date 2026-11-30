//go:build !linux

package fnos

import (
	"errors"
	"net"
)

// peerUID 只在 Linux 上实现；其他系统一律拒绝连接，避免误放行。
func peerUID(net.Conn) (int, error) {
	return -1, errors.New("只支持在 Linux 上读取对端身份")
}
