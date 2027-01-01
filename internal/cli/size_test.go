package cli

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMonitorSizeUploadsOnlyTheSummary(t *testing.T) {
	api, e, _, _ := symbolsEnv(t, map[string]stubReply{}, testMap)
	api.routes["PUT /v1/apps/"+appID+"/sizes"] = stubReply{200, `{"download":1,"install":2}`}
	apk := filepath.Join(t.TempDir(), "app-release.apk")
	f, err := os.Create(apk)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, body := range map[string]string{"classes.dex": strings.Repeat("d", 5000), "lib/arm64-v8a/libshop.so": "secret native code"} {
		w, _ := z.Create(name)
		w.Write([]byte(body))
	}
	z.Close()
	f.Close()
	if code := run(t, e, "monitor", "size", "--platform", "android", "--app-version", "4.2.0", "--app-build", "412", "--file", apk); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	last := api.requests[len(api.requests)-1]
	if last.Body["format"] != "apk" || last.Body["install"] != float64(5018) || len(last.Body["categories"].([]any)) != 2 {
		t.Fatalf("body = %v", last.Body)
	}
	if strings.Contains(last.Raw, "secret native code") {
		t.Fatal("the build's contents were sent")
	}
	if code := run(t, e, "monitor", "size", "--platform", "android", "--app-version", "4.2.0", "--app-build", "412", "--file", filepath.Join(t.TempDir(), "x.apk")); code == 0 {
		t.Fatal("a missing file passed")
	}
}
