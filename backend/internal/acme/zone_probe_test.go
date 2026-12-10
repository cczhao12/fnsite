//go:build probe

package acme

import (
	"context"
	"fmt"
	"testing"
)

// TestZoneProbe 现场诊断用：go test -tags probe ./internal/acme -run TestZoneProbe -v
// 打印每个候选区域名的 SOA 探测结果。
func TestZoneProbe(t *testing.T) {
	hosts := []string{
		"_acme-challenge.cczhao12.cc.cd",
		"_fnsite-selftest.cczhao12.cc.cd",
		"_fnsite-selftest._fnsite-selftest.cczhao12.cc.cd",
		"cczhao12.cc.cd",
	}
	for _, h := range hosts {
		zone, err := findZone(context.Background(), h, defaultResolvers)
		fmt.Printf("%-52s -> zone=%q err=%v\n", h, zone, err)
	}
}
