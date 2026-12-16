package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestNativeEngineDownloadsAndRestores(t *testing.T) {
	binary := os.Getenv("FLAMINGO_TEST_ARIA2")
	if binary == "" {
		t.Skip("set FLAMINGO_TEST_ARIA2 for the aria2 integration test")
	}
	profile := t.TempDir()
	open := func() *engine {
		t.Helper()
		e, err := launchEngine(binary, profile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(e.close)
		return e
	}
	e := open()
	if duplicate, err := launchEngine(binary, profile); err == nil {
		duplicate.close()
		t.Fatal("opened the same profile twice")
	}
	call := func(method string, data, result any) {
		t.Helper()
		if err := e.call(method, data, result); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}
	dir := filepath.Join(profile, "downloads")
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	call("configure", object{"download_dir": dir, "browser_bridge_port": port}, nil)
	body := bytes.Repeat([]byte("Flamingo Go download\n"), 70000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "report.bin", time.Time{}, throttledContent{bytes.NewReader(body)})
	}))
	defer server.Close()
	var replies []outcome
	call("add", object{"sources": []string{server.URL + "/report.bin"}, "options": object{
		"checksum_algorithm": "sha-256", "checksum_value": fmt.Sprintf("%x", sha256.Sum256(body)), "category": "CI",
	}}, &replies)
	if len(replies) != 1 || replies[0].Error != "" {
		t.Fatalf("add returned %+v", replies)
	}
	var id string
	if err := json.Unmarshal(replies[0].Value, &id); err != nil {
		t.Fatal(err)
	}
	change := func(action string) {
		t.Helper()
		var result []outcome
		call("change", object{"ids": []string{id}, "action": action}, &result)
		if len(result) != 1 || result[0].Error != "" {
			t.Fatalf("%s returned %+v", action, result)
		}
	}
	awaitTransfer(t, e, id, "active")
	change("pause")
	awaitTransfer(t, e, id, "paused")
	call("tool", object{"action": "restart"}, nil)
	awaitTransfer(t, e, id, "paused")
	change("resume")
	details := awaitTransfer(t, e, id, "completed")
	if details.Task.Status != "completed" || details.Task.Checksum != "verified" || details.Task.Category != "CI" {
		t.Fatalf("unexpected download state: %+v", details.Task)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "report.bin")); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("downloaded bytes differ: %v", err)
	}
	var state snapshot
	call("snapshot", nil, &state)
	if len(state.Completions) != 1 || state.Completions[0].ID != id {
		t.Fatalf("expected a completion for %s, got %+v", id, state.Completions)
	}
	call("snapshot", nil, &state)
	if len(state.Completions) != 0 {
		t.Fatalf("completion appeared in multiple snapshots: %+v", state.Completions)
	}
	metalink := filepath.Join(profile, "fixture.meta4")
	meta := fmt.Sprintf(`<?xml version="1.0"?><metalink xmlns="urn:ietf:params:xml:ns:metalink">
		<file name="mirror.bin"><size>%d</size><url>%s/report.bin</url></file></metalink>`, len(body), server.URL)
	if err := os.WriteFile(metalink, []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	call("add", object{"sources": []string{metalink}}, &replies)
	if len(replies) != 1 || replies[0].Error != "" {
		t.Fatalf("Metalink add returned %+v", replies)
	}
	var metalinkID string
	if err := json.Unmarshal(replies[0].Value, &metalinkID); err != nil {
		t.Fatal(err)
	}
	awaitTransfer(t, e, metalinkID, "completed")
	if got, err := os.ReadFile(filepath.Join(dir, "mirror.bin")); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("Metalink content differs: %v", err)
	}
	torrent := filepath.Join(profile, "fixture.torrent")
	raw := webSeedTorrent("seed.bin", server.URL+"/report.bin", body)
	if err := os.WriteFile(torrent, raw, 0600); err != nil {
		t.Fatal(err)
	}
	call("add", object{"sources": []string{torrent}, "options": object{"seed_time": 0}}, &replies)
	if len(replies) != 1 || replies[0].Error != "" {
		t.Fatalf("torrent add returned %+v", replies)
	}
	var torrentID string
	if err := json.Unmarshal(replies[0].Value, &torrentID); err != nil {
		t.Fatal(err)
	}
	awaitTransfer(t, e, torrentID, "completed")
	if got, err := os.ReadFile(filepath.Join(dir, "seed.bin")); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("torrent web seed content differs: %v", err)
	}
	var settings object
	call("settings", nil, &settings)
	client := &http.Client{Timeout: 5 * time.Second}
	for _, check := range []struct {
		token, origin string
		want          int
	}{
		{"", "", http.StatusUnauthorized},
		{setting[string](settings, "browser_bridge_token"), "https://other.example", http.StatusForbidden},
		{setting[string](settings, "browser_bridge_token"), "chrome-extension://flamingo", http.StatusOK},
	} {
		request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/api/tasks", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("X-Token", check.token)
		request.Header.Set("Origin", check.origin)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != check.want {
			t.Fatalf("bridge returned %d, want %d", response.StatusCode, check.want)
		}
	}
	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/add",
		bytes.NewBufferString(fmt.Sprintf(`{"url":%q}`, server.URL+"/browser-download.bin")))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Token", setting[string](settings, "browser_bridge_token"))
	request.Header.Set("Origin", "chrome-extension://flamingo")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var bridgeReply object
	err = json.NewDecoder(response.Body).Decode(&bridgeReply)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || !setting[bool](bridgeReply, "ok") ||
		setting[string](bridgeReply, "task_id") == "" || setting[string](bridgeReply, "mode") != "aria2" {
		t.Fatalf("add via browser bridge: %d %+v %v", response.StatusCode, bridgeReply, err)
	}
	var exported string
	call("tool", object{"action": "export"}, &exported)
	e.close()
	e = open()
	call("inspect", object{"id": id}, &details)
	if details.Task.Status != "completed" || len(details.Files) != 1 {
		t.Fatalf("downloaded file was not restored from SQLite: %+v", details)
	}
	change("remove")
	var imported object
	call("tool", object{"action": "import", "snapshot": exported}, &imported)
	if imported["imported_tasks"] != float64(1) {
		t.Fatalf("task import did not restore only the missing record: %+v", imported)
	}
	awaitTransfer(t, e, id, "completed")
	if _, err := os.Stat(filepath.Join(dir, "report.bin")); err != nil {
		t.Fatalf("removing history changed the downloaded file: %v", err)
	}
}

