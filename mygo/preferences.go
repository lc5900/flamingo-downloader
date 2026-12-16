package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type settingsPane struct {
	tab, automation int
	fields          map[string]string
	flags           map[string]bool
	dirs, labels    []rule
	schedule        []speedRule
	shortcuts       map[string]string
}

type rule struct {
	Enabled  bool   `json:"enabled"`
	Matcher  string `json:"matcher"`
	Pattern  string `json:"pattern"`
	SaveDir  string `json:"save_dir,omitempty"`
	Category string `json:"category,omitempty"`
	ByDate   bool   `json:"subdir_by_date,omitempty"`
	ByHost   bool   `json:"subdir_by_domain,omitempty"`
}

type speedRule struct {
	Days  string `json:"days"`
	Start string `json:"start"`
	End   string `json:"end"`
	Limit string `json:"limit"`
}

var settingGroups = [][]fieldSpec{
	{
		{"download_dir", "Default download folder", "默认下载目录", "folder"},
		{"aria2_bin_path", "aria2 executable", "aria2 程序路径", "file"},
		{"max_concurrent_downloads", "Parallel downloads", "并行下载数", "integer"},
		{"max_connection_per_server", "Connections per host", "单服务器连接数", "integer"},
		{"max_overall_download_limit", "Overall bandwidth cap", "全局下载限速", "text"},
		{"enable_upnp", "UPnP", "UPnP", "boolean"},
		{"bt_tracker", "BT trackers", "BT Tracker", "multiline"},
		{"ffmpeg_bin_path", "FFmpeg executable", "FFmpeg 程序路径", "file"},
		{"media_merge_enabled", "Allow stream merging from the browser", "允许合并浏览器捕获的媒体流", "boolean"},
	},
	{
		{"ui_theme", "Appearance", "外观", "theme"},
		{"start_minimized", "Start minimized", "启动时最小化", "boolean"},
		{"minimize_to_tray", "Keep downloading when the window closes", "关闭窗口时继续下载", "boolean"},
		{"clipboard_watch_enabled", "Offer links copied to the clipboard", "提示剪贴板中的链接", "boolean"},
		{"notify_on_complete", "Notify when transfers complete or fail", "传输完成或失败时通知", "boolean"},
		{"show_completion_dialog", "Show a dialog when downloads complete", "下载完成后显示弹窗", "boolean"},
	},
	{
		{"browser_bridge_enabled", "Browser bridge", "浏览器桥接", "boolean"},
		{"browser_bridge_port", "Loopback port", "本地监听端口", "integer"},
		{"browser_bridge_allowed_origins", "Allowed origins", "允许的来源", "multiline"},
		{"local_api_scopes", "API scopes", "API 权限范围", "text"},
	},
	{
		{"retry_max_attempts", "Retry attempts", "重试次数", "integer"},
		{"retry_backoff_secs", "Retry delay in seconds", "重试等待秒数", "integer"},
		{"retry_fallback_mirrors", "Fallback mirrors", "备用镜像", "multiline"},
		{"metadata_timeout_secs", "Metadata timeout in seconds", "元数据超时秒数", "integer"},
		{"auto_delete_control_files", "Remove completed aria2 control files", "清理已完成任务的 aria2 控制文件", "boolean"},
		{"auto_clear_completed_days", "Days to keep completed records (0 disables)", "已完成记录保留天数（0 为关闭）", "integer"},
		{"post_complete_action", "On completion", "完成后", "post_action"},
		{"completion_webhook_url", "Completion webhook URL", "完成通知 Webhook", "text"},
		{"completion_command", "Command on completion", "完成后运行命令", "text"},
		{"completion_hook_on_error", "Also run hooks when a transfer fails", "传输失败时也执行钩子", "boolean"},
		{"github_cdn", "GitHub download proxy", "GitHub 下载代理", "text"},
		{"github_token", "GitHub token", "GitHub 令牌", "secret"},
	},
}

