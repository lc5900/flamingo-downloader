package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

func encodeObject(value any) (string, error) {
	body, err := json.Marshal(value)
	return string(body), err
}

func (e *engine) storage() object {
	dir := setting[string](e.settings, "download_dir")
	free := int64(0)
	for path := dir; ; path = filepath.Dir(path) {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			free = freeSpace(path)
			break
		}
		if filepath.Dir(path) == path {
			break
		}
	}
	return object{"download_dir": dir, "free_bytes": free}
}

func (e *engine) tool(args object) (any, error) {
	switch action := setting[string](args, "action"); action {
	case "pause_all", "resume_all", "clear_completed":
		var ids []string
		taskAction := "remove"
		for _, r := range e.records {
			switch action {
			case "pause_all":
				taskAction = "pause"
				if r.Status != "active" && r.Status != "queued" && r.Status != "metadata" {
					continue
				}
			case "resume_all":
				taskAction = "resume"
				if r.Status != "paused" {
					continue
				}
			case "clear_completed":
				if r.Status != "completed" {
					continue
				}
			}
			ids = append(ids, r.ID)
		}
		return runBatch(ids, func(id string) (any, error) {
			return e.change(id, object{"action": taskAction})
		}), nil
	case "detect_engine":
		return e.ariaPaths(), nil
	case "bridge_status":
		info := object{"enabled": e.bridge != nil, "error": e.bridgeError}
		if e.bridge != nil {
			info["endpoint"] = "http://" + e.bridge.Addr + "/add"
		}
		return info, nil
	case "rotate_token":
		next := maps.Clone(e.settings)
		token := randomHex(24)
		next["browser_bridge_token"] = token
		if err := saveJSON(e.db, putSettings, "settings", next); err != nil {
			return nil, err
		}
		e.settings = next
		e.log("bridge", "Token rotated")
		return token, nil
	case "logs":
		return e.logs()
	case "clear_logs":
		_, err := e.db.Exec("DELETE FROM native_logs")
		return nil, err
	case "export":
		return e.export()
	case "import":
		return e.importSnapshot(setting[string](args, "snapshot"))
	case "reset":
		token := e.settings["browser_bridge_token"]
		next := defaultSettings(e.profile)
		next["browser_bridge_token"] = token
		if err := saveJSON(e.db, putSettings, "settings", next); err != nil {
			return nil, err
		}
		e.settings = next
		if e.aria != nil {
			e.aria.stop()
			e.aria = nil
		}
		e.startBridge()
		return "Preferences reset", nil
	case "restart":
		if e.aria != nil {
			e.aria.stop()
			e.aria = nil
		}
		if err := e.ensureAria(); err != nil {
			return nil, err
		}
		return "aria2 started", e.reconcile()
	case "ping":
		version, err := e.ariaVersion()
		if err != nil {
			return nil, err
		}
		return "ok (aria2 " + version + ")", nil
	case "save_session":
		if err := e.ensureAria(); err != nil {
			return nil, err
		}
		return "Session saved", e.aria.rpc("saveSession", nil)
	case "runtime":
		r, err := e.record(setting[string](args, "id"))
		if err != nil {
			return nil, err
		}
		info := object{"task": r.task, "files": r.Files, "merge": r.Merge}
		if e.aria != nil && r.GID != "" {
			var (
				peers, servers []object
				options        object
			)
			_ = e.aria.rpc("getPeers", &peers, r.GID)
			_ = e.aria.rpc("getServers", &servers, r.GID)
			_ = e.aria.rpc("getOption", &options, r.GID)
			if options != nil {
				for _, key := range []string{"header", "http-user", "http-passwd", "ftp-user", "ftp-passwd", "all-proxy-passwd"} {
					delete(options, key)
				}
			}
			info["peers"], info["servers"], info["options"] = peers, servers, options
		}
		return info, nil
	case "diagnostics", "startup_check", "debug_bundle":
		info := e.diagnostics()
		if action == "debug_bundle" {
			return e.saveDiagnostics(info)
		}
		return info, nil
	case "check_engine_update", "update_engine":
		return e.updateAria(action == "update_engine")
	case "app_update":
		return object{"mode": "manual_release", "current_version": mygo.App.Version(), "channel": "native",
			"url": "https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml?query=branch%3Amain"}, nil
	default:
		return nil, fmt.Errorf("unknown service tool %q", action)
	}
}

