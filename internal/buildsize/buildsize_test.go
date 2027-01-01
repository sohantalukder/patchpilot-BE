package buildsize

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func archive(t *testing.T, files map[string]string) *bytes.Reader {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b.Bytes())
}

func category(s Summary, name string) Part {
	for _, c := range s.Categories {
		if c.Name == name {
			return c
		}
	}
	return Part{}
}

func TestAnalyzeAPK(t *testing.T) {
	r := archive(t, map[string]string{
		"classes.dex": strings.Repeat("d", 4000), "lib/arm64-v8a/libshop.so": strings.Repeat("n", 3000),
		"lib/arm64-v8a/libflutter.so": strings.Repeat("f", 5000), "assets/flutter_assets/a.txt": "x",
		"res/layout/main.xml": "r", "resources.arsc": "r", "assets/data.bin": "a", "META-INF/CERT.RSA": "s", "AndroidManifest.xml": "m",
	})
	s, err := Analyze(r, r.Size(), "app-release.apk")
	if err != nil {
		t.Fatal(err)
	}
	if s.Format != "apk" || s.Install != 12006 || s.Download >= s.Install {
		t.Fatalf("summary = %+v", s)
	}
	for name, want := range map[string]int64{"Code": 4000, "Native libraries": 3000, "Flutter": 5001, "Resources": 2, "Assets": 1, "Signature": 1, "Other": 1} {
		if got := category(s, name).Install; got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}
	if s.Categories[0].Download < s.Categories[len(s.Categories)-1].Download || len(s.Files) != 9 {
		t.Errorf("order or files = %+v", s)
	}
}

func TestAnalyzeAABAndIPA(t *testing.T) {
	r := archive(t, map[string]string{"base/dex/classes.dex": "dd", "base/lib/arm64-v8a/libx.so": "nn", "base/res/a.xml": "r", "base/resources.pb": "r"})
	s, err := Analyze(r, r.Size(), "app.aab")
	if err != nil || category(s, "Code").Install != 2 || category(s, "Native libraries").Install != 2 || category(s, "Resources").Install != 2 {
		t.Fatalf("aab = %+v, %v", s, err)
	}
	r = archive(t, map[string]string{
		"Payload/Shop.app/Shop": "eeee", "Payload/Shop.app/Frameworks/Kit.framework/Kit": "kkk", "Payload/Shop.app/Frameworks/Flutter.framework/Flutter": "ff",
		"Payload/Shop.app/PlugIns/Widget.appex/Widget": "w", "Payload/Shop.app/Assets.car": "aa", "Payload/Shop.app/_CodeSignature/CodeResources": "s",
		"Payload/Shop.app/Info.plist": "i",
	})
	s, err = Analyze(r, r.Size(), "Shop.ipa")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int64{"Code": 4, "Frameworks": 3, "Flutter": 2, "Extensions": 1, "Assets": 2, "Signature": 1, "Other": 1} {
		if got := category(s, name).Install; got != want {
			t.Errorf("ipa %s = %d, want %d", name, got, want)
		}
	}
	if _, err := Analyze(bytes.NewReader([]byte("not zip")), 7, "x.apk"); err == nil {
		t.Error("a non-zip file analysed")
	}
	r = archive(t, map[string]string{"a": "b"})
	if _, err := Analyze(r, r.Size(), "x.zip"); err == nil {
		t.Error("a .zip analysed")
	}
}