func populate[T any](source any) T {
	var destination T
	if source != nil {
		data, _ := json.Marshal(source)
		_ = json.Unmarshal(data, &destination)
	}
	return destination
}

func (a *desktop) loadPanel() {
	p := &a.panels
	p.fields = map[string]string{}
	p.flags = map[string]bool{}
	for _, group := range settingGroups {
		for _, field := range group {
			if field.kind == "boolean" {
				p.flags[field.key] = setting[bool](a.settings, field.key)
			} else if value := a.settings[field.key]; value != nil {
				p.fields[field.key] = fmt.Sprint(value)
			}
		}
	}
	p.dirs = populate[[]rule](a.settings["download_dir_rules"])
	p.labels = populate[[]rule](a.settings["category_rules"])
	p.schedule = nil
	_ = json.Unmarshal([]byte(setting[string](a.settings, "speed_plan")), &p.schedule)
	p.shortcuts = maps.Clone(a.prefs.Shortcuts)
	if p.shortcuts == nil {
		p.shortcuts = map[string]string{}
	}
}

func (a *desktop) configure(patch object) {
	call[object](a, "configure", patch, func(settings object, err error) {
		if err == nil {
			a.settings = settings
			if !a.showCompletionDialog() {
				a.completions = nil
			}
			if a.page == "settings" || a.page == "automation" {
				a.loadPanel()
			}
		}
		a.result(a.t("Saved", "已保存"), err)
	})
}

func (a *desktop) settingsView(c *ui.Context) {
	p := &a.panels
	if p.fields == nil {
		a.loadPanel()
	}
	if a.page == "automation" {
		a.automationView(c)
		return
	}
	heading(c, a.t("Preferences", "偏好设置"))
	ui.Tabs(c, &p.tab, a.t("Engine", "引擎"), a.t("Desktop", "桌面"), a.t("Integrations", "集成"),
		a.t("Reliability", "可靠性"), a.t("Shortcuts", "快捷键"))
	ui.Scroll(c.Key(p.tab)).Grow(1).Children(func() {
		surface(c).Padding(17).Gap(14).Children(func() {
			if p.tab == len(settingGroups) {
				a.shortcutSettings(c)
				return
			}
			ui.Form(c, func() {
				for _, spec := range settingGroups[p.tab] {
					a.settingField(c, spec)
				}
			})
			switch p.tab {
			case 0:
				a.engineSetupActions(c)
			case 1:
				a.desktopSettings(c)
			case 2:
				a.bridgeSettings(c)
			}
		})
	})
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, a.t("Reset to defaults", "恢复默认")).Disabled(a.busy || !a.ready).Clicked() {
			a.confirm(a.t("Reset global preferences to defaults?", "将全局偏好设置恢复为默认值？"), func() { a.runTool("reset") })
		}
		ui.Spacer(c).Grow(1)
		if ui.Button(c, a.t("Discard edits", "撤销编辑")).Clicked() {
			a.loadPanel()
		}
		if ui.PrimaryButton(c, a.t("Save", "保存")).Disabled(a.busy || !a.ready).Clicked() {
			a.savePanel()
		}
	})
}

func (a *desktop) settingField(c *ui.Context, spec fieldSpec) {
	p := &a.panels
	switch spec.kind {
	case "boolean":
		checked := p.flags[spec.key]
		if ui.Checkbox(c.Key(spec.key), &checked, a.t(spec.en, spec.zh)).Changed() {
			p.flags[spec.key] = checked
		}
	case "file", "theme", "post_action":
		value := p.fields[spec.key]
		ui.Field(c.Key(spec.key), a.t(spec.en, spec.zh), func() {
			switch spec.kind {
			case "file":
				ui.Row(c).Gap(8).Children(func() {
					if ui.TextInput(c, &value).Grow(1).Changed() {
						p.fields[spec.key] = value
					}
					if ui.Button(c, a.t("Browse", "浏览")).Clicked() {
						a.browseExecutable(spec.key)
					}
				})
			case "theme":
				choose(c, a.t("Appearance", "外观"), &value, []choice{
					{"system", a.t("System", "跟随系统")}, {"light", a.t("Light", "浅色")}, {"dark", a.t("Dark", "深色")},
				})
				p.fields[spec.key] = value
			case "post_action":
				choose(c, a.t("On completion", "完成后"), &value, []choice{
					{"none", a.t("Keep in history", "仅保留历史")}, {"open_dir", a.t("Open folder", "打开目录")}, {"open_file", a.t("Open file", "打开文件")},
				})
				p.fields[spec.key] = value
			}
		})
	default:
		a.optionField(c, p.fields, spec)
	}
}

