package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (e *engine) ffmpegPath() string {
	if manual := setting[string](e.settings, "ffmpeg_bin_path"); manual != "" {
		return manual
	}
	if bin, err := exec.LookPath("ffmpeg"); err == nil {
		return bin
	}
	for _, bin := range []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/usr/bin/ffmpeg"} {
		if info, err := os.Stat(bin); err == nil && !info.IsDir() {
			return bin
		}
	}
	return ""
}

func (e *engine) addMerge(source string, options object) (string, error) {
	if !setting[bool](e.settings, "media_merge_enabled") {
		return "", errors.New("enable media merging in Preferences → Engine")
	}
	u, err := url.Parse(source)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("FFmpeg requires an HTTP or HTTPS media URL")
	}
	dir, category := e.destination(source, options)
	if !filepath.IsAbs(dir) {
		return "", errors.New("download folder must be an absolute path")
	}
	name := setting[string](options, "out")
	format := setting[string](options, "merge_format")
	if format == "" {
		format = "mp4"
	}
	switch format {
	case "mp4", "mkv", "ts", "m4a":
	default:
		return "", errors.New("choose mp4, mkv, ts or m4a for media merging")
	}
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(u.Path), filepath.Ext(u.Path))
	}
	if !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:") {
		return "", errors.New("media output name must be a file name")
	}
	if !strings.HasSuffix(strings.ToLower(name), "."+format) {
		name += "." + format
	}
	id, now := randomHex(12), time.Now().Unix()
	record := &transferRecord{
		task: task{ID: id, Name: name, Source: source, Kind: "http", Status: "queued",
			Directory: dir, Category: category, Updated: now},
		Created: now, Options: options,
		Merge: object{"input_url": source, "output_path": filepath.Join(dir, name),
			"created_at": now, "status": "queued", "updated_at": now},
	}
	if err := e.startMerge(record); err != nil {
		return "", err
	}
	return id, nil
}

func (e *engine) startMerge(r *transferRecord) error {
	if _, active := e.merges[r.ID]; active {
		return errors.New("a media transfer is already running")
	}
	binary := e.ffmpegPath()
	if binary == "" {
		return errors.New("FFmpeg is unavailable")
	}
	output := setting[string](r.Merge, "output_path")
	if !filepath.IsAbs(output) || filepath.Clean(filepath.Dir(output)) != filepath.Clean(r.Directory) {
		return errors.New("invalid media output path")
	}
	if err := os.MkdirAll(r.Directory, 0700); err != nil {
		return err
	}
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		return fmt.Errorf("media output already exists or is inaccessible: %s", output)
	}
	temp := filepath.Join(r.Directory, ".flamingo-"+randomHex(10)+filepath.Ext(output))
	ctx, cancel := context.WithCancel(e.ctx)
	args := []string{"-nostdin", "-n", "-loglevel", "warning",
		"-protocol_whitelist", "http,https,tcp,tls,crypto"}
	headers := populate[[]string](r.Options["headers"])
	for key, label := range map[string]string{"user_agent": "User-Agent", "referer": "Referer"} {
		if value := setting[string](r.Options, key); value != "" {
			headers = append(headers, label+": "+value)
		}
	}
	for _, header := range headers {
		if strings.ContainsAny(header, "\r\n") {
			cancel()
			return errors.New("each media request header must be a single line")
		}
	}
	if len(headers) != 0 {
		args = append(args, "-headers", strings.Join(headers, "\r\n")+"\r\n")
	}
	args = append(args, "-i", r.Source, "-map", "0:v?", "-map", "0:a?", "-c", "copy", temp)
	process := exec.CommandContext(ctx, binary, args...)
	tail := &logTail{}
	process.Stderr = tail
	hideEngineConsole(process)
	if err := process.Start(); err != nil {
		cancel()
		return err
	}
	r.Status, r.Error, r.ErrorCode, r.Updated = "active", "", "", time.Now().Unix()
	r.Merge["status"], r.Merge["updated_at"] = "active", r.Updated
	if err := e.save(r); err != nil {
		cancel()
		_ = process.Wait()
		_ = os.Remove(temp)
		return err
	}
	if e.merges == nil {
		e.merges = map[string]context.CancelFunc{}
	}
	e.merges[r.ID] = cancel
	id := r.ID
	e.workers.Go(func() {
		err := process.Wait()
		exitedNormally := err == nil
		cancel()
		e.mu.Lock()
		defer e.mu.Unlock()
		defer os.Remove(temp)
		delete(e.merges, id)
		r, exists := e.records[id]
		if !exists {
			return
		}
		r.Updated = time.Now().Unix()
		r.Merge["updated_at"] = r.Updated
		if r.Status == "paused" || e.closed {
			r.Status, r.Merge["status"] = "paused", "paused"
			_ = e.save(r)
			return
		}
		if exitedNormally {
			err = os.Link(temp, output)
		}
		if err == nil {
			info, statErr := os.Stat(output)
			if statErr != nil {
				err = statErr
			} else {
				r.Status, r.Health = "completed", "normal"
				r.Total, r.Done = info.Size(), info.Size()
				r.Files = []taskFile{{Path: output, Length: r.Total, Done: r.Done, Selected: true}}
			}
		}
		if err != nil {
			r.Status, r.Health, r.Error = "error", "merge_failed", err.Error()
			if tail.status() != "" {
				r.Error += ": " + tail.status()
			}
			r.Remediation = "Check FFmpeg and the stream URL before retrying."
		}
		r.Merge["status"], r.Merge["error_message"] = r.Status, r.Error
		if e.save(r) == nil {
			e.completed(r)
		}
	})
	e.log("media_merge", id)
	return nil
}

