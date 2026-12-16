package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ulikunitz/xz"
)

type ariaRelease struct {
	Version string      `json:"tag_name"`
	URL     string      `json:"html_url"`
	Assets  []ariaAsset `json:"assets"`
}

type ariaAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
}

func (e *engine) ariaVersion() (string, error) {
	if err := e.ensureAria(); err != nil {
		return "", err
	}
	var reply struct{ Version string }
	err := e.aria.rpc("getVersion", &reply)
	return reply.Version, err
}

func (e *engine) updateAria(install bool) (any, error) {
	release, asset, err := e.latestAriaAsset()
	if err != nil {
		return nil, err
	}
	current, _ := e.ariaVersion()
	reply := object{"current_version": current, "latest_version": strings.TrimPrefix(strings.TrimPrefix(release.Version, "release-"), "v"),
		"latest_url": release.URL, "selected_asset_name": asset.Name, "selected_asset_url": asset.URL}
	if !install {
		return reply, nil
	}
	if e.binary != "" {
		return nil, errors.New("remove the --aria2 override before installing a managed update")
	}
	if asset.URL == "" {
		return nil, errors.New("no compatible aria2 archive is available for this platform")
	}
	if current == reply["latest_version"] {
		reply["message"] = "aria2 is already up to date"
		return reply, nil
	}
	digest := strings.TrimPrefix(asset.Digest, "sha256:")
	if asset.Name == "aria2-1.37.0-win-64bit-build1.zip" && strings.HasPrefix(asset.URL, "https://github.com/aria2/aria2/") {
		digest = "67d015301eef0b612191212d564c5bb0a14b5b9c4796b76454276a4d28d9b288"
	}
	if raw, err := hex.DecodeString(digest); err != nil || len(raw) != sha256.Size {
		return nil, errors.New("this aria2 release does not publish a usable SHA-256")
	}
	sources := []string{asset.URL}
	if proxy := strings.TrimRight(setting[string](e.settings, "github_cdn"), "/"); strings.HasPrefix(proxy, "https://") {
		sources = append([]string{proxy + "/" + asset.URL}, sources...)
	}
	var archive []byte
	for _, source := range sources {
		archive, err = e.updateFetch(source, 100<<20, false)
		if err == nil && fmt.Sprintf("%x", sha256.Sum256(archive)) == strings.ToLower(digest) {
			break
		}
		archive = nil
	}
	if archive == nil {
		return nil, errors.New("could not download an aria2 archive matching its SHA-256")
	}
	filename := "aria2c"
	if runtime.GOOS == "windows" {
		filename += ".exe"
	}
	binary, err := extractAria(archive, asset.Name, filename)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(e.profile, "aria2", "versions", digest[:16])
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, binary, 0700); err != nil {
		return nil, err
	}
	previous := e.settings["aria2_bin_path"]
	if e.aria != nil {
		e.aria.stop()
		e.aria = nil
	}
	e.settings["aria2_bin_path"] = path
	rollback := func() {
		if e.aria != nil {
			e.aria.stop()
			e.aria = nil
		}
		e.settings["aria2_bin_path"] = previous
		_ = e.ensureAria()
	}
	if err := e.ensureAria(); err != nil {
		rollback()
		return nil, fmt.Errorf("aria2 update failed and previous binary was restored: %w", err)
	}
	if err := saveJSON(e.db, putSettings, "settings", e.settings); err != nil {
		rollback()
		return nil, err
	}
	e.log("update_engine", asset.Name)
	reply["message"] = "aria2 updated"
	return reply, nil
}