func (e *engine) diagnostics() object {
	paths := e.ariaPaths()
	version, err := e.ariaVersion()
	problem, tail := "", ""
	if err != nil {
		problem = err.Error()
	}
	if e.aria != nil {
		tail = e.aria.log.status()
	}
	free := e.storage()
	return object{"aria2_paths": paths, "aria2_bin_exists": len(paths) != 0, "version": version,
		"rpc_ready": err == nil, "aria2_error": problem, "stderr_tail": tail, "ffmpeg_bin_path": e.ffmpegPath(),
		"storage": free, "browser_bridge_enabled": e.bridge != nil, "browser_bridge_error": e.bridgeError,
		"stats": e.stats()}
}

func (e *engine) saveDiagnostics(info object) (string, error) {
	path := filepath.Join(e.profile, "runtime", "diagnostics-"+time.Now().Format("20060102-150405")+".json")
	// Process stderr can contain URLs with embedded credentials.
	delete(info, "stderr_tail")
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0600)
}

type transferExport struct {
	Version    int                `json:"version"`
	ExportedAt int64              `json:"exported_at"`
	Tasks      []transferRecord   `json:"tasks"`
	Files      []exportedTaskFile `json:"task_files"`
}

type exportedTaskFile struct {
	ID string `json:"task_id"`
	taskFile
}

func (e *engine) export() (string, error) {
	snapshot := transferExport{Version: 1, ExportedAt: time.Now().Unix(), Tasks: []transferRecord{}, Files: []exportedTaskFile{}}
	for _, item := range e.tasks() {
		r := e.records[item.ID]
		record := *r
		record.Options, record.Files, record.GID = nil, nil, ""
		snapshot.Tasks = append(snapshot.Tasks, record)
		for _, file := range r.Files {
			snapshot.Files = append(snapshot.Files, exportedTaskFile{ID: r.ID, taskFile: file})
		}
	}
	return encodeObject(snapshot)
}

func (e *engine) importSnapshot(data string) (object, error) {
	var bundle transferExport
	if err := json.Unmarshal([]byte(data), &bundle); err != nil {
		return nil, err
	}
	if bundle.Version != 1 || len(bundle.Tasks) > 50000 {
		return nil, errors.New("unsupported task export or too many tasks")
	}
	files := map[string][]taskFile{}
	for _, f := range bundle.Files {
		files[f.ID] = append(files[f.ID], f.taskFile)
	}
	tx, err := e.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	records := map[string]*transferRecord{}
	count := 0
	for _, record := range bundle.Tasks {
		if record.ID == "" || !validSource(record.Source) || !filepath.IsAbs(record.Directory) || record.Status == "removed" {
			continue
		}
		if _, found := e.records[record.ID]; found {
			continue
		}
		if _, found := records[record.ID]; found {
			continue
		}
		record.GID, record.Options, record.Seeding, record.RetryAt = "", nil, false, 0
		record.Files = nil
		for _, f := range files[record.ID] {
			if rel, err := filepath.Rel(record.Directory, f.Path); err == nil && filepath.IsLocal(rel) && rel != "." {
				record.Files = append(record.Files, f)
			}
		}
		record.Speed, record.Upload = 0, 0
		if record.Status != "completed" && record.Status != "error" {
			record.Status = "paused"
		}
		if strings.ContainsAny(record.ID, "/\\") {
			record.ID = randomHex(12)
		}
		if err := saveJSON(tx, putRecord, record.ID, &record); err != nil {
			return nil, err
		}
		records[record.ID] = &record
		count += len(record.Files)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	maps.Copy(e.records, records)
	return object{"imported_tasks": len(records), "imported_files": count}, nil
}
