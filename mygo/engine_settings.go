package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const nativeBridgePort = 17789

func defaultSettings(profile string) object {
	settings := object{}
	for _, group := range settingGroups {
		for _, field := range group {
			switch field.kind {
			case "boolean":
				settings[field.key] = false
			case "integer":
				settings[field.key] = float64(0)
			default:
				settings[field.key] = ""
			}
		}
	}
	home, err := os.UserHomeDir()
	folder := filepath.Join(profile, "downloads")
	if err == nil {
		folder = filepath.Join(home, "Downloads")
	}
	maps.Copy(settings, object{
		"download_dir": folder, "max_concurrent_downloads": float64(5), "max_connection_per_server": float64(8),
		"max_overall_download_limit": "0", "enable_upnp": false, "ui_theme": "system",
		"browser_bridge_enabled": true, "browser_bridge_port": float64(nativeBridgePort), "browser_bridge_token": randomHex(24),
		"browser_bridge_allowed_origins": "chrome-extension://,moz-extension://", "local_api_scopes": "read,add,control",
		"retry_max_attempts": float64(2), "retry_backoff_secs": float64(15), "metadata_timeout_secs": float64(180),
		"post_complete_action": "none", "minimize_to_tray": runtime.GOOS == "windows", "notify_on_complete": true,
		"show_completion_dialog":    true,
		"auto_delete_control_files": true, "download_dir_rules": []any{}, "category_rules": []any{},
		"speed_plan": "[]", "task_option_presets": "[]", "first_run_done": false,
	})
	return settings
}

func integerSetting(settings object, key string) int {
	switch x := settings[key].(type) {
	case int:
		return x
	case float64:
		return int(x)
	}
	return 0
}

func (e *engine) configure(patch object) (object, error) {
	next := maps.Clone(e.settings)
	for key, value := range patch {
		base, ok := next[key]
		if !ok || key == "browser_bridge_token" {
			return nil, fmt.Errorf("unknown or read-only setting %q", key)
		}
		var valid bool
		switch base.(type) {
		case string:
			_, valid = value.(string)
		case bool:
			_, valid = value.(bool)
		case float64:
			n, err := strconv.ParseUint(optionString(value), 10, 31)
			valid = err == nil
			value = float64(n)
		case []any:
			if rules := populate[[]rule](value); rules != nil {
				value, valid = populate[[]any](rules), true
			}
		}
		if !valid {
			return nil, fmt.Errorf("invalid value for setting %q", key)
		}
		next[key] = value
	}
	if !filepath.IsAbs(setting[string](next, "download_dir")) {
		return nil, errors.New("download folder must be an absolute path")
	}
	if port := integerSetting(next, "browser_bridge_port"); port < 1024 || port > 65535 {
		return nil, errors.New("browser bridge port must be within 1024–65535")
	}
	if integerSetting(next, "max_concurrent_downloads") < 1 || integerSetting(next, "max_connection_per_server") < 1 ||
		integerSetting(next, "max_connection_per_server") > 16 {
		return nil, errors.New("set at least one parallel download and 1–16 connections per host")
	}
	if !validBandwidth(setting[string](next, "max_overall_download_limit")) {
		return nil, errors.New("bandwidth limit must be a number with an optional K or M suffix")
	}

	if err := validateSpeedPlan(setting[string](next, "speed_plan")); err != nil {
		return nil, err
	}
	if err := saveJSON(e.db, putSettings, "settings", next); err != nil {
		return nil, err
	}
	old := e.settings
	e.settings = next
	if old["browser_bridge_port"] != next["browser_bridge_port"] || old["browser_bridge_enabled"] != next["browser_bridge_enabled"] {
		e.startBridge()
	}
	if e.aria != nil {
		if old["aria2_bin_path"] != next["aria2_bin_path"] || old["enable_upnp"] != next["enable_upnp"] {
			e.aria.stop()
			e.aria = nil
		} else {
			_ = e.aria.rpc("changeGlobalOption", nil, object{
				"max-concurrent-downloads": optionString(next["max_concurrent_downloads"]),
				"bt-tracker":               strings.Join(splitList(setting[string](next, "bt_tracker")), ","),
			})
		}
	}
	e.log("settings", "Preferences saved")
	return maps.Clone(e.settings), nil
}

