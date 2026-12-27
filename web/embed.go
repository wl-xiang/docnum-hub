package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFiles embed.FS

// DistFS 返回前端构建产物根目录。
func DistFS() (fs.FS, error) {
	return fs.Sub(distFiles, "dist")
}
