package webui

import (
	"embed"
	"errors"
	"io/fs"
	"path"
	"strings"
	"sync"
)

// The build script mirrors dist/public into this directory immediately before
// compiling Go binaries. Generated files are ignored by git; the placeholder
// keeps the embed pattern valid in clean checkouts and test runs.
//
//go:embed all:assets
var embeddedFiles embed.FS

type Assets struct {
	fsys     fs.FS
	manifest map[string]struct{}
}

var (
	embeddedOnce   sync.Once
	embeddedAssets *Assets
)

func embedded() *Assets {
	embeddedOnce.Do(func() {
		sub, err := fs.Sub(embeddedFiles, "assets")
		if err != nil {
			embeddedAssets = newEmptyAssets()
			return
		}
		embeddedAssets = NewAssets(sub)
	})
	return embeddedAssets
}

func EmbeddedAssets() *Assets {
	return embedded()
}

func HasEmbeddedShell() bool {
	return embedded().Has("index.html")
}

func NewAssets(fsys fs.FS) *Assets {
	assets := &Assets{
		fsys:     fsys,
		manifest: make(map[string]struct{}),
	}
	if fsys == nil {
		return assets
	}
	_ = fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		assets.manifest[name] = struct{}{}
		return nil
	})
	return assets
}

func newEmptyAssets() *Assets {
	return &Assets{manifest: make(map[string]struct{})}
}

func (a *Assets) Has(name string) bool {
	if a == nil {
		return false
	}
	clean := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if clean == "." {
		clean = ""
	}
	_, ok := a.manifest[clean]
	return ok
}

func (a *Assets) ReadFile(name string) ([]byte, error) {
	if a == nil || a.fsys == nil {
		return nil, errors.New("asset filesystem is unavailable")
	}
	clean := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	return fs.ReadFile(a.fsys, clean)
}
