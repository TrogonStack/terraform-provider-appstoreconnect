package provider

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestUploadDelivery(t *testing.T) {
	for _, outcome := range []string{"success", "failure"} {
		t.Run(outcome, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string, mode os.FileMode) string {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(content), mode); err != nil {
					t.Fatal(err)
				}
				return path
			}
			tool := func(name, script string) string {
				return write(name, `#!/bin/sh
set -e
test -z "$UPLOAD_TEST_SENTINEL"
test -z "$DEVELOPER_DIR"
test -z "$APP_STORE_CONNECT_PRIVATE_KEY"
test -z "$APP_STORE_CONNECT_KEY_FILE"
dir=$(dirname "$0")
`+script, 0o700)
			}
			oldPkg, oldPlist, oldUpload := pkgutilPath, plutilPath, xcrunPath
			t.Cleanup(func() {
				pkgutilPath, plutilPath, xcrunPath = oldPkg, oldPlist, oldUpload
			})
			pkgutilPath = tool("pkgutil", `
test -z "$API_PRIVATE_KEYS_DIR"
FAKE_PKG_SIGNATURE=store
FAKE_PKG_LAYOUT=one
printf '%s' "$2" > "$dir/checked"
`+fakePkgutil)
			plutilPath = tool("plutil", `
test -z "$API_PRIVATE_KEYS_DIR"
grep -q 'com.example.test'
echo '{"CFBundleIdentifier":"com.example.test","CFBundleShortVersionString":"1.2.3","CFBundleVersion":"42","CFBundleSupportedPlatforms":["MacOSX"]}'
`)
			xcrunPath = tool("xcrun", `
test "$1" = altool
test "$2" = --upload-app
test "$3" = -f
test "$API_PRIVATE_KEYS_DIR" = "$dir"
test "$4" = "$(cat "$dir/checked")"
cat "$4" > "$dir/uploaded"
if test -f "$dir/fail"; then
    echo 'raw delivery diagnostic' >&2
    exit 1
fi
echo 'UPLOAD SUCCEEDED'
`)
			if outcome == "failure" {
				write("fail", "", 0o600)
			}
			t.Setenv("UPLOAD_TEST_SENTINEL", "present")
			t.Setenv("DEVELOPER_DIR", "unrelated")
			t.Setenv("API_PRIVATE_KEYS_DIR", "unrelated")
			t.Setenv("APP_STORE_CONNECT_PRIVATE_KEY", "unused")
			t.Setenv("APP_STORE_CONNECT_KEY_FILE", write("AuthKey_"+testKeyID+".p8", "", 0o600))
			const original = "verified package"
			file := write("Example.pkg", original, 0o600)
			replacement := write("Replacement.pkg", "different package", 0o600)
			client, _ := newTestServer(t, func(w http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/v1/apps/123":
					if err := os.Rename(replacement, file); err != nil {
						t.Error(err)
					}
					checked, err := os.ReadFile(filepath.Join(dir, "checked"))
					if err != nil {
						t.Error(err)
						return
					}
					for _, path := range []string{string(checked), filepath.Dir(string(checked))} {
						if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
							t.Errorf("expected private staging permissions for %s", path)
						}
					}
					_, _ = w.Write([]byte(`{"data":{"attributes":{"bundleId":"com.example.test"}}}`))
				case "/v1/builds", "/v1/apps/123/buildUploads":
					_, _ = w.Write([]byte(`{"data":[]}`))
				default:
					t.Errorf("unexpected API path %s", req.URL.Path)
				}
			})
			action := uploadIPA{cfg: &uploadConfig{client: client, issuer: testIssuerID, keyID: testKeyID}}
			err := action.deliver(t.Context(), uploadInput{
				App: types.StringValue("123"), File: types.StringValue(file),
				SHA:     types.StringValue(fmt.Sprintf("%x", sha256.Sum256([]byte(original)))),
				Version: types.StringValue("1.2.3"), Build: types.StringValue("42"), Platform: types.StringValue("MAC_OS"),
			})
			if outcome == "failure" {
				if err == nil || strings.Contains(err.Error(), "raw delivery diagnostic") {
					t.Error("expected a sanitized delivery error")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(filepath.Join(dir, "uploaded")); err != nil || string(got) != original {
				t.Fatalf("uploader did not receive verified package: %v", err)
			}
			checked, err := os.ReadFile(filepath.Join(dir, "checked"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Dir(string(checked))); !os.IsNotExist(err) {
				t.Error("staging directory was not removed")
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != "different package" {
				t.Error("replacement package must be left untouched")
			}
		})
	}
}
