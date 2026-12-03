package caddycfg

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
)

// 静态目录站点的目录列表页，替换 Caddy 自带的模板（英文、带 Caddy 标识）。
// Caddy 只能从文件读模板，所以启动时写到数据目录。
//
//go:embed browse.html
var browseTemplate []byte

// 模板里用 ph "http.vars.sitestation_readme" 读取
const readmeVar = "sitestation_readme"

func browseTemplatePath(storageDir string) string {
	return filepath.Join(storageDir, "browse.html")
}

// WriteBrowseTemplate 内容没变时不重写。
func WriteBrowseTemplate(storageDir string) error {
	p := browseTemplatePath(storageDir)
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, browseTemplate) {
		return nil
	}
	if err := os.MkdirAll(storageDir, 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, browseTemplate, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
