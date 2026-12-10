// Package webui 嵌入前端构建产物。构建脚本会先把 frontend/dist 复制到本目录的 dist 下。
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

// FS 返回前端文件，根目录对应 frontend/dist。
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