func (a *desktop) savePanel() {
	p := &a.panels
	if p.tab == len(settingGroups) {
		a.saveShortcuts()
		return
	}
	patch := object{}
	for _, spec := range settingGroups[p.tab] {
		if spec.kind == "boolean" {
			patch[spec.key] = p.flags[spec.key]
			continue
		}
		value := strings.TrimSpace(p.fields[spec.key])
		if spec.kind == "integer" {
			number, err := parseOption(spec, value)
			if err != nil {
				a.result("", err)
				return
			}
			if number != nil {
				patch[spec.key] = number
			}
		} else {
			patch[spec.key] = value
		}
	}
	if p.tab == 0 {
		patch["first_run_done"] = true
	}
	a.configure(patch)
}

func (a *desktop) browseExecutable(key string) {
	title, window := a.t("Choose an executable", "选择可执行文件"), a.window
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title})
		window.Update(func() {
			if err != nil {
				a.result("", err)
			} else if len(files) != 0 {
				a.panels.fields[key] = files[0]
			}
		})
	}()
}

func (a *desktop) engineSetupActions(c *ui.Context) {
	ui.Row(c).Gap(8).Wrap().Children(func() {
		if ui.Button(c, a.t("Detect aria2", "探测 aria2")).Disabled(a.busy || !a.ready).Clicked() {
			call[[]string](a, "tool", object{"action": "detect_engine"}, func(paths []string, err error) {
				if err == nil {
					if len(paths) == 0 {
						err = fmt.Errorf("%s", a.t("No aria2 executable found. Browse to its location.", "未找到 aria2，请手动选择程序路径。"))
					} else {
						a.panels.fields["aria2_bin_path"] = paths[0]
					}
				}
				a.result(strings.Join(paths, "\n"), err)
			})
		}
		if ui.Button(c, a.t("Test RPC", "测试 RPC")).Disabled(a.busy || !a.ready).Clicked() {
			a.runTool("ping")
		}
		if ui.Button(c, a.t("Restart aria2", "重启 aria2")).Disabled(a.busy || !a.ready).Clicked() {
			a.runTool("restart")
		}
	})
}

func (a *desktop) desktopSettings(c *ui.Context) {
	ui.Text(c, a.t("Local interface options", "本地界面选项")).Bold()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		language := a.prefs.Locale
		choose(c, a.t("Language", "语言"), &language, []choice{{"en-US", "English"}, {"zh-CN", "简体中文"}})
		if language != a.prefs.Locale {
			a.prefs.Locale = language
			mygo.App.SetLanguages(language)
			a.installMenu()
			a.savePreferences()
		}
		if ui.Checkbox(c, &a.prefs.Dense, a.t("Compact transfer rows", "紧凑任务列表")).Changed() {
			a.savePreferences()
		}
	})
}

