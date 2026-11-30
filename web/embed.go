package web

import (
	"embed"
	"encoding/json"
	"io/fs"
)

//go:embed dist/*
var assets embed.FS

func Assets() fs.FS {
	f, err := fs.Sub(assets, "dist")
	if err != nil {
		panic(err)
	}
	return f
}

//go:embed package.json
var packageJSON []byte

func Version() string {
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(packageJSON, &manifest); err != nil {
		panic(err)
	}
	return manifest.Version
}
