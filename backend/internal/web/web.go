package web

import (
	"embed"
	"io/fs"
)

// The Vite build writes into dist/, which is embedded in the Go executable.
//
//go:embed all:dist
var assets embed.FS

func FS() fs.FS {
	static, err := fs.Sub(assets, "dist")
	if err != nil {
		panic(err)
	}
	return static
}
