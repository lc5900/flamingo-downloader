package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type object = map[string]any

var errEngineDisconnected = errors.New("download engine disconnected")

type engine struct {
	cmd       *exec.Cmd
	input     io.WriteCloser
	output    *bufio.Scanner
	log       *logTail
	mu        sync.Mutex
	next      uint64
	closeOnce sync.Once
}

// Reserve stdout for messages. Keep only enough stderr to diagnose startup failures.
type logTail struct {
	mu   sync.Mutex
	text string
}

func (l *logTail) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	const limit = 8192
	if len(p) >= limit {
		l.text = string(p[len(p)-limit:])
	} else {
		l.text += string(p)
		if len(l.text) > limit {
			l.text = l.text[len(l.text)-limit:]
		}
	}
	return len(p), nil
}

func (l *logTail) status() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(l.text)
}

func findEngine() string {
	name := "flamingo_engine"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	for _, path := range []string{
		filepath.Join(dir, name),
		filepath.Join(dir, "..", "Resources", name),
		filepath.Join("resources", name),
		filepath.Join("..", "target", "debug", name),
		filepath.Join("..", "target", "release", name),
		filepath.Join("target", "debug", name),
	} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			absolute, err := filepath.Abs(path)
			if err == nil {
				return absolute
			}
		}
	}
	return name
}

func launchEngine(path, profile string) (*engine, error) {
	cmd := exec.Command(path, profile)
	cmd.Env = append(os.Environ(),
		"FLAMINGO_RESOURCE_DIR="+profile,
		"FLAMINGO_NATIVE_RESOURCES="+filepath.Dir(cmd.Path),
	)
	hideEngineConsole(cmd)
	log := &logTail{}
	cmd.Stderr = log
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, fmt.Errorf("start download engine (%s): %w", path, err)
	}
	s := bufio.NewScanner(output)
	s.Buffer(make([]byte, 64<<10), 128<<20)
	return &engine{cmd: cmd, input: input, output: s, log: log}, nil
}

func (e *engine) call(method string, data any, result any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.next++
	request := struct {
		ID     uint64 `json:"id"`
		Method string `json:"method"`
		Data   any    `json:"data,omitempty"`
	}{e.next, method, data}
	if err := json.NewEncoder(e.input).Encode(request); err != nil {
		return fmt.Errorf("%w: send %s: %v", errEngineDisconnected, method, err)
	}
	if !e.output.Scan() {
		if err := e.output.Err(); err != nil {
			return fmt.Errorf("%w: %v", errEngineDisconnected, err)
		}
		if message := e.log.status(); message != "" {
			return fmt.Errorf("%w: %s", errEngineDisconnected, message)
		}
		return errEngineDisconnected
	}
	var reply struct {
		ID    uint64          `json:"id"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
	}
	if err := json.Unmarshal(e.output.Bytes(), &reply); err != nil {
		return fmt.Errorf("%w: read %s reply: %v", errEngineDisconnected, method, err)
	}
	if reply.ID != e.next {
		return fmt.Errorf("%w: unexpected reply ID", errEngineDisconnected)
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	if result == nil || bytes.Equal(reply.Data, []byte("null")) {
		return nil
	}
	return json.Unmarshal(reply.Data, result)
}

func (e *engine) close() {
	e.closeOnce.Do(e.shutdown)
}

func (e *engine) shutdown() {
	// EOF asks the engine to persist the session and shut down aria2.
	e.input.Close()
	exited := make(chan struct{})
	go func() {
		e.mu.Lock()
		e.cmd.Wait()
		e.mu.Unlock()
		close(exited)
	}()
	select {
	case <-exited:
	case <-time.After(8 * time.Second):
		e.cmd.Process.Kill()
		<-exited
	}
}