func ruleMatches(rule rule, source string) bool {
	if !rule.Enabled {
		return false
	}
	host, kind := domainOf(source), sourceKind(source)
	path := source
	if u, err := url.Parse(source); err == nil && u.Host != "" {
		path = u.Path
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	for _, pattern := range splitList(strings.ToLower(rule.Pattern)) {
		switch rule.Matcher {
		case "type":
			if kind == pattern {
				return true
			}
		case "ext":
			if ext == strings.TrimLeft(pattern, "*.") {
				return true
			}
		case "domain":
			match := strings.TrimLeft(pattern, "*.")
			if host == match || strings.HasSuffix(host, "."+match) {
				return true
			}
		}
	}
	return false
}

func (e *engine) destination(source string, options object) (string, string) {
	dir, category := setting[string](options, "save_dir"), setting[string](options, "category")
	if dir == "" {
		dir = setting[string](e.settings, "download_dir")
		for _, rule := range populate[[]rule](e.settings["download_dir_rules"]) {
			if !ruleMatches(rule, source) || !filepath.IsAbs(rule.SaveDir) {
				continue
			}
			dir = rule.SaveDir
			if rule.ByDate {
				dir = filepath.Join(dir, time.Now().Format("2006-01-02"))
			}
			if host := domainOf(source); rule.ByHost && host != "" && filepath.IsLocal(host) && !strings.ContainsAny(host, "/\\:") {
				dir = filepath.Join(dir, host)
			}
			break
		}
	}
	if category == "" {
		for _, rule := range populate[[]rule](e.settings["category_rules"]) {
			if ruleMatches(rule, source) {
				category = rule.Category
				break
			}
		}
	}
	return filepath.Clean(dir), category
}

func validBandwidth(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	value = strings.TrimSuffix(strings.TrimSuffix(strings.ToUpper(value), "K"), "M")
	_, err := strconv.ParseUint(value, 10, 63)
	return err == nil
}

func validateSpeedPlan(raw string) error {
	rules, err := speedRules(raw)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if !validBandwidth(rule.Limit) || rule.Limit == "" {
			return errors.New("invalid scheduled bandwidth limit")
		}
		if _, err := time.Parse("15:04", rule.Start); err != nil {
			return errors.New("invalid bandwidth schedule start time")
		}
		if _, err := time.Parse("15:04", rule.End); err != nil {
			return errors.New("invalid bandwidth schedule end time")
		}
		for _, day := range splitList(rule.Days) {
			if !slices.Contains([]string{"1", "2", "3", "4", "5", "6", "7"}, day) {
				return errors.New("scheduled days must be between 1 and 7")
			}
		}
	}
	return nil
}

func (e *engine) applyBandLimit() error {
	rules, _ := speedRules(setting[string](e.settings, "speed_plan"))
	limit := setting[string](e.settings, "max_overall_download_limit")
	now := time.Now()
	hhmm := now.Format("15:04")
	for _, rule := range rules {
		day := (int(now.Weekday())+6)%7 + 1
		match := hhmm >= rule.Start && hhmm < rule.End
		if rule.Start > rule.End {
			match = hhmm >= rule.Start || hhmm < rule.End
			if hhmm < rule.End {
				day = (day+5)%7 + 1
			}
		}
		if match && slices.Contains(splitList(rule.Days), strconv.Itoa(day)) {
			limit = rule.Limit
			break
		}
	}
	if limit == "" {
		limit = "0"
	}
	if e.globalLimit != limit {
		if err := e.aria.rpc("changeGlobalOption", nil, object{"max-overall-download-limit": limit}); err != nil {
			return err
		}
		e.globalLimit = limit
	}
	return nil
}

func (e *engine) pruneHistory(now int64) error {
	if days := integerSetting(e.settings, "auto_clear_completed_days"); days > 0 {
		for _, r := range e.records {
			if r.Status == "completed" && !r.Seeding && now-r.Updated >= int64(days)*86400 {
				if err := e.remove(r, false); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func speedRules(raw string) ([]speedRule, error) {
	var rules []speedRule
	if raw == "" {
		return rules, nil
	}
	return rules, json.Unmarshal([]byte(raw), &rules)
}