func webSeedTorrent(name, source string, content []byte) []byte {
	const pieceLength = 16 << 10
	var hashes []byte
	for offset := 0; offset < len(content); offset += pieceLength {
		hash := sha1.Sum(content[offset:min(offset+pieceLength, len(content))])
		hashes = append(hashes, hash[:]...)
	}
	return fmt.Appendf(nil, "d4:infod6:lengthi%de4:name%d:%s12:piece lengthi%de6:pieces%d:%se8:url-listl%d:%see",
		len(content), len(name), name, pieceLength, len(hashes), hashes, len(source), source)
}

type throttledContent struct{ *bytes.Reader }

func (content throttledContent) Read(out []byte) (int, error) {
	time.Sleep(28 * time.Millisecond)
	return content.Reader.Read(out[:min(8192, len(out))])
}

func (content throttledContent) WriteTo(w io.Writer) (int64, error) {
	return io.Copy(w, struct{ io.Reader }{content})
}

func awaitTransfer(t *testing.T, e *engine, id, status string) taskInfo {
	t.Helper()
	var details taskInfo
	for until := time.Now().Add(25 * time.Second); time.Now().Before(until); {
		if err := e.call("inspect", object{"id": id}, &details); err != nil {
			t.Fatal(err)
		}
		if details.Task.Status == status {
			return details
		}
		if details.Task.Status == "error" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("expected transfer in %s, got %+v", status, details.Task)
	return taskInfo{}
}

func TestNativeResourceDiscovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<video src="media/lesson.mp4"></video><a href="/media/lesson.mp4">same video</a>`)
	}))
	defer server.Close()
	found, err := discoverResources(t.Context(), server.URL, true)
	if err != nil || found.Duplicates != 1 || len(found.Candidates) != 1 ||
		found.Candidates[0].Kind != "video" || found.Candidates[0].URL != server.URL+"/media/lesson.mp4" {
		t.Fatalf("unexpected discovery: %+v, %v", found, err)
	}
}

func TestMigratePreviousMyGOProfile(t *testing.T) {
	path := os.Getenv("FLAMINGO_LEGACY_DB")
	if path == "" {
		t.Skip("set FLAMINGO_LEGACY_DB to a previous MyGO app.db")
	}
	profile := t.TempDir()
	runtime := filepath.Join(profile, "runtime")
	if err := os.Mkdir(runtime, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(runtime, "app.db")
	if err := os.WriteFile(local, data, 0600); err != nil {
		t.Fatal(err)
	}
	legacy, err := sql.Open("sqlite", local)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	var count int
	if err := legacy.QueryRow("SELECT count(*) FROM tasks WHERE status != 'removed'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("migration sample should contain persisted tasks")
	}
	e, err := launchEngine("", profile)
	if err != nil {
		t.Fatal(err)
	}
	defer e.close()
	var view snapshot
	if err := e.call("snapshot", nil, &view); err != nil || len(view.Tasks) != count {
		t.Fatalf("migration load: want %d tasks, got %d, %v", count, len(view.Tasks), err)
	}
	var original int
	if err := legacy.QueryRow("SELECT count(*) FROM tasks WHERE status != 'removed'").Scan(&original); err != nil || original != count {
		t.Fatalf("migration modified legacy records: %d, %v", original, err)
	}
}

func TestNativeFFmpegMerge(t *testing.T) {
	binary := os.Getenv("FLAMINGO_TEST_FFMPEG")
	if binary == "" {
		t.Skip("set FLAMINGO_TEST_FFMPEG for the FFmpeg integration test")
	}
	fixture := t.TempDir()
	cmd := exec.Command(binary, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
		"sine=duration=1", "-c:a", "aac", "-f", "hls", "-hls_time", "1", filepath.Join(fixture, "stream.m3u8"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("creating HLS fixture: %v %s", err, output)
	}
	server := httptest.NewServer(http.FileServer(http.Dir(fixture)))
	defer server.Close()
	profile := t.TempDir()
	e, err := launchEngine("", profile)
	if err != nil {
		t.Fatal(err)
	}
	defer e.close()
	dest := filepath.Join(profile, "downloads")
	if err := e.call("configure", object{
		"download_dir": dest, "ffmpeg_bin_path": binary, "media_merge_enabled": true, "browser_bridge_enabled": false,
	}, nil); err != nil {
		t.Fatal(err)
	}
	var result []outcome
	if err := e.call("add", object{
		"sources": []string{server.URL + "/stream.m3u8"}, "options": object{"merge_format": "m4a"},
	}, &result); err != nil || len(result) != 1 || result[0].Error != "" {
		t.Fatalf("starting FFmpeg: %v, %v", err, result)
	}
	var id string
	if err := json.Unmarshal(result[0].Value, &id); err != nil {
		t.Fatal(err)
	}
	details := awaitTransfer(t, e, id, "completed")
	if len(details.Files) != 1 || details.Files[0].Path != filepath.Join(dest, "stream.m4a") || details.Task.Total <= 0 {
		t.Fatalf("unexpected merger result: %+v", details)
	}
}
