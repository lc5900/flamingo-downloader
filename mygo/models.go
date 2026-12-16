package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type task struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Kind        string `json:"task_type"`
	Status      string `json:"status"`
	Category    string `json:"category"`
	Directory   string `json:"save_dir"`
	Total       int64  `json:"total_length"`
	Done        int64  `json:"completed_length"`
	Speed       int64  `json:"download_speed"`
	Upload      int64  `json:"upload_speed"`
	Connections int64  `json:"connections"`
	Updated     int64  `json:"updated_at"`
	Health      string `json:"health"`
	ErrorCode   string `json:"error_code"`
	Error       string `json:"error_message"`
	Remediation string `json:"remediation"`
	RetryCount  int64  `json:"retry_count"`
	Checksum    string `json:"checksum_status"`
	Expected    string `json:"checksum_expected"`
	Actual      string `json:"checksum_actual"`
}

func (t task) title() string {
	if t.Name != "" {
		return t.Name
	}
	if u, err := url.Parse(t.Source); err == nil && u.Host != "" {
		if name := filepath.Base(u.Path); name != "." && name != string(filepath.Separator) {
			return name
		}
		return u.Hostname()
	}
	return t.Source
}

func (t task) progress() float64 {
	if t.Status == "completed" {
		return 1
	}
	if t.Total <= 0 {
		return 0
	}
	return math.Min(1, math.Max(0, float64(t.Done)/float64(t.Total)))
}

func (t task) eta() string {
	if t.Speed <= 0 || t.Total <= t.Done {
		return "—"
	}
	seconds := (t.Total - t.Done) / t.Speed
	return (time.Duration(seconds) * time.Second).String()
}

type snapshot struct {
	Tasks       []task `json:"tasks"`
	Completions []task `json:"completions"`
	Storage     struct {
		Directory string `json:"download_dir"`
		Free      int64  `json:"free_bytes"`
	} `json:"storage"`
	Notice *struct {
		Message string `json:"message"`
		Level   string `json:"level"`
	} `json:"notice"`
}

type taskFile struct {
	Path     string `json:"path"`
	Length   int64  `json:"length"`
	Done     int64  `json:"completed_length"`
	Selected bool   `json:"selected"`
}

type taskInfo struct {
	Task  task       `json:"task"`
	Files []taskFile `json:"files"`
	Merge object     `json:"merge"`
}

type outcome struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	Error string          `json:"error"`
}

func batchError(results []outcome) error {
	var failures []string
	success := 0
	for _, result := range results {
		if result.Error == "" {
			success++
			continue
		}
		failures = append(failures, result.Key+": "+result.Error)
	}
	if len(failures) == 0 {
		return nil
	}
	shown := failures[:min(4, len(failures))]
	if len(failures) > len(shown) {
		shown = append(shown, "…")
	}
	return fmt.Errorf("%d/%d completed\n%s", success, len(results), strings.Join(shown, "\n"))
}

type candidate struct {
	URL        string `json:"url"`
	Final      string `json:"final_url"`
	Name       string `json:"filename_hint"`
	Kind       string `json:"kind"`
	Source     string `json:"source"`
	Content    string `json:"content_type"`
	Length     int64  `json:"content_length"`
	Score      int    `json:"score"`
	Duplicates int    `json:"duplicate_count"`
}

type discovery struct {
	Candidates []candidate `json:"candidates"`
	Duplicates int         `json:"duplicate_count"`
}

type operationLog struct {
	Time    int64  `json:"ts"`
	Action  string `json:"action"`
	Message string `json:"message"`
}

type preferences struct {
	Locale    string                    `json:"locale"`
	Shortcuts map[string]string         `json:"shortcuts,omitempty"`
	Dense     bool                      `json:"dense"`
	Width     int                       `json:"width"`
	Height    int                       `json:"height"`
	Columns   map[string]ui.TableLayout `json:"columns,omitempty"`
	Hidden    map[string][]string       `json:"hidden_columns,omitempty"`
}

func setting[T any](values object, key string) T {
	var zero T
	if val, ok := values[key].(T); ok {
		return val
	}
	return zero
}

func bytesText(bytes int64) string {
	value := float64(max(bytes, 0))
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	for i, unit := range units {
		if value < 1024 || i == len(units)-1 {
			if i == 0 {
				return fmt.Sprintf("%.0f %s", value, unit)
			}
			return fmt.Sprintf("%.1f %s", value, unit)
		}
		value /= 1024
	}
	return "0 B"
}

func domainOf(source string) string {
	u, err := url.Parse(source)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func stamp(unix int64) string {
	if unix <= 0 {
		return "—"
	}
	return time.Unix(unix, 0).Format("2006-01-02 15:04")
}
