package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ariaSession struct {
	url, secret string
	peerPort    uint16
	stopMapping context.CancelFunc
	process     *exec.Cmd
	exited      chan struct{}
	log         logTail
	client      *http.Client
}

type logTail struct {
	mu   sync.Mutex
	text string
}

func (l *logTail) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text += string(p)
	if len(l.text) > 8192 {
		l.text = l.text[len(l.text)-8192:]
	}
	return len(p), nil
}

func (l *logTail) status() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(l.text)
}

type ariaError struct {
	Code    int
	Message string
}

func (e *ariaError) Error() string { return e.Message }

func (a *ariaSession) rpc(method string, result any, args ...any) error {
	return a.rpcWithTimeout(5*time.Second, method, result, args...)
}

func (a *ariaSession) rpcWithTimeout(timeout time.Duration, method string, result any, args ...any) error {
	request, err := json.Marshal(object{
		"jsonrpc": "2.0", "id": "flamingo", "method": "aria2." + method,
		"params": append([]any{"token:" + a.secret}, args...),
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(request))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var reply struct {
		Result json.RawMessage
		Error  *ariaError
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&reply); err != nil {
		return err
	}
	if reply.Error != nil {
		return reply.Error
	}
	if resp.StatusCode != http.StatusOK || len(reply.Result) == 0 {
		return fmt.Errorf("invalid aria2 JSON-RPC reply (%s)", resp.Status)
	}
	if result != nil {
		return json.Unmarshal(reply.Result, result)
	}
	return nil
}

func (e *engine) ariaPaths() []string {
	name := "aria2c"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, _ := os.Executable()
	root := filepath.Dir(exe)
	candidates := []string{
		e.binary, setting[string](e.settings, "aria2_bin_path"),
		filepath.Join(root, "aria2", "bin", name),
		filepath.Join(root, "..", "Resources", "aria2", "bin", name),
		filepath.Join("resources", "aria2", "bin", name),
		filepath.Join(e.profile, "aria2", "bin", name),
	}
	if found, err := exec.LookPath(name); err == nil {
		candidates = append(candidates, found)
	}
	if runtime.GOOS != "windows" {
		for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"} {
			candidates = append(candidates, filepath.Join(dir, name))
		}
	}
	var paths []string
	for _, candidate := range candidates {
		if filepath.Base(candidate) == candidate {
			candidate, _ = exec.LookPath(candidate)
		}
		path, err := filepath.Abs(candidate)
		if err != nil || candidate == "" || slices.Contains(paths, path) {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			paths = append(paths, path)
		}
	}
	return paths
}

func (e *engine) ensureAria() error {
	if e.aria != nil {
		select {
		case <-e.aria.exited:
			e.aria.client.CloseIdleConnections()
			e.aria = nil
		default:
			return nil
		}
	}
	paths := e.ariaPaths()
	if len(paths) == 0 {
		return errors.New("aria2 was not found. Choose its executable in Preferences → Engine")
	}
	a, err := e.startAria(paths[0])
	if err != nil {
		return err
	}
	e.aria = a
	e.globalLimit = ""
	return nil
}

func (e *engine) startAria(binary string) (*ariaSession, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	peers, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		return nil, err
	}
	peerPort := peers.Addr().(*net.TCPAddr).Port
	peers.Close()
	dir := setting[string](e.settings, "download_dir")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	work := filepath.Join(e.profile, "runtime")
	session := filepath.Join(work, "aria2.session")
	a := &ariaSession{
		url: "http://127.0.0.1:" + strconv.Itoa(port) + "/jsonrpc", secret: randomHex(32),
		peerPort: uint16(peerPort),
		exited:   make(chan struct{}), client: &http.Client{Transport: &http.Transport{}},
	}
	args := []string{"--no-conf", "--enable-rpc", "--rpc-listen-all=false",
		"--rpc-listen-port=" + strconv.Itoa(port), "--rpc-secret=" + a.secret, "--dir=" + dir,
		"--save-session=" + session, "--save-session-interval=5", "--continue=true",
		"--max-download-result=10000", "--summary-interval=0", "--console-log-level=warn",
		"--dht-file-path=" + filepath.Join(work, "dht.dat"), "--dht-file-path6=" + filepath.Join(work, "dht6.dat"),
		"--bt-save-metadata=true", "--follow-torrent=true",
		"--listen-port=" + strconv.Itoa(peerPort), "--dht-listen-port=" + strconv.Itoa(peerPort),
		"--max-concurrent-downloads=" + optionString(e.settings["max_concurrent_downloads"]),
	}
	if trackers := setting[string](e.settings, "bt_tracker"); trackers != "" {
		args = append(args, "--bt-tracker="+strings.Join(splitList(trackers), ","))
	}
	if stat, err := os.Stat(session); err == nil && stat.Size() > 0 {
		args = append(args, "--input-file="+session)
	}
	a.process = exec.Command(binary, args...)
	a.process.Dir, a.process.Stderr, a.process.Stdout = work, &a.log, &a.log
	hideEngineConsole(a.process)
	if err := a.process.Start(); err != nil {
		return nil, err
	}
	go func() {
		_ = a.process.Wait()
		close(a.exited)
	}()
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-a.exited:
			return nil, fmt.Errorf("aria2 exited during startup: %s", a.log.status())
		case <-timer.C:
			a.stop()
			return nil, fmt.Errorf("aria2 did not start: %s", a.log.status())
		case <-tick.C:
			if a.rpcWithTimeout(250*time.Millisecond, "getVersion", nil) == nil {
				return a, nil
			}
		}
	}
}

func (a *ariaSession) stop() {
	if a.stopMapping != nil {
		a.stopMapping()
	}
	select {
	case <-a.exited:
	default:
		_ = a.rpcWithTimeout(time.Second, "saveSession", nil)
		_ = a.rpcWithTimeout(time.Second, "shutdown", nil)
		select {
		case <-a.exited:
		case <-time.After(4 * time.Second):
			_ = a.process.Process.Kill()
			<-a.exited
		}
	}
	a.client.CloseIdleConnections()
}

func optionString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func splitList(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t' })
}
