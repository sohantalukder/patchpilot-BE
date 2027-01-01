// Package buildsize summarises an Android or iOS build archive (.apk, .aab or .ipa, all zip files) on the
// customer's machine (ADR-0055): the download size (compressed entries), the install size (uncompressed entries),
// the size of each category and the largest files. Only the summary is uploaded.
package buildsize

import (
	"archive/zip"
	"cmp"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
)

// MaxFiles is how many of the largest files a summary names.
const MaxFiles = 50

// Part is a category's or a file's size.
type Part struct {
	Name     string `json:"name"`
	Download int64  `json:"download"`
	Install  int64  `json:"install"`
}

// Summary is what is uploaded for one build.
type Summary struct {
	Format     string `json:"format"`
	Download   int64  `json:"download"`
	Install    int64  `json:"install"`
	Categories []Part `json:"categories"`
	Files      []Part `json:"files"`
}

// Analyze reads the archive's entries; format is apk, aab or ipa, from the file name.
func Analyze(r io.ReaderAt, size int64, name string) (Summary, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return Summary{}, errors.New("not a zip archive: give an .apk, .aab or .ipa")
	}
	s := Summary{Format: strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")}
	var categorize func(string) string
	switch s.Format {
	case "apk", "aab":
		categorize = android
	case "ipa":
		categorize = ios(z.File)
	default:
		return Summary{}, errors.New("the file must be an .apk, .aab or .ipa")
	}
	cats := map[string]*Part{}
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		down, inst := int64(f.CompressedSize64), int64(f.UncompressedSize64)
		s.Download += down
		s.Install += inst
		c := categorize(f.Name)
		if cats[c] == nil {
			cats[c] = &Part{Name: c}
		}
		cats[c].Download += down
		cats[c].Install += inst
		s.Files = append(s.Files, Part{Name: f.Name, Download: down, Install: inst})
	}
	if len(s.Files) == 0 {
		return Summary{}, errors.New("the archive is empty")
	}
	for _, c := range cats {
		s.Categories = append(s.Categories, *c)
	}
	bySize := func(a, b Part) int { return cmp.Or(cmp.Compare(b.Download, a.Download), cmp.Compare(a.Name, b.Name)) }
	slices.SortFunc(s.Categories, bySize)
	slices.SortFunc(s.Files, bySize)
	s.Files = s.Files[:min(len(s.Files), MaxFiles)]
	return s, nil
}

// android names an APK or AAB entry's category; an AAB's module folder (base/, a feature's name) is skipped.
func android(name string) string {
	if strings.HasSuffix(name, "/libflutter.so") || strings.HasSuffix(name, "/libapp.so") || strings.Contains(name, "flutter_assets/") {
		return "Flutter"
	}
	rel := name
	if i := strings.Index(name, "/"); i >= 0 && !strings.HasPrefix(name, "lib/") && !strings.HasPrefix(name, "res/") &&
		!strings.HasPrefix(name, "assets/") && !strings.HasPrefix(name, "META-INF/") {
		rel = name[i+1:]
	}
	switch {
	case strings.HasSuffix(rel, ".dex") || strings.HasPrefix(rel, "dex/"):
		return "Code"
	case strings.HasPrefix(rel, "lib/"):
		return "Native libraries"
	case strings.HasPrefix(rel, "res/") || rel == "resources.arsc" || rel == "resources.pb":
		return "Resources"
	case strings.HasPrefix(rel, "assets/"):
		return "Assets"
	case strings.HasPrefix(name, "META-INF/") || strings.HasPrefix(rel, "META-INF/"):
		return "Signature"
	}
	return "Other"
}

// ios names an IPA entry's category. The app's executable is Payload/<App>.app/<App>.
func ios(files []*zip.File) func(string) string {
	app := ""
	for _, f := range files {
		if dir, _, ok := strings.Cut(strings.TrimPrefix(f.Name, "Payload/"), ".app/"); ok && strings.HasPrefix(f.Name, "Payload/") {
			app = "Payload/" + dir + ".app/"
			break
		}
	}
	exe := app + strings.TrimSuffix(path.Base(strings.TrimSuffix(app, "/")), ".app")
	return func(name string) string {
		rel := strings.TrimPrefix(name, app)
		switch {
		case name == exe:
			return "Code"
		case strings.HasPrefix(rel, "Frameworks/Flutter.framework/") || strings.HasPrefix(rel, "Frameworks/App.framework/"):
			return "Flutter"
		case strings.HasPrefix(rel, "Frameworks/"):
			return "Frameworks"
		case strings.HasPrefix(rel, "PlugIns/") || strings.HasPrefix(rel, "Extensions/"):
			return "Extensions"
		case strings.Contains(rel, "_CodeSignature/") || rel == "embedded.mobileprovision":
			return "Signature"
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".car", ".png", ".jpg", ".jpeg", ".pdf", ".ttf", ".otf", ".gif", ".webp", ".mp3", ".mp4", ".json":
			return "Assets"
		}
		return "Other"
	}
}
