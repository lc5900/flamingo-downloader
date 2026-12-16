package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type toolsPane struct {
	output      string
	logs        []operationLog
	logWindow   *mygo.Window
	logSearch   string
	logCategory string
	logStatus   string
	selectedLog int
	follow      bool
	loading     bool
	logList     ui.ListState
}

func (a *desktop) diagnostics(c *ui.Context) {
	t := c.Theme()
	heading(c, a.t("Service console", "服务控制台"))
	if a.state.Storage.Directory != "" {
		ui.Text(c, a.t("Available space", "可用空间")+"  ·  "+bytesText(a.state.Storage.Free)+"  ·  "+a.state.Storage.Directory).
			TextColor(t.TextMuted).SingleLine().Tooltip(a.state.Storage.Directory)
	}
	groups := []struct {
		title   string
		actions []choice
	}{
		{a.t("Engine", "引擎"), []choice{
			{"startup_check", a.t("Self-check", "启动自检")}, {"diagnostics", a.t("Diagnostics", "诊断信息")},
			{"ping", a.t("Test RPC", "测试 RPC")}, {"restart", a.t("Restart", "重启")},
			{"save_session", a.t("Save session", "保存会话")},
		}},
		{a.t("Support and updates", "支持与更新"), []choice{
			{"bridge_status", a.t("Browser bridge", "浏览器桥接")}, {"debug_bundle", a.t("Export debug bundle", "导出调试包")},
			{"check_engine_update", a.t("Check aria2 update", "检查 aria2 更新")}, {"update_engine", a.t("Update aria2", "更新 aria2")},
			{"app_update", a.t("Release info", "发布信息")},
		}},
	}
	for _, group := range groups {
		surface(c).Padding(14).Gap(9).Children(func() {
			ui.Text(c, group.title).Bold()
			ui.Row(c).Gap(8).Wrap().Children(func() {
				for _, action := range group.actions {
					if ui.Button(c.Key(action.value), action.label).Disabled(a.busy || !a.ready).Clicked() {
						if action.value == "update_engine" {
							a.confirm(a.t("Update and restart aria2 now?", "现在更新并重启 aria2？"), func() { a.runTool(action.value) })
						} else {
							a.runTool(action.value)
						}
					}
				}
			})
		})
	}
	ui.Row(c).Gap(8).Wrap().Children(func() {
		if ui.Button(c, a.t("Operation log", "操作日志")).Disabled(!a.ready).Clicked() {
			a.openLogs()
		}
		if ui.Button(c, a.t("Import tasks", "导入任务")).Disabled(a.busy || !a.ready).Clicked() {
			a.importTasks()
		}
		if ui.Button(c, a.t("Export tasks", "导出任务")).Disabled(a.busy || !a.ready).Clicked() {
			a.exportTasks()
		}
		if ui.Button(c, a.t("Published releases", "已发布版本")).Clicked() {
			_ = mygo.Shell.OpenExternal("https://github.com/lc5900/flamingo-downloader/releases")
		}
	})
	ui.Scroll(c).Grow(1).Padding(12).Background(t.Surface).Radius(8).Border(1, t.Border).Children(func() {
		if a.tools.output == "" {
			ui.Text(c, a.t("Choose a check to inspect the engine.", "选择一项检查以查看引擎状态。")).TextColor(t.TextMuted)
		} else {
			ui.Text(c, a.tools.output).Selectable()
		}
	})
}

func (a *desktop) runTool(action string) {
	work(a, func(engine *engine) (json.RawMessage, error) {
		var reply json.RawMessage
		err := engine.call("tool", object{"action": action}, &reply)
		if err == nil && action == "reset" {
			err = engine.call("settings", nil, &reply)
		}
		return reply, err
	}, func(data json.RawMessage, err error) {
		text := a.t("Done", "操作完成")
		if err == nil {
			switch action {
			case "reset":
				err = json.Unmarshal(data, &a.settings)
				if err == nil {
					a.loadPanel()
				}
			case "rotate_token":
				var token string
				err = json.Unmarshal(data, &token)
				if err == nil {
					a.settings["browser_bridge_token"] = token
					text = a.t("Token rotated", "已更换令牌")
				}
			case "clear_completed":
				var results []outcome
				err = json.Unmarshal(data, &results)
				if err == nil {
					err = batchError(results)
				}
			default:
				a.tools.output = prettyReply(data)
				if a.page != "diagnostics" {
					text = a.tools.output
				}
			}
		}
		a.result(text, err)
	})
}

func prettyReply(data json.RawMessage) string {
	if len(data) == 0 || string(data) == "null" {
		return ""
	}
	var message string
	if json.Unmarshal(data, &message) == nil {
		return message
	}
	pretty, err := json.MarshalIndent(data, "", "  ")
	if err == nil {
		return string(pretty)
	}
	return string(data)
}