func (e *engine) changeMerge(r *transferRecord, action string) error {
	switch action {
	case "pause", "stop_seeding":
		cancel, ok := e.merges[r.ID]
		if !ok {
			return errors.New("no media transfer is running")
		}
		r.Status, r.Merge["status"] = "paused", "paused"
		cancel()
		return e.save(r)
	case "resume":
		return e.startMerge(r)
	default:
		return errors.New("this action is unavailable for a media merge")
	}
}

func (e *engine) completed(r *transferRecord) {
	e.log(r.Status, r.ID)
	if r.Status == "completed" {
		e.completions = append(e.completions, r.task)
	}
	if r.Status == "completed" && !r.Seeding && setting[bool](e.settings, "auto_delete_control_files") {
		if root, err := os.OpenRoot(r.Directory); err == nil {
			for _, file := range r.Files {
				if rel, err := filepath.Rel(r.Directory, file.Path); err == nil && filepath.IsLocal(rel) {
					if info, err := root.Lstat(rel + ".aria2"); err == nil && info.Mode().IsRegular() {
						_ = root.Remove(rel + ".aria2")
					}
				}
			}
			root.Close()
		}
	}
	if r.Status == "error" && (!setting[bool](e.settings, "completion_hook_on_error") || r.RetryAt != 0) {
		return
	}
	endpoint := setting[string](e.settings, "completion_webhook_url")
	command := setting[string](e.settings, "completion_command")
	if endpoint == "" && command == "" {
		return
	}
	event := object{"event": r.Status, "task_id": r.ID, "task_name": r.Name,
		"task_status": r.Status, "task_source": r.Source, "save_dir": r.Directory}
	payload := object{"event": r.Status, "task": r.task}
	e.workers.Go(func() {
		if endpoint != "" {
			if err := sendCompletionWebhook(e.ctx, endpoint, payload); err != nil {
				e.log("webhook", err.Error())
			}
		}
		if command != "" {
			if err := runCompletionCommand(e.ctx, command, event); err != nil {
				e.log("completion_command", err.Error())
			}
		}
	})
}

func sendCompletionWebhook(ctx context.Context, endpoint string, event object) error {
	data, err := encodeObject(event)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(data))
	if err != nil || (request.URL.Scheme != "http" && request.URL.Scheme != "https") {
		return errors.New("invalid completion webhook URL")
	}
	request.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 8 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode/100 != 2 {
		return errors.New("completion webhook returned " + response.Status)
	}
	return nil
}

func runCompletionCommand(ctx context.Context, command string, event object) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Values come from files and remote URLs. Pass them in environment
	// variables so substitution cannot introduce shell operators.
	environment := os.Environ()
	for key, value := range event {
		name := "FLAMINGO_" + strings.ToUpper(key)
		environment = append(environment, name+"="+optionString(value))
		reference := "\"" + string('$') + "{" + name + "}\""
		if runtime.GOOS == "windows" {
			reference = "$env:" + name
		}
		command = strings.ReplaceAll(command, "{"+key+"}", reference)
	}
	process := exec.CommandContext(ctx, "sh", "-c", command)
	if runtime.GOOS == "windows" {
		process = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command)
	}
	process.Env = environment
	hideEngineConsole(process)
	return process.Run()
}
