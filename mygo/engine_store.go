package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func randomHex(size int) string {
	value := make([]byte, size)
	_, _ = rand.Read(value)
	return hex.EncodeToString(value)
}

func (e *engine) openStore(runtimeDir string) error {
	db, err := sql.Open("sqlite", filepath.Join(runtimeDir, "app.db"))
	if err != nil {
		return err
	}
	e.db = db
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA busy_timeout=5000;
		CREATE TABLE IF NOT EXISTS native_state (key TEXT PRIMARY KEY, body TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS native_tasks (id TEXT PRIMARY KEY, body TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS native_logs (
			id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, action TEXT NOT NULL, message TEXT NOT NULL
		);
	`); err != nil {
		return err
	}
	e.settings = defaultSettings(e.profile)
	var saved string
	switch err := db.QueryRow("SELECT body FROM native_state WHERE key = 'settings'").Scan(&saved); err {
	case nil:
		if err := json.Unmarshal([]byte(saved), &e.settings); err != nil {
			return fmt.Errorf("load native settings: %w", err)
		}
	case sql.ErrNoRows:
		if err := e.importLegacyStore(); err != nil {
			return err
		}
	default:
		return err
	}
	rows, err := db.Query("SELECT body FROM native_tasks")
	if err != nil {
		return err
	}
	defer rows.Close()
	var interrupted []*transferRecord
	for rows.Next() {
		var record transferRecord
		if err := decodeRow(rows, &record); err != nil {
			return err
		}
		e.records[record.ID] = &record
		if record.Merge != nil && (record.Status == "active" || record.Status == "queued") {
			record.Status, record.Merge["status"] = "paused", "paused"
			interrupted = append(interrupted, &record)
		}
	}
	if err := errorsFromRows(rows); err != nil {
		return err
	}
	for _, record := range interrupted {
		if err := e.save(record); err != nil {
			return err
		}
	}
	return nil
}

func decodeRow(rows *sql.Rows, result any) error {
	var raw string
	if err := rows.Scan(&raw); err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), result)
}

func saveJSON(db interface {
	Exec(string, ...any) (sql.Result, error)
}, statement, key string, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = db.Exec(statement, key, string(body))
	return err
}

const putSettings = "INSERT INTO native_state (key, body) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET body = excluded.body"
const putRecord = "INSERT INTO native_tasks (id, body) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET body = excluded.body"

func (e *engine) save(record *transferRecord) error {
	if err := saveJSON(e.db, putRecord, record.ID, record); err != nil {
		return err
	}
	e.records[record.ID] = record
	return nil
}

func (e *engine) log(action, message string) {
	if e.db == nil {
		return
	}
	_, _ = e.db.Exec("INSERT INTO native_logs (ts, action, message) VALUES (?, ?, ?)", time.Now().Unix(), action, message)
	_, _ = e.db.Exec("DELETE FROM native_logs WHERE id <= (SELECT max(id) - 2000 FROM native_logs)")
}

func (e *engine) logs() ([]operationLog, error) {
	rows, err := e.db.Query("SELECT ts, action, message FROM native_logs ORDER BY id DESC LIMIT 500")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	logs := []operationLog{}
	for rows.Next() {
		var entry operationLog
		if err := rows.Scan(&entry.Time, &entry.Action, &entry.Message); err != nil {
			return nil, err
		}
		logs = append(logs, entry)
	}
	return logs, rows.Err()
}

// The initial Go build imports the previous MyGO profile once. The old
// tables stay intact, including task IDs, history and the browser token.
func (e *engine) importLegacyStore() error {
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var legacy bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='settings')").Scan(&legacy); err != nil {
		return err
	}
	if legacy {
		if err := loadLegacySettings(tx, e.settings); err != nil {
			return err
		}
		records, err := loadLegacyTasks(tx)
		if err != nil {
			return err
		}
		for _, record := range records {
			if err := saveJSON(tx, putRecord, record.ID, record); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO native_logs (ts, action, message)
			SELECT ts, action, message FROM (
				SELECT id, ts, action, message FROM operation_logs ORDER BY id DESC LIMIT 500
			) ORDER BY id`); err != nil {
			return err
		}
	}
	if err := saveJSON(tx, putSettings, "settings", e.settings); err != nil {
		return err
	}
	return tx.Commit()
}

func loadLegacySettings(tx *sql.Tx, settings object) error {
	rows, err := tx.Query("SELECT key, value FROM settings")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return err
		}
		switch settings[key].(type) {
		case bool:
			settings[key] = raw == "true" || raw == "1"
		case float64:
			if n, err := strconv.ParseFloat(raw, 64); err == nil {
				settings[key] = n
			}
		case []any:
			var value []any
			if json.Unmarshal([]byte(raw), &value) == nil {
				settings[key] = value
			}
		case string:
			if key != "browser_bridge_token" || strings.TrimSpace(raw) != "" {
				settings[key] = raw
			}
		}
	}
	return rows.Err()
}

func loadLegacyTasks(tx *sql.Tx) (map[string]*transferRecord, error) {
	rows, err := tx.Query(`
		SELECT id, coalesce(aria2_gid,''), type, source, status, coalesce(name,''),
		       coalesce(category,''), save_dir, total_length, completed_length,
		       coalesce(health,''), coalesce(error_code,''), coalesce(error_message,''),
		       coalesce(remediation,''), retry_count, coalesce(checksum_status,''),
		       coalesce(checksum_expected,''), coalesce(checksum_actual,''), created_at, updated_at
		FROM tasks WHERE status != 'removed'`)
	if err != nil {
		return nil, err
	}
	records := map[string]*transferRecord{}
	for rows.Next() {
		r := &transferRecord{}
		if err := rows.Scan(&r.ID, &r.GID, &r.Kind, &r.Source, &r.Status, &r.Name,
			&r.Category, &r.Directory, &r.Total, &r.Done, &r.Health, &r.ErrorCode, &r.Error,
			&r.Remediation, &r.RetryCount, &r.Checksum, &r.Expected, &r.Actual, &r.Created, &r.Updated); err != nil {
			rows.Close()
			return nil, err
		}
		records[r.ID] = r
	}
	if err := errorsFromRows(rows); err != nil {
		return nil, err
	}
	files, err := tx.Query("SELECT task_id, path, length, completed_length, selected FROM task_files ORDER BY id")
	if err != nil {
		return nil, err
	}
	for files.Next() {
		var id string
		var f taskFile
		if err := files.Scan(&id, &f.Path, &f.Length, &f.Done, &f.Selected); err != nil {
			files.Close()
			return nil, err
		}
		if r := records[id]; r != nil {
			r.Files = append(r.Files, f)
		}
	}
	if err := errorsFromRows(files); err != nil {
		return nil, err
	}
	merges, err := tx.Query(`
		SELECT task_id, json_object('input_url', input_url, 'output_path', output_path,
		  'status', status, 'error_message', error_message, 'created_at', created_at, 'updated_at', updated_at)
		FROM media_merge_jobs`)
	if err != nil {
		return nil, err
	}
	defer merges.Close()
	for merges.Next() {
		var id, raw string
		if err := merges.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if r := records[id]; r != nil {
			if err := json.Unmarshal([]byte(raw), &r.Merge); err != nil {
				return nil, err
			}
		}
	}
	return records, merges.Err()
}

func errorsFromRows(rows *sql.Rows) error {
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	return rows.Close()
}
