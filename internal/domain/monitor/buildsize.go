package monitor

import (
	"errors"
	"fmt"
)

// BuildSize is one build's size summary, as the CLI's analysis uploads it (ADR-0055).
type BuildSize struct {
	Format     string     `json:"format"`
	Download   int64      `json:"download"`
	Install    int64      `json:"install"`
	Categories []SizePart `json:"categories"`
	Files      []SizePart `json:"files"`
}

// SizePart is a category's or a file's size.
type SizePart struct {
	Name     string `json:"name"`
	Download int64  `json:"download"`
	Install  int64  `json:"install"`
}

// maxBuildBytes bounds any size: 16 GiB, past any store's limit.
const maxBuildBytes = 16 << 30

// CleanBuildSize checks a summary: a known format, sizes from 0 to 16 GiB, at most 20 categories and 50 files with
// names of 1 to 512 bytes.
func CleanBuildSize(b BuildSize) (BuildSize, error) {
	if b.Format != "apk" && b.Format != "aab" && b.Format != "ipa" {
		return b, errors.New("format is apk, aab or ipa")
	}
	if len(b.Categories) > 20 || len(b.Files) > 50 {
		return b, errors.New("at most 20 categories and 50 files")
	}
	ok := func(n, m int64) bool { return n >= 0 && m >= 0 && n <= maxBuildBytes && m <= maxBuildBytes }
	if !ok(b.Download, b.Install) {
		return b, errors.New("sizes are 0 to 16 GiB")
	}
	for _, list := range [][]SizePart{b.Categories, b.Files} {
		for i := range list {
			if list[i].Name = clean(list[i].Name, 512); list[i].Name == "" || !ok(list[i].Download, list[i].Install) {
				return b, fmt.Errorf("%q: a name of 1 to 512 bytes and sizes of 0 to 16 GiB", list[i].Name)
			}
		}
	}
	if b.Categories == nil {
		b.Categories = []SizePart{}
	}
	if b.Files == nil {
		b.Files = []SizePart{}
	}
	return b, nil
}
