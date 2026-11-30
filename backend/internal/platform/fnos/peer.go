package fnos

import (
	"log"
	"net"
)

// peerFilter 只放行对端 uid 等于 allowUID 的连接，其他连接直接断开。
type peerFilter struct {
	net.Listener
	allowUID int
}

func (p *peerFilter) Accept() (net.Conn, error) {
	for {
		c, err := p.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uid, err := peerUID(c)
		if err != nil {
			log.Printf("读取连接对端身份失败，已断开：%v", err)
			c.Close()
			continue
		}
		if uid != p.allowUID {
			log.Printf("拒绝 uid=%d 的连接，只接受统一网关（uid=%d）", uid, p.allowUID)
			c.Close()
			continue
		}
		return c, nil
	}
}