func (a *desktop) bridgeSettings(c *ui.Context) {
	port := setting[float64](a.settings, "browser_bridge_port")
	if port != 0 {
		ui.Text(c, fmt.Sprintf("http://127.0.0.1:%.0f/add", port)).Selectable()
	}
	ui.Row(c).Gap(8).Wrap().Children(func() {
		token := setting[string](a.settings, "browser_bridge_token")
		if ui.Button(c, a.t("Copy token", "复制令牌")).Disabled(token == "").Clicked() {
			mygo.Clipboard.WriteText(token)
			a.result(a.t("Token copied", "令牌已复制"), nil)
		}
		if ui.Button(c, a.t("Export native-host config", "导出 Native Host 配置")).Disabled(token == "").Clicked() {
			data, _ := json.MarshalIndent(object{"endpoint": fmt.Sprintf("http://127.0.0.1:%.0f/add", port), "token": token}, "", "  ")
			a.saveText("native-host.json", string(data))
		}
		if ui.Button(c, a.t("Rotate token", "更换令牌")).Disabled(a.busy || !a.ready).Clicked() {
			a.confirm(a.t("Rotate the token? Browser integrations need the new token.", "更换令牌后，浏览器集成需要使用新令牌。"), func() { a.runTool("rotate_token") })
		}
		if ui.Button(c, a.t("Check bridge", "测试桥接")).Disabled(a.busy || !a.ready).Clicked() {
			a.runTool("bridge_status")
		}
	})
}

func (a *desktop) shortcutSettings(c *ui.Context) {
	ui.Text(c, a.t("Use forms such as CmdOrCtrl+Shift+N. Leave blank to disable a shortcut.", "使用 CmdOrCtrl+Shift+N 等格式。留空可禁用该快捷键。")).TextColor(c.Theme().TextMuted)
	ui.Form(c, func() {
		for _, action := range a.actions() {
			value, exists := a.panels.shortcuts[action.id]
			if !exists {
				value = action.shortcut
			}
			ui.Field(c.Key(action.id), action.title, func() {
				if ui.TextInput(c, &value).Changed() {
					a.panels.shortcuts[action.id] = value
				}
			})
		}
	})
	if ui.Button(c, a.t("Restore standard shortcuts", "恢复默认快捷键")).Clicked() {
		clear(a.panels.shortcuts)
	}
}

func (a *desktop) saveShortcuts() {
	p := &a.panels
	bindings := map[string]string{}
	taken := map[string]bool{}
	for _, action := range a.actions() {
		text := action.shortcut
		if modified, ok := p.shortcuts[action.id]; ok {
			text = strings.TrimSpace(modified)
			bindings[action.id] = text
		}
		normalized := strings.ToLower(strings.ReplaceAll(text, " ", ""))
		if normalized == "" {
			continue
		}
		if taken[normalized] {
			a.result("", fmt.Errorf("%s: %s", a.t("Shortcut already assigned", "快捷键已分配"), text))
			return
		}
		taken[normalized] = true
	}
	a.prefs.Shortcuts = bindings
	a.savePreferences()
	a.installMenu()
	a.result(a.t("Shortcuts saved", "快捷键已保存"), nil)
}

func (a *desktop) automationView(c *ui.Context) {
	p := &a.panels
	heading(c, a.t("Rules", "规则"))
	ui.Tabs(c, &p.automation, a.t("Directories", "目录规则"), a.t("Categories", "分类规则"), a.t("Bandwidth schedule", "限速计划"))
	ui.Scroll(c.Key(p.automation)).Grow(1).Children(func() {
		surface(c).Gap(10).Padding(16).Children(func() {
			switch p.automation {
			case 0:
				a.ruleEditor(c, &p.dirs, true)
			case 1:
				a.ruleEditor(c, &p.labels, false)
			default:
				a.scheduleEditor(c)
			}
		})
	})
	ui.Row(c).Gap(8).Children(func() {
		ui.Spacer(c).Grow(1)
		if ui.Button(c, a.t("Discard edits", "撤销编辑")).Clicked() {
			a.loadPanel()
		}
		if ui.PrimaryButton(c, a.t("Save automation", "保存自动化")).Disabled(a.busy || !a.ready).Clicked() {
			a.saveAutomation()
		}
	})
}

