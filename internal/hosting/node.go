package hosting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

func nodeReleases() []string {
	switch runtime.GOARCH {
	case "amd64", "arm64":
		return []string{"24", "22"}
	case "arm":
		return []string{"22"}
	}
	return []string{}
}
func validNode(version string) bool {
	return version == "" || version == "system" || slices.Contains(nodeVersions(), version) || slices.Contains(nodeReleases(), version)
}
func phpReleases() []string { return []string{"8.5", "8.4", "8.3", "8.2", "8.1"} }
func (m *Manager) installPHP(v string) error {
	if !slices.Contains(phpReleases(), v) {
		return errors.New("select a PHP version offered by your configured repositories")
	}
	names := []string{}
	for _, pkg := range []string{"fpm", "cli", "mysql", "mbstring", "xml", "curl", "zip", "gd"} {
		names = append(names, "php"+v+"-"+pkg)
	}
	return m.packages(names...)
}
func (node Site) arch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "arm64"
	case "arm":
		return "armv7l"
	}
	return ""
}
func fetch(ctx context.Context, url string, w io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	client := http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("nodejs.org returned %d", resp.StatusCode)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return errors.New("Node.js download exceeded the size limit")
	}
	return nil
}
func (m *Manager) installNode(s Site) error {
	v := s.Runtime
	if !slices.Contains(nodeReleases(), v) {
		return errors.New("choose an available Node.js build")
	}
	if runtime.GOARCH == "arm" {
		var machine syscall.Utsname
		if syscall.Uname(&machine) != nil || machine.Machine[4] == '6' {
			return errors.New("this ARM machine needs a compatible distribution build of Node.js")
		}
	}
	m.step("Fetching the Node.js " + v + " release manifest")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	var manifest strings.Builder
	base := "https://nodejs.org/dist/"
	if err := fetch(ctx, base+"latest-v"+v+".x/SHASUMS256.txt", &manifest, 256<<10); err != nil {
		return err
	}
	pattern := regexp.MustCompile(`(?m)^([0-9a-f]{64})  (node-(v` + v + `\.[0-9]+\.[0-9]+)-linux-` + s.arch() + `\.tar\.gz)$`)
	match := pattern.FindStringSubmatch(manifest.String())
	if match == nil {
		return errors.New("no official Node.js binary for this architecture")
	}
	if err := ensureDir("/opt/maxpanel", 0755); err != nil {
		return err
	}
	root := "/opt/maxpanel/node"
	if err := ensureDir(root, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	f, err := os.Create(tmp + "/node.tgz")
	if err != nil {
		return err
	}
	h := sha256.New()
	m.step("Downloading and verifying Node.js " + match[3])
	err = fetch(ctx, base+match[3]+"/"+match[2], io.MultiWriter(f, h), 96<<20)
	f.Close()
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != match[1] {
		return errors.New("Node.js checksum mismatch")
	}
	dest := tmp + "/runtime"
	if err = ensureDir(dest, 0755); err != nil {
		return err
	}
	if err = run(nil, "tar", "-xzf", tmp+"/node.tgz", "--strip-components=1", "--no-same-owner", "--same-permissions", "-C", dest); err != nil {
		return err
	}
	if !exists(dest+"/bin/node") || !exists(dest+"/bin/npm") {
		return errors.New("incomplete Node.js distribution")
	}
	return os.Rename(dest, root+"/"+v)
}