func (e *engine) latestAriaAsset() (ariaRelease, ariaAsset, error) {
	var latest ariaRelease
	var failure error
	for _, repo := range []string{"aria2/aria2", "abcfy2/aria2-static-build"} {
		data, err := e.updateFetch("https://api.github.com/repos/"+repo+"/releases/latest", 4<<20, true)
		if err != nil {
			failure = err
			continue
		}
		var release ariaRelease
		if err := json.Unmarshal(data, &release); err != nil {
			failure = err
			continue
		}
		if latest.Version == "" {
			latest = release
		}
		for _, asset := range release.Assets {
			if matchesAriaAsset(asset) {
				return release, asset, nil
			}
		}
	}
	if latest.Version != "" {
		return latest, ariaAsset{}, nil
	}
	return ariaRelease{}, ariaAsset{}, failure
}

func matchesAriaAsset(asset ariaAsset) bool {
	u, err := url.Parse(asset.URL)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" ||
		(!strings.HasPrefix(u.Path, "/aria2/aria2/releases/download/") &&
			!strings.HasPrefix(u.Path, "/abcfy2/aria2-static-build/releases/download/")) {
		return false
	}
	name := strings.ToLower(asset.Name)
	if !strings.HasSuffix(name, ".zip") && !strings.HasSuffix(name, ".tar.xz") &&
		!strings.HasSuffix(name, ".tar.gz") && !strings.HasSuffix(name, ".tgz") && !strings.HasSuffix(name, ".exe") {
		return false
	}
	tokens := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '.' })
	any := func(options ...string) bool {
		for _, option := range options {
			if slices.Contains(tokens, option) {
				return true
			}
		}
		return false
	}
	switch runtime.GOOS {
	case "windows":
		if !any("win", "windows", "mingw") {
			return false
		}
	case "linux":
		if !any("linux", "gnu", "musl") {
			return false
		}
	case "darwin":
		if !any("darwin", "macos", "osx", "apple", "mac") {
			return false
		}
	}
	if runtime.GOARCH == "arm64" {
		return any("arm64", "aarch64", "armv8", "universal")
	}
	return any("amd64", "x86_64", "x64", "64bit", "universal") && !any("arm64", "aarch64", "armv8")
}

func (e *engine) updateFetch(endpoint string, limit int64, api bool) ([]byte, error) {
	request, err := http.NewRequestWithContext(e.ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Flamingo-Native")
	if api && request.URL.Host == "api.github.com" {
		if token := setting[string](e.settings, "github_token"); token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
	}
	client := http.Client{Timeout: 40 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 5 {
			return errors.New("invalid release redirect")
		}
		if req.URL.Host != "api.github.com" {
			req.Header.Del("Authorization")
		}
		return nil
	}}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release download returned %s", response.Status)
	}
	return readArchiveBytes(response.Body, limit)
}

func readArchiveBytes(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("aria2 release download exceeds the size limit")
	}
	return data, err
}

func extractAria(data []byte, archive, filename string) ([]byte, error) {
	switch {
	case strings.HasSuffix(archive, ".exe"):
		return data, nil
	case strings.HasSuffix(archive, ".zip"):
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, entry := range z.File {
			if strings.EqualFold(filepath.Base(entry.Name), filename) && entry.Mode().IsRegular() {
				reader, err := entry.Open()
				if err != nil {
					return nil, err
				}
				defer reader.Close()
				return readArchiveBytes(reader, 64<<20)
			}
		}
	default:
		var reader io.Reader
		var err error
		if strings.HasSuffix(archive, ".tar.xz") {
			reader, err = (xz.ReaderConfig{DictCap: 64 << 20}).NewReader(bytes.NewReader(data))
		} else {
			var gz *gzip.Reader
			gz, err = gzip.NewReader(bytes.NewReader(data))
			if gz != nil {
				defer gz.Close()
			}
			reader = gz
		}
		if err != nil {
			return nil, err
		}
		files := tar.NewReader(io.LimitReader(reader, 192<<20))
		for {
			entry, err := files.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			if filepath.Base(entry.Name) == filename && entry.Typeflag == tar.TypeReg {
				return readArchiveBytes(files, 64<<20)
			}
		}
	}
	return nil, errors.New("aria2 executable was not found in the archive")
}
