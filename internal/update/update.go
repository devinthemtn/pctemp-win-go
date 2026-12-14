// Package update is "Check for updates": it looks up the latest GitHub release
// and, on request, downloads its pctemp.exe, checks it against the SHA-256
// digest GitHub publishes for the asset, and swaps it in for the running
// program. Nothing here runs unless the user asks.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	Repo         = "devinthemtn/pctemp-win-go"
	latestAPI    = "https://api.github.com/repos/" + Repo + "/releases/latest"
	ReleasesPage = "https://github.com/" + Repo + "/releases"
	Asset        = "pctemp.exe"
	// maxDownload is far above the program's size; it guards against
	// downloading something unexpected.
	maxDownload = 64 << 20
)

// Release is the latest release's pctemp.exe.
type Release struct {
	// Without the leading "v", e.g. "0.8.0".
	Version string
	URL     string
	Size    int64
	// Lowercase hex.
	SHA256 string
}

// Check looks up the latest release. It returns nil, nil when current is up to date.
func Check(ctx context.Context, current string) (*Release, error) {
	body, err := get(ctx, latestAPI, current, "application/vnd.github+json")
	if err != nil {
		return nil, fmt.Errorf("couldn't reach GitHub: %w", err)
	}
	r, ok := ParseRelease(body)
	if !ok {
		return nil, errors.New("the latest release has no verifiable " + Asset)
	}
	if !IsNewer(r.Version, current) {
		return nil, nil
	}
	return &r, nil
}

// DownloadAndInstall downloads and verifies the release, then puts it in place
// of the running program. It returns the program's path, to start it again.
func DownloadAndInstall(ctx context.Context, r Release, current string) (string, error) {
	data, err := get(ctx, r.URL, current, "")
	if err != nil {
		return "", fmt.Errorf("the download failed: %w", err)
	}
	if int64(len(data)) != r.Size || SHA256Hex(data) != r.SHA256 {
		return "", errors.New("the download didn't match GitHub's checksum, so it wasn't installed")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("couldn't find the running program: %w", err)
	}
	if err := install(exe, data); err != nil {
		return "", fmt.Errorf("couldn't replace %s: %w", exe, err)
	}
	return exe, nil
}

// sibling turns pctemp.exe into pctemp.exe.<ext>, next to it.
func sibling(exe, ext string) string { return exe + "." + ext }

// install writes exe.new, moves the running exe aside to exe.old (Windows
// allows renaming a running program, not overwriting it), then moves exe.new
// into its place.
func install(exe string, data []byte) error {
	newPath, old := sibling(exe, "new"), sibling(exe, "old")
	_ = os.Remove(old)
	if err := os.WriteFile(newPath, data, 0o755); err != nil {
		return err
	}
	if err := os.Rename(exe, old); err != nil {
		_ = os.Remove(newPath)
		return err
	}
	if err := os.Rename(newPath, exe); err != nil {
		_ = os.Rename(old, exe)
		_ = os.Remove(newPath)
		return err
	}
	return nil
}

// CleanUpOld removes the .old copy a previous update left behind. The old
// process may still be exiting when the new one starts, so this retries for a
// few seconds in the background.
func CleanUpOld() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	old := sibling(exe, "old")
	if _, err := os.Stat(old); err != nil {
		return
	}
	go func() {
		for range 10 {
			if err := os.Remove(old); err == nil || errors.Is(err, os.ErrNotExist) {
				return
			}
			time.Sleep(time.Second)
		}
	}()
}

// ParseRelease picks the version and the pctemp.exe asset out of GitHub's
// "latest release" JSON. Without a SHA-256 digest the download can't be
// checked, so that counts as no release.
func ParseRelease(body []byte) (Release, bool) {
	var v struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name   string  `json:"name"`
			Size   *int64  `json:"size"`
			Digest *string `json:"digest"`
			URL    string  `json:"browser_download_url"`
		} `json:"assets"`
	}
	if json.Unmarshal(body, &v) != nil || v.TagName == "" {
		return Release{}, false
	}
	for _, a := range v.Assets {
		if a.Name != Asset {
			continue
		}
		if a.Digest == nil || a.Size == nil || a.URL == "" {
			return Release{}, false
		}
		sum, ok := strings.CutPrefix(*a.Digest, "sha256:")
		sum = strings.ToLower(sum)
		if b, err := hex.DecodeString(sum); !ok || err != nil || len(b) != sha256.Size {
			return Release{}, false
		}
		return Release{Version: strings.TrimPrefix(v.TagName, "v"), URL: a.URL, Size: *a.Size, SHA256: sum}, true
	}
	return Release{}, false
}

// IsNewer says whether latest is newer: "0.10.0" is newer than "0.9.9"; a
// leading "v" is ignored.
func IsNewer(latest, current string) bool {
	parts := func(s string) []int {
		var out []int
		for _, p := range strings.Split(strings.TrimPrefix(s, "v"), ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	a, b := parts(latest), parts(current)
	for i := range max(len(a), len(b)) {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// SHA256Hex is the lowercase hex SHA-256 of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

var client = &http.Client{
	Timeout: 2 * time.Minute,
	// Follow redirects (GitHub's downloads go to its CDN), but only over HTTPS.
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("redirected away from https")
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

// get is an HTTPS GET that returns the body of a 200 response.
func get(ctx context.Context, url, current, accept string) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, errors.New("not an https URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pctemp/"+current)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload {
		return nil, errors.New("the response is too large")
	}
	return data, nil
}