func (a *desktop) ruleEditor(c *ui.Context, rules *[]rule, directory bool) {
	remove := -1
	for i := range *rules {
		row := &(*rules)[i]
		t := c.Theme()
		ui.Column(c.Key(i)).Padding(12).Gap(8).Radius(8).Border(1, t.Border).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Checkbox(c, &row.Enabled, a.t("Enabled", "启用"))
				choose(c, a.t("Match by", "匹配依据"), &row.Matcher, []choice{
					{"ext", a.t("Extension", "扩展名")}, {"domain", a.t("Domain", "域名")}, {"type", a.t("Task type", "任务类型")},
				}).Width(115)
				ui.TextInput(c, &row.Pattern).Label(a.t("Pattern", "匹配值")).Placeholder(a.t("mp4,mkv or example.com", "mp4,mkv 或 example.com")).Grow(1)
				if ui.Button(c, a.t("Remove", "移除")).Clicked() {
					remove = i
				}
			})
			if directory {
				ui.TextInput(c, &row.SaveDir).Label(a.t("Save directory", "保存目录")).Placeholder(a.t("Save directory", "保存目录"))
				ui.Row(c).Gap(12).Children(func() {
					ui.Checkbox(c, &row.ByDate, a.t("Group by date", "按日期建目录"))
					ui.Checkbox(c, &row.ByHost, a.t("Group by host", "按域名建目录"))
				})
			} else {
				ui.TextInput(c, &row.Category).Label(a.t("Category", "分类")).Placeholder(a.t("Category", "分类"))
			}
		})
	}
	if remove >= 0 {
		*rules = slices.Delete(*rules, remove, remove+1)
	}
	if ui.Button(c, a.t("Add rule", "添加规则")).Clicked() {
		*rules = append(*rules, rule{Enabled: true, Matcher: "ext"})
	}
}

func (a *desktop) scheduleEditor(c *ui.Context) {
	p := &a.panels
	ui.Text(c, a.t("Use 1–7 for Monday–Sunday, 24-hour times and an aria2 bandwidth limit such as 2M.",
		"星期一至星期日使用 1–7，时间使用 24 小时制，限速例如 2M。")).TextColor(c.Theme().TextMuted)
	remove := -1
	for i := range p.schedule {
		row := &p.schedule[i]
		ui.Row(c.Key(i)).AlignItems(ui.Center).Gap(7).Children(func() {
			ui.TextInput(c, &row.Days).Label(a.t("Days", "星期")).Placeholder("1,2,3,4,5").Grow(1)
			ui.TextInput(c, &row.Start).Width(83).Label(a.t("Start", "开始")).Placeholder("09:00")
			ui.TextInput(c, &row.End).Width(83).Label(a.t("End", "结束")).Placeholder("18:00")
			ui.TextInput(c, &row.Limit).Width(83).Label(a.t("Limit", "限速")).Placeholder("2M")
			if ui.Button(c, a.t("Remove", "移除")).Clicked() {
				remove = i
			}
		})
	}
	if remove >= 0 {
		p.schedule = slices.Delete(p.schedule, remove, remove+1)
	}
	if ui.Button(c, a.t("Add time slot", "添加时段")).Clicked() {
		p.schedule = append(p.schedule, speedRule{"1,2,3,4,5", "09:00", "18:00", "2M"})
	}
}

func (a *desktop) saveAutomation() {
	p := &a.panels
	switch p.automation {
	case 0, 1:
		directory := p.automation == 0
		rows, key := p.labels, "category_rules"
		if directory {
			rows, key = p.dirs, "download_dir_rules"
		}
		for i, row := range rows {
			if strings.TrimSpace(row.Pattern) == "" ||
				(directory && strings.TrimSpace(row.SaveDir) == "") ||
				(!directory && strings.TrimSpace(row.Category) == "") {
				a.result("", fmt.Errorf("%s %d", a.t("Missing pattern or destination for rule", "规则缺少匹配值或目标"), i+1))
				return
			}
		}
		a.configure(object{key: append([]rule{}, rows...)})
	default:
		data, err := json.Marshal(append([]speedRule{}, p.schedule...))
		if err != nil {
			a.result("", err)
		} else {
			a.configure(object{"speed_plan": string(data)})
		}
	}
}
