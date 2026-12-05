package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type ariaFile struct {
	Path      string
	Length    int64 `json:"length,string"`
	Completed int64 `json:"completedLength,string"`
	Selected  string
}

type ariaTask struct {
	GID          string
	Status       string
	Directory    string `json:"dir"`
	Total        int64  `json:"totalLength,string"`
	Done         int64  `json:"completedLength,string"`
	Speed        int64  `json:"downloadSpeed,string"`
	Upload       int64  `json:"uploadSpeed,string"`
	Connections  int64  `json:"connections,string"`
	ErrorCode    string
	ErrorMessage string
	FollowedBy   []string
	Files        []ariaFile
	Seeder       string
	BitTorrent   struct {
		Info struct{ Name string }
	}
}

func sourceKind(source string) string {
	if strings.HasPrefix(strings.ToLower(source), "magnet:") {
		return "magnet"
	}
	u, _ := url.Parse(source)
	path := source
	if u != nil && u.Host != "" {
		path = u.Path
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".torrent":
		if filepath.IsAbs(source) {
			return "torrent"
		}
	case ".metalink", ".meta4":
		return "metalink"
	}
	return "http"
}

func (e *engine) tasks() []task {
	items := make([]task, 0, len(e.records))
	for _, record := range e.records {
		items = append(items, record.task)
	}
	slices.SortFunc(items, func(a, b task) int {
		if a.Updated != b.Updated {
			if a.Updated > b.Updated {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return items
}

func (e *engine) add(source string, options object) (string, error) {
	source = strings.TrimSpace(source)
	if !validSource(source) {
		return "", errors.New("enter a valid URL, magnet link, torrent or Metalink file")
	}
	if u, err := url.Parse(source); err == nil && setting[bool](e.settings, "media_merge_enabled") &&
		(strings.HasSuffix(strings.ToLower(u.Path), ".m3u8") || strings.HasSuffix(strings.ToLower(u.Path), ".mpd")) {
		return e.addMerge(source, options)
	}
	directory, category := e.destination(source, options)
	if !filepath.IsAbs(directory) {
		return "", errors.New("download folder must be an absolute path")
	}
	name := setting[string](options, "out")
	if name != "" && (!filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:")) {
		return "", errors.New("output name must be a file name")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	if err := e.ensureAria(); err != nil {
		return "", err
	}
	now := time.Now().Unix()
	r := &transferRecord{
		task: task{ID: randomHex(12), Source: source, Kind: sourceKind(source), Status: "queued",
			Category: category, Directory: directory, Name: name, Updated: now,
			Expected: setting[string](options, "checksum_value")},
		Created: now, GID: randomHex(8), Options: maps.Clone(options),
	}
	if err := e.save(r); err != nil {
		return "", err
	}
	if err := e.enqueue(r, false, source); err != nil {
		// Preserve a record if aria2 accepted the request but the response
		// was interrupted. Reconciliation can recover it by our assigned GID.
		var rpcErr *ariaError
		if errors.As(err, &rpcErr) || filepath.IsAbs(source) {
			if _, dbErr := e.db.Exec("DELETE FROM native_tasks WHERE id = ?", r.ID); dbErr == nil {
				delete(e.records, r.ID)
			}
		}
		return "", err
	}
	e.log("add", r.ID)
	return r.ID, nil
}

func (e *engine) enqueue(r *transferRecord, paused bool, source string) error {
	if (r.Kind == "magnet" || r.Kind == "torrent") && setting[bool](e.settings, "enable_upnp") {
		e.mapPeerPort()
	}
	opts := e.ariaOptions(r)
	opts["pause"] = strconv.FormatBool(paused)
	if filepath.IsAbs(source) {
		data, err := readInputFile(source, 16<<20)
		if err != nil {
			return err
		}
		input := base64.StdEncoding.EncodeToString(data)
		if r.Kind == "metalink" {
			var gids []string
			if err := e.aria.rpc("addMetalink", &gids, input, opts); err != nil {
				return err
			}
			if len(gids) == 0 {
				return errors.New("aria2 found no Metalink downloads")
			}
			r.GID = gids[0]
			for _, gid := range gids[1:] {
				if err := e.addChild(r, gid); err != nil {
					return err
				}
			}
			return e.save(r)
		}
		return e.aria.rpc("addTorrent", nil, input, []string{}, opts)
	}
	return e.aria.rpc("addUri", nil, []string{source}, opts)
}

func (e *engine) ariaOptions(r *transferRecord) object {
	options := object{"gid": r.GID, "dir": r.Directory, "continue": "true"}
	for _, key := range []string{"out", "max_connection_per_server", "split", "max_download_limit",
		"max_upload_limit", "seed_ratio", "seed_time", "user_agent", "referer"} {
		if value := optionString(r.Options[key]); value != "" {
			options[strings.ReplaceAll(key, "_", "-")] = value
		}
	}
	if options["max-connection-per-server"] == nil {
		options["max-connection-per-server"] = optionString(e.settings["max_connection_per_server"])
	}
	headers := populate[[]string](r.Options["headers"])
	if len(headers) != 0 {
		options["header"] = headers
	}
	if algorithm := setting[string](r.Options, "checksum_algorithm"); algorithm != "" && r.Expected != "" && r.Kind == "http" {
		options["checksum"] = strings.ToLower(algorithm) + "=" + strings.ToLower(r.Expected)
	}
	return options
}

func (e *engine) addChild(r *transferRecord, gid string) error {
	for _, item := range e.records {
		if item.GID == gid {
			return nil
		}
	}
	child := *r
	child.ID, child.GID = randomHex(12), gid
	child.Name, child.Files = "", nil
	return e.save(&child)
}

func (e *engine) reconcile() error {
	if err := e.ensureAria(); err != nil {
		return err
	}
	if err := e.applyBandLimit(); err != nil {
		return err
	}
	known := map[string]ariaTask{}
	for _, method := range []string{"tellActive", "tellWaiting", "tellStopped"} {
		var items []ariaTask
		if method == "tellActive" {
			if err := e.aria.rpc(method, &items); err != nil {
				return err
			}
		} else if err := e.aria.rpc(method, &items, 0, 10000); err != nil {
			return err
		}
		for _, item := range items {
			known[item.GID] = item
		}
	}
	now := time.Now().Unix()
	for _, item := range slices.Collect(maps.Values(e.records)) {
		if item.Merge != nil {
			continue
		}
		state, ok := known[item.GID]
		if ok && len(state.FollowedBy) > 0 {
			item.GID = state.FollowedBy[0]
			for _, gid := range state.FollowedBy[1:] {
				if err := e.addChild(item, gid); err != nil {
					return err
				}
			}
			if err := e.save(item); err != nil {
				return err
			}
			state, ok = known[item.GID]
		}
		if ok {
			if err := e.applyStatus(item, state, now); err != nil {
				return err
			}
		} else if item.Status == "active" || item.Status == "queued" || item.Status == "paused" || item.Status == "metadata" {
			if item.GID == "" {
				item.GID = randomHex(8)
			}
			if err := e.enqueue(item, item.Status == "paused", item.Source); err != nil {
				item.Status, item.Error, item.Health = "error", err.Error(), "engine_unreachable"
			}
			if err := e.save(item); err != nil {
				return err
			}
		}
		if item.RetryAt > 0 && item.RetryAt <= now && item.Status == "error" {
			if _, err := e.retry(item); err != nil {
				e.log("retry_failed", item.ID+": "+err.Error())
			}
		}
	}
	return e.pruneHistory(now)
}

func (e *engine) applyStatus(r *transferRecord, state ariaTask, now int64) error {
	before := r.task
	wasSeeding := r.Seeding
	status := state.Status
	r.Seeding = false
	switch status {
	case "waiting":
		status = "queued"
	case "complete":
		status = "completed"
	case "removed":
		status = "error"
	case "active":
		if state.Seeder == "true" {
			status, r.Seeding = "completed", true
		} else if r.Kind == "magnet" && state.BitTorrent.Info.Name == "" && state.Total == 0 {
			status = "metadata"
		}
	}
	if status == "metadata" {
		if before.Status != "metadata" {
			r.Updated = now
		} else if limit := integerSetting(e.settings, "metadata_timeout_secs"); limit > 0 && now-r.Updated >= int64(limit) {
			_ = e.aria.rpc("forceRemove", nil, r.GID)
			status, state.ErrorMessage = "error", "BitTorrent metadata timed out"
			state.ErrorCode = "metadata_timeout"
		}
	}
	r.Status, r.Total, r.Done, r.Speed, r.Upload, r.Connections = status, state.Total, state.Done, state.Speed, state.Upload, state.Connections
	r.ErrorCode, r.Error = state.ErrorCode, state.ErrorMessage
	if status == "error" && r.Error == "" {
		r.Error = "The transfer was stopped by aria2"
	}
	files := make([]taskFile, 0, len(state.Files))
	for _, f := range state.Files {
		if f.Path != "" && !strings.HasPrefix(f.Path, "[METADATA]") {
			files = append(files, taskFile{Path: f.Path, Length: f.Length, Done: f.Completed, Selected: f.Selected == "true"})
		}
	}
	if state.BitTorrent.Info.Name != "" {
		r.Name = state.BitTorrent.Info.Name
	} else if len(files) > 0 {
		r.Name = filepath.Base(files[0].Path)
	}
	r.Health, r.Remediation = classifyStatus(status, r.ErrorCode, r.Error)
	finished := before.Status != status && (status == "completed" || status == "error")
	if finished {
		if status == "error" && r.Health == "network_unstable" && r.RetryCount < int64(integerSetting(e.settings, "retry_max_attempts")) {
			backoff := int64(integerSetting(e.settings, "retry_backoff_secs"))
			r.RetryAt = now + max(1, backoff)*(1<<min(r.RetryCount, 6))
		}
		if status == "completed" && r.Expected != "" && setting[string](r.Options, "checksum_algorithm") != "" && r.Kind == "http" {
			r.Checksum, r.Actual = "verified", r.Expected
		}
	}
	if status == "error" && (state.ErrorCode == "32" || strings.Contains(strings.ToLower(r.Error), "checksum")) {
		r.Checksum = "mismatch"
	}
	if r.task == before && r.Seeding == wasSeeding && (len(files) == 0 || slices.Equal(r.Files, files)) {
		return nil
	}
	if len(files) != 0 {
		r.Files = files
	}
	if status != "metadata" {
		r.Updated = now
	}
	if err := e.save(r); err != nil {
		return err
	}
	if finished {
		e.completed(r)
	}
	return nil
}

func classifyStatus(status, code, message string) (string, string) {
	if status == "metadata" {
		return "metadata_pending", "Wait for a peer to supply the torrent metadata."
	}
	if status != "error" {
		return "normal", ""
	}
	message = strings.ToLower(message)
	switch {
	case code == "9" || strings.Contains(message, "no space"):
		return "disk_full", "Free disk space or choose a different download folder."
	case code == "24" || strings.Contains(message, "401"):
		return "auth_required", "Check the credentials or request headers."
	case strings.Contains(message, "403") || strings.Contains(message, "expired"):
		return "url_expired", "Check access or recapture the source URL."
	case code == "2" || code == "6" || code == "19" || code == "29" ||
		strings.Contains(message, "timeout") || strings.Contains(message, "connect"):
		return "network_unstable", "Check the connection and retry."
	default:
		return "unknown_error", "Inspect the failure details before retrying."
	}
}

func (e *engine) retry(r *transferRecord) (any, error) {
	if r.Merge != nil {
		return nil, e.startMerge(r)
	}
	if err := e.ensureAria(); err != nil {
		return nil, err
	}
	old := r.GID
	previous := *r
	r.GID, r.Error, r.ErrorCode, r.Health, r.RetryAt = randomHex(8), "", "", "", 0
	r.Status, r.Updated = "queued", time.Now().Unix()
	r.RetryCount++
	if err := e.save(r); err != nil {
		*r = previous
		return nil, err
	}
	if err := e.enqueue(r, false, e.retrySource(r)); err != nil {
		*r = previous
		r.RetryAt = 0
		r.Error = err.Error()
		_ = e.save(r)
		return nil, err
	}
	if old != "" {
		_ = e.aria.rpc("removeDownloadResult", nil, old)
	}
	return nil, nil
}

func (e *engine) retrySource(r *transferRecord) string {
	mirrors := splitList(setting[string](e.settings, "retry_fallback_mirrors"))
	source, err := url.Parse(r.Source)
	if err == nil && len(mirrors) > 0 && r.RetryCount > 0 && (source.Scheme == "http" || source.Scheme == "https") {
		mirror, err := url.Parse(mirrors[(r.RetryCount-1)%int64(len(mirrors))])
		if err == nil && mirror.Host != "" && (mirror.Scheme == "http" || mirror.Scheme == "https") &&
			source.User == nil && source.RawQuery == "" && setting[string](r.Options, "referer") == "" &&
			len(populate[[]string](r.Options["headers"])) == 0 {
			mirror.Path = strings.TrimRight(mirror.Path, "/") + source.Path
			return mirror.String()
		}
	}
	return r.Source
}

func (e *engine) change(id string, args object) (any, error) {
	r, err := e.record(id)
	if err != nil {
		return nil, err
	}
	action := setting[string](args, "action")
	switch action {
	case "copy_path":
		return primaryPath(r), nil
	case "open_file":
		path := primaryPath(r)
		if path == r.Directory || r.Status != "completed" {
			return nil, errors.New("the downloaded file is not yet available")
		}
		return nil, mygo.Shell.OpenPath(path)
	case "open_directory":
		return nil, mygo.Shell.OpenPath(r.Directory)
	case "category":
		next := *r
		next.Category = strings.TrimSpace(setting[string](args, "category"))
		return nil, e.save(&next)
	case "remove":
		return nil, e.remove(r, setting[bool](args, "delete_files"))
	case "retry":
		return e.retry(r)
	}
	if r.Merge != nil {
		return nil, e.changeMerge(r, action)
	}
	if err := e.ensureAria(); err != nil {
		return nil, err
	}
	switch action {
	case "pause", "resume":
		if r.Status == "completed" || r.Status == "error" {
			return nil, errors.New("the transfer has already stopped")
		}
		method, status := "forcePause", "paused"
		if action == "resume" {
			method, status = "unpause", "queued"
		}
		if err = e.aria.rpc(method, nil, r.GID); err == nil {
			next := *r
			next.Status, next.Updated = status, time.Now().Unix()
			err = e.save(&next)
		}
	case "stop_seeding":
		err = e.aria.rpc("forceRemove", nil, r.GID)
		if err == nil {
			_ = e.aria.rpc("removeDownloadResult", nil, r.GID)
			r.GID, r.Seeding = "", false
			err = e.save(r)
		}
	case "move":
		how := map[string][]any{"top": {0, "POS_SET"}, "up": {-1, "POS_CUR"}, "down": {1, "POS_CUR"}, "bottom": {0, "POS_END"}}
		pos, ok := how[setting[string](args, "position")]
		if !ok {
			return nil, errors.New("unknown queue position")
		}
		err = e.aria.rpc("changePosition", nil, r.GID, pos[0], pos[1])
	case "select_files":
		indexes := populate[[]int](args["indexes"])
		if len(indexes) == 0 {
			return nil, errors.New("select at least one file")
		}
		values := make([]string, 0, len(indexes))
		for _, index := range indexes {
			if index < 0 || index >= len(r.Files) {
				return nil, errors.New("invalid file selection")
			}
			values = append(values, strconv.Itoa(index+1))
		}
		err = e.aria.rpc("changeOption", nil, r.GID, object{"select-file": strings.Join(values, ",")})
	case "runtime_options":
		opts := populate[map[string]string](args["options"])
		for key := range opts {
			if !slices.Contains([]string{"max-download-limit", "max-upload-limit", "max-connection-per-server", "split", "seed-ratio", "seed-time"}, key) {
				return nil, fmt.Errorf("unsupported running option %q", key)
			}
		}
		err = e.aria.rpc("changeOption", nil, r.GID, opts)
		if err == nil {
			if r.Options == nil {
				r.Options = object{}
			}
			for key, value := range opts {
				r.Options[strings.ReplaceAll(key, "-", "_")] = value
			}
			err = e.save(r)
		}
	default:
		return nil, fmt.Errorf("unknown download action %q", action)
	}
	if err == nil {
		e.log(action, id)
	}
	return nil, err
}

func primaryPath(r *transferRecord) string {
	for _, file := range r.Files {
		if file.Selected {
			return file.Path
		}
	}
	return r.Directory
}

func (e *engine) remove(r *transferRecord, deleteFiles bool) error {
	if r.Merge != nil && r.Status == "active" {
		return errors.New("pause the media transfer before removing it")
	}
	if e.aria != nil && r.GID != "" {
		if r.Status == "active" || r.Status == "queued" || r.Status == "paused" || r.Status == "metadata" || r.Seeding {
			if err := e.aria.rpc("forceRemove", nil, r.GID); err != nil {
				return err
			}
		}
		_ = e.aria.rpc("removeDownloadResult", nil, r.GID)
	}
	if deleteFiles {
		root, err := os.OpenRoot(r.Directory)
		if err != nil {
			return err
		}
		defer root.Close()
		for _, file := range r.Files {
			rel, err := filepath.Rel(r.Directory, file.Path)
			if err != nil || !filepath.IsLocal(rel) || rel == "." {
				return errors.New("a task file is outside its own download folder")
			}
			info, err := root.Lstat(rel)
			if err == nil && info.Mode().IsRegular() {
				if err := root.Remove(rel); err != nil {
					return err
				}
			} else if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	if _, err := e.db.Exec("DELETE FROM native_tasks WHERE id = ?", r.ID); err != nil {
		return err
	}
	delete(e.records, r.ID)
	e.log("remove", r.ID)
	return nil
}
