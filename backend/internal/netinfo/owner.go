// Package netinfo 提供端口占用者反查（Linux 走 /proc，其它平台返回空）。
//
// 用途：站点端口冲突时告诉用户“被谁占用”，而不是只报一句 bind: address already in use。
package netinfo

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// PortOwner 返回监听该端口的进程名与 pid，形如 "nginx (1234)"；查不到返回空串。
func PortOwner(port int) string {
	if runtime.GOOS != "linux" {
		return ""
	}
	inode, err := socketInode(port)
	if err != nil || inode == "" {
		return ""
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid := e.Name()
		fdDir := filepath.Join("/proc", pid, "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			if strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]") != inode {
				continue
			}
			name := strings.TrimSpace(readFile(filepath.Join("/proc", pid, "comm")))
			if name == "" {
				name = "pid " + pid
			}
			return name + " (pid " + pid + ")"
		}
	}
	return ""
}

// Probe 尝试绑定一次；返回 nil 表示端口可被本机监听。
// 注意：端口已被本应用自己监听时这里也会失败，调用方应先排除自身占用的端口。
func Probe(port int) error {
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err == nil {
		ln.Close()
	}
	return err
}

func socketInode(port int) (string, error) {
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 10 {
				continue
			}
			parts := strings.Split(fields[1], ":")
			if len(parts) != 2 {
				continue
			}
			p, err := strconv.ParseInt(parts[1], 16, 32)
			if err != nil || int(p) != port {
				continue
			}
			if fields[3] != "0A" { // 0A = LISTEN
				continue
			}
			return fields[9], nil
		}
	}
	return "", errors.New("not found")
}

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}
