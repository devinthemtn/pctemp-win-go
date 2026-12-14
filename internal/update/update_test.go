package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const latest = `{
    "tag_name": "v0.7.1",
    "assets": [
        {"name": "notes.txt", "size": 1, "digest": null,
         "browser_download_url": "https://example.invalid/notes.txt"},
        {"name": "pctemp.exe", "size": 431616,
         "digest": "sha256:723ed9315420ff15278588b3978860098797e12e2e4b8d0c059cfc2b6471e485",
         "browser_download_url": "https://github.com/x/y/releases/download/v0.7.1/pctemp.exe"}
    ]
}`

func TestParsesTheLatestRelease(t *testing.T) {
	r, ok := ParseRelease([]byte(latest))
	want := Release{
		Version: "0.7.1",
		URL:     "https://github.com/x/y/releases/download/v0.7.1/pctemp.exe",
		Size:    431616,
		SHA256:  "723ed9315420ff15278588b3978860098797e12e2e4b8d0c059cfc2b6471e485",
	}
	if !ok || r != want {
		t.Errorf("got %+v %v", r, ok)
	}
}

func TestAReleaseWithoutACheckableExeIsIgnored(t *testing.T) {
	for _, body := range []string{
		strings.Replace(latest, `pctemp.exe"`, `other.exe"`, 1),
		strings.Replace(latest, "sha256:723e", "md5:723e", 1),
		strings.Replace(latest, `"digest": "sha256`, `"no_digest": "sha256`, 1),
		strings.Replace(latest, "sha256:723e", "sha256:zz3e", 1),
		"not json",
	} {
		if r, ok := ParseRelease([]byte(body)); ok {
			t.Errorf("accepted %+v", r)
		}
	}
}

func TestVersionsCompareAsNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.8.0", "0.7.1", true},
		{"v0.10.0", "0.9.9", true},
		{"1.0", "0.99.99", true},
		{"v0.7.1", "0.7.1", false},
		{"0.7.0", "0.7.1", false},
		{"0.7.1.0", "0.7.1", false},
	} {
		if got := IsNewer(c.a, c.b); got != c.want {
			t.Errorf("IsNewer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestSHA256MatchesTheStandardVector(t *testing.T) {
	if got := SHA256Hex([]byte("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Error(got)
	}
}

func TestOnlyHTTPS(t *testing.T) {
	if _, err := get(t.Context(), "http://example.com/", "0", ""); err == nil {
		t.Error("http accepted")
	}
}

func TestInstallSwapsTheFilesAndKeepsTheOldOneAside(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "pctemp.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := install(exe, []byte("new")); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	if read(exe) != "new" || read(sibling(exe, "old")) != "old" {
		t.Error("files not swapped")
	}
	if _, err := os.Stat(sibling(exe, "new")); err == nil {
		t.Error(".new left behind")
	}
}
