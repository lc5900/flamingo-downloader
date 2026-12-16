package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (e *engine) startBridge() {
	if e.bridge != nil {
		_ = e.bridge.Close()
		e.bridge = nil
	}
	e.bridgeError = ""
	if !setting[bool](e.settings, "browser_bridge_enabled") {
		return
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(integerSetting(e.settings, "browser_bridge_port")))
	listen, err := net.Listen("tcp4", addr)
	if err != nil {
		e.bridgeError = err.Error()
		e.log("bridge", e.bridgeError)
		return
	}
	server := &http.Server{
		Addr: addr, Handler: http.HandlerFunc(e.serveBridge), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	e.bridge = server
	go func() { _ = server.Serve(listen) }()
}

func trustedOrigin(origin, allowlist string) bool {
	if origin == "" {
		return true
	}
	for _, allowed := range splitList(allowlist) {
		if allowed == "*" || allowed == origin ||
			((allowed == "chrome-extension://" || allowed == "moz-extension://") && strings.HasPrefix(origin, allowed)) {
			return true
		}
	}
	return false
}

func (e *engine) serveBridge(w http.ResponseWriter, r *http.Request) {
	reply := func(status int, value object) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	fail := func(status int, message string) { reply(status, object{"ok": false, "error": message}) }

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.bridge == nil || r.Host != e.bridge.Addr {
		fail(http.StatusForbidden, "invalid host")
		return
	}
	origin := r.Header.Get("Origin")
	if !trustedOrigin(origin, setting[string](e.settings, "browser_bridge_allowed_origins")) {
		fail(http.StatusForbidden, "forbidden_origin")
		return
	}
	if origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Add("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Token")
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// The HTTP health probe checks the same token as the add route.
	token := setting[string](e.settings, "browser_bridge_token")
	if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(token)) != 1 {
		fail(http.StatusUnauthorized, "unauthorized")
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/health" {
		reply(http.StatusOK, object{"ok": true})
		return
	}
	scope := "read"
	if r.Method == http.MethodPost {
		scope = "add"
		if strings.HasSuffix(r.URL.Path, "/actions") {
			scope = "control"
		}
	}
	if r.URL.Path != "/add" && !slices.Contains(splitList(setting[string](e.settings, "local_api_scopes")), scope) {
		fail(http.StatusForbidden, "scope_denied")
		return
	}
	read := func() (object, error) {
		var args object
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		err := decoder.Decode(&args)
		return args, err
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/health":
		reply(http.StatusOK, object{"ok": true, "stats": e.stats()})
	case r.Method == http.MethodGet && r.URL.Path == "/api/stats":
		reply(http.StatusOK, object{"ok": true, "data": e.stats()})
	case r.Method == http.MethodGet && r.URL.Path == "/api/tasks":
		items := e.tasks()
		status := r.URL.Query().Get("status")
		if status != "" {
			items = slices.DeleteFunc(items, func(t task) bool { return t.Status != status })
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		limit := 200
		if parse, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil {
			limit = min(max(parse, 0), 5000)
		}
		offset = min(max(offset, 0), len(items))
		reply(http.StatusOK, object{"ok": true, "data": items[offset:min(offset+limit, len(items))]})
	case r.Method == http.MethodPost && (r.URL.Path == "/add" || r.URL.Path == "/api/tasks"):
		payload, err := read()
		if err != nil {
			fail(http.StatusBadRequest, "invalid request body")
			return
		}
		id, kind, err := e.bridgeAdd(payload, r.URL.Path == "/add")
		if err != nil {
			reply(http.StatusBadRequest, object{"ok": false, "error": "bridge_add_failed", "detail": err.Error()})
			return
		}
		response := object{"ok": true, "task_id": id, "mode": kind}
		if kind == "ffmpeg_merge" {
			response["output_path"] = e.records[id].Merge["output_path"]
		}
		reply(http.StatusOK, response)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/tasks/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/tasks/")
		item, err := e.record(id)
		if err != nil {
			fail(http.StatusNotFound, err.Error())
			return
		}
		reply(http.StatusOK, object{"ok": true, "task": item.task, "files": item.Files})
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/tasks/") && strings.HasSuffix(r.URL.Path, "/actions"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/tasks/"), "/actions")
		args, err := read()
		if err != nil {
			fail(http.StatusBadRequest, "invalid request body")
			return
		}
		action := setting[string](args, "action")
		switch action {
		case "open_dir":
			args["action"] = "open_directory"
		case "set_category":
			args["action"] = "category"
		case "pause", "resume", "retry", "remove", "open_file":
		default:
			fail(http.StatusBadRequest, "unsupported action")
			return
		}
		if _, err := e.change(id, args); err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
		reply(http.StatusOK, object{"ok": true, "task_id": id})
	default:
		fail(http.StatusNotFound, "not found")
	}
}

func (e *engine) bridgeAdd(payload object, fromBrowser bool) (string, string, error) {
	source := strings.TrimSpace(setting[string](payload, "magnet"))
	if source == "" {
		source = strings.TrimSpace(setting[string](payload, "url"))
	}
	if !validSource(source) || sourceKind(source) == "torrent" {
		return "", "", errors.New("invalid URL or magnet")
	}
	u, err := url.Parse(source)
	if err != nil || !slices.Contains([]string{"http", "https", "ftp", "magnet"}, u.Scheme) {
		return "", "", errors.New("unsupported URL scheme")
	}
	args := object{}
	for _, key := range []string{"save_dir", "category", "referer", "user_agent", "headers"} {
		if v := payload[key]; v != nil {
			args[key] = v
		}
	}
	ext := strings.ToLower(u.Path)
	if fromBrowser && setting[bool](e.settings, "media_merge_enabled") &&
		(strings.HasSuffix(ext, ".m3u8") || strings.HasSuffix(ext, ".mpd")) {
		id, err := e.addMerge(source, args)
		return id, "ffmpeg_merge", err
	}
	id, err := e.add(source, args)
	return id, "aria2", err
}

func (e *engine) stats() object {
	states, health := map[string]int{}, map[string]int{}
	var down, up int64
	for _, r := range e.records {
		states[r.Status]++
		value := r.Health
		if value == "" {
			value = "normal"
		}
		health[value]++
		down += r.Speed
		up += r.Upload
	}
	return object{"tasks_total": len(e.records), "by_status": states, "by_health": health,
		"active_download_speed": down, "active_upload_speed": up}
}
