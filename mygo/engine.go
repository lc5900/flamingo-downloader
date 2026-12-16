package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gofrs/flock"
	_ "modernc.org/sqlite"
)

type object = map[string]any

var errEngineDisconnected = errors.New("download service closed")

type transferRecord struct {
	task
	GID     string     `json:"aria2_gid,omitempty"`
	Created int64      `json:"created_at"`
	RetryAt int64      `json:"retry_at,omitempty"`
	Options object     `json:"options,omitempty"`
	Files   []taskFile `json:"files,omitempty"`
	Merge   object     `json:"merge,omitempty"`
	Seeding bool       `json:"seeding,omitempty"`
}

type engine struct {
	mu          sync.Mutex
	profile     string
	binary      string
	db          *sql.DB
	lock        *flock.Flock
	aria        *ariaSession
	settings    object
	records     map[string]*transferRecord
	completions []task
	merges      map[string]context.CancelFunc
	bridge      *http.Server
	bridgeError string
	ctx         context.Context
	cancel      context.CancelFunc
	closed      bool
	closeOnce   sync.Once
	workers     sync.WaitGroup
	globalLimit string
}

func launchEngine(binary, profile string) (*engine, error) {
	runtimeDir := filepath.Join(profile, "runtime")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(runtimeDir, "engine.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, errors.New("this download profile is already open")
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &engine{profile: profile, binary: binary, lock: lock, ctx: ctx, cancel: cancel, records: map[string]*transferRecord{}}
	if err := e.openStore(runtimeDir); err != nil {
		e.close()
		return nil, err
	}
	e.startBridge()
	e.workers.Go(func() {
		ticker := time.NewTicker(1200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				e.mu.Lock()
				if !e.closed && (e.aria != nil || e.hasPendingTransfers()) {
					if err := e.reconcile(); err != nil {
						e.log("aria2", err.Error())
					}
				}
				e.mu.Unlock()
			}
		}
	})
	return e, nil
}

func (e *engine) hasPendingTransfers() bool {
	for _, item := range e.records {
		if item.Merge == nil && (item.Status == "active" || item.Status == "metadata" ||
			item.Status == "queued" || item.Status == "paused" || item.Seeding || item.RetryAt > 0) {
			return true
		}
	}
	return false
}

// call keeps desktop actions independent of which operations are synchronous.
func (e *engine) call(method string, data any, result any) error {
	if method == "discover" {
		args, _ := data.(object)
		value, err := discoverResources(e.ctx, setting[string](args, "text"), setting[bool](args, "scan"))
		if err != nil {
			return err
		}
		return assignReply(result, value)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return errEngineDisconnected
	}
	args, _ := data.(object)
	value, err := e.dispatch(method, args)
	if err != nil {
		return err
	}
	return assignReply(result, value)
}

func assignReply(result, value any) error {
	if result == nil || value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, result)
}

func (e *engine) dispatch(method string, args object) (any, error) {
	switch method {
	case "settings":
		return maps.Clone(e.settings), nil
	case "configure":
		return e.configure(args)
	case "snapshot":
		state := object{"tasks": e.tasks(), "storage": e.storage(), "completions": e.completions}
		e.completions = nil
		return state, nil
	case "inspect":
		record, err := e.record(setting[string](args, "id"))
		if err != nil {
			return nil, err
		}
		return taskInfo{Task: record.task, Files: record.Files, Merge: record.Merge}, nil
	case "suggest":
		source := setting[string](args, "source")
		dir, category := e.destination(source, object{})
		return object{"save_dir": dir, "category": category}, nil
	case "add":
		return runBatch(populate[[]string](args["sources"]), func(source string) (any, error) {
			return e.add(source, populate[object](args["options"]))
		}), nil
	case "change":
		return runBatch(populate[[]string](args["ids"]), func(id string) (any, error) {
			return e.change(id, args)
		}), nil
	case "tool":
		return e.tool(args)
	default:
		return nil, fmt.Errorf("unknown operation %q", method)
	}
}

func runBatch(keys []string, apply func(string) (any, error)) []object {
	result := make([]object, 0, len(keys))
	for _, key := range keys {
		value, err := apply(key)
		if err != nil {
			result = append(result, object{"key": key, "error": err.Error()})
		} else {
			result = append(result, object{"key": key, "value": value})
		}
	}
	return result
}

func (e *engine) close() {
	e.closeOnce.Do(func() {
		e.cancel()
		e.mu.Lock()
		e.closed = true
		if e.bridge != nil {
			_ = e.bridge.Close()
		}
		if e.aria != nil {
			e.aria.stop()
			e.aria = nil
		}
		e.mu.Unlock()
		e.workers.Wait()
		if e.db != nil {
			_ = e.db.Close()
		}
		_ = e.lock.Close()
	})
}

func (e *engine) record(id string) (*transferRecord, error) {
	if item, ok := e.records[id]; ok {
		return item, nil
	}
	return nil, fmt.Errorf("download %q not found", id)
}