func (a *desktop) importTasks() {
	if a.busy || !a.ready {
		return
	}
	a.openJSON(a.t("Import saved tasks", "导入已保存任务"), func(data []byte) {
		call[object](a, "tool", object{"action": "import", "snapshot": string(data)}, func(result object, err error) {
			if err == nil {
				a.navigate("queue")
			}
			a.result(fmt.Sprintf("%s %v", a.t("Imported tasks", "已导入任务"), result["imported_tasks"]), err)
		})
	})
}

func (a *desktop) exportTasks() {
	call[string](a, "tool", object{"action": "export"}, func(result string, err error) {
		if err != nil {
			a.result("", err)
			return
		}
		a.saveText("flamingo-tasks.json", result)
	})
}

func (a *desktop) openLogs() {
	if !a.ready {
		return
	}
	p := &a.tools
	if p.logWindow != nil {
		p.logWindow.Show()
		p.logWindow.Restore()
		p.logWindow.Focus()
		return
	}
	p.follow = true
	p.logWindow = mygo.NewWindow(mygo.WindowOptions{
		Title: a.t("Flamingo · Operation log", "Flamingo · 操作日志"),
		Width: 940, Height: 620, MinWidth: 620, MinHeight: 400,
		Content: ui.View(a.logsView),
	})
	p.logWindow.OnClosed(func() { p.logWindow = nil })
	a.logRefresh()
}

func (a *desktop) logRefresh() {
	p := &a.tools
	if p.logWindow == nil || p.loading || a.engine == nil {
		return
	}
	p.loading = true
	window, engine := p.logWindow, a.engine
	go func() {
		var logs []operationLog
		err := engine.call("tool", object{"action": "logs"}, &logs)
		mygo.RunOnMain(func() {
			p.loading = false
			if p.logWindow != window {
				return
			}
			if err != nil {
				p.logStatus = err.Error()
			} else {
				p.logs = logs
				p.logStatus = ""
			}
			window.Invalidate()
		})
	}()
}

func (a *desktop) filteredLogs() []operationLog {
	p := &a.tools
	query := strings.ToLower(strings.TrimSpace(p.logSearch))
	var data []operationLog
	for _, row := range p.logs {
		if (p.logCategory == "" || row.Action == p.logCategory) && strings.Contains(strings.ToLower(row.Action+" "+row.Message), query) {
			data = append(data, row)
		}
	}
	return data
}

func logText(rows []operationLog) string {
	var out strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&out, "%s\t%s\t%s\n", stamp(row.Time), row.Action, row.Message)
	}
	return out.String()
}

func (a *desktop) logsView(c *ui.Context) {
	p := &a.tools
	ui.Column(c).Fill().Padding(18).Gap(10).Children(func() {
		ui.Text(c, a.t("Operation log", "操作日志")).FontSize(24).Bold()
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			ui.SearchField(c, &p.logSearch).Label(a.t("Search log", "搜索日志")).Placeholder(a.t("Search log", "搜索日志")).Grow(1)
			choices := []choice{{"", a.t("All actions", "所有操作")}}
			seen := map[string]bool{}
			for _, log := range p.logs {
				if !seen[log.Action] {
					seen[log.Action] = true
					choices = append(choices, choice{log.Action, log.Action})
				}
			}
			choose(c, a.t("Action", "操作"), &p.logCategory, choices).Width(140)
			ui.Checkbox(c, &p.follow, a.t("Follow", "跟踪"))
			if ui.Button(c, a.t("Refresh", "刷新")).Disabled(p.loading).Clicked() {
				a.logRefresh()
			}
		})
		rows := a.filteredLogs()
		p.logList.Selected = &p.selectedLog
		cols := []ui.TableColumn{
			{Title: a.t("Time", "时间"), Width: 126}, {Title: a.t("Action", "操作"), Width: 160}, {Title: a.t("Message", "内容")},
		}
		ui.Table(c, &p.logList, cols, len(rows), func(i, j int) {
			row := rows[i]
			switch j {
			case 0:
				ui.Text(c, stamp(row.Time))
			case 1:
				ui.Text(c, row.Action).SingleLine()
			case 2:
				ui.Text(c, row.Message).MaxLines(2).Tooltip(row.Message)
			}
		}).Grow(1)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if ui.Button(c, a.t("Copy", "复制")).Disabled(len(rows) == 0).Clicked() {
				target := rows
				if p.selectedLog >= 0 && p.selectedLog < len(rows) {
					target = rows[p.selectedLog : p.selectedLog+1]
				}
				mygo.Clipboard.WriteText(logText(target))
			}
			if ui.Button(c, a.t("Export log", "导出日志")).Disabled(len(rows) == 0).Clicked() {
				a.saveText("flamingo-log.txt", logText(rows))
			}
			if ui.Button(c, a.t("Clear log", "清空日志")).Disabled(a.busy || len(rows) == 0).Clicked() {
				a.confirm(a.t("Clear all operation logs?", "清空全部操作日志？"), func() {
					call[json.RawMessage](a, "tool", object{"action": "clear_logs"}, func(_ json.RawMessage, err error) {
						a.result("", err)
						a.logRefresh()
					})
				})
			}
			ui.Text(c, p.logStatus).TextColor(c.Theme().TextMuted)
		})
	})
}
