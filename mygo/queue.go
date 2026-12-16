package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type queuePane struct {
	query, status, category string
	period                  int
	selected                int
	chosen                  ui.Selection[string]
	list                    ui.ListState
	sort                    ui.SortOrder
	layoutPage              string
	focusSearch             bool
	columnPicker            bool
	historySummary          bool
	inspect                 bool
	task                    taskInfo
	tab                     int
	categoryDraft           string
	options                 map[string]string
	fileFlags               []bool
	runtime                 string
}

type choice struct{ value, label string }

// Keep state and protocol values independent of their translated labels.
func choose(c *ui.Context, label string, value *string, choices []choice) ui.Element {
	names := make([]string, len(choices))
	current := ""
	for i, option := range choices {
		names[i] = option.label
		if option.value == *value {
			current = option.label
		}
	}
	control := ui.Select(c, &current, names).Label(label)
	if control.Changed() {
		for _, option := range choices {
			if option.label == current {
				*value = option.value
				break
			}
		}
	}
	return control
}

func (a *desktop) statusName(status string) string {
	switch status {
	case "active":
		return a.t("Transferring", "传输中")
	case "queued":
		return a.t("Queued", "排队")
	case "paused":
		return a.t("Paused", "已暂停")
	case "completed":
		return a.t("Completed", "已完成")
	case "error":
		return a.t("Failed", "失败")
	case "metadata":
		return a.t("Resolving", "解析元数据")
	default:
		return status
	}
}

func matchTask(t task, query string) bool {
	for part := range strings.FieldsSeq(strings.ToLower(query)) {
		key, value, field := strings.Cut(part, ":")
		if field {
			var text string
			switch key {
			case "status":
				text = t.Status
			case "type":
				text = t.Kind
			case "domain":
				text = domainOf(t.Source)
			case "category":
				text = t.Category
			default:
				field = false
			}
			if field {
				if !strings.Contains(strings.ToLower(text), value) {
					return false
				}
				continue
			}
		}
		text := strings.ToLower(strings.Join([]string{t.title(), t.Source, t.Category, t.Directory, t.ID}, " "))
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}

func (q *queuePane) visible(tasks []task, history bool, cutoff int64) []task {
	var rows []task
	for _, t := range tasks {
		if (t.Status == "completed") != history {
			continue
		}
		if history && q.period != 0 && (q.period == 2) != (t.Updated > 0 && t.Updated < cutoff) {
			continue
		}
		if q.status != "" && !history && q.status != t.Status {
			continue
		}
		if q.category != "" && q.category != t.Category {
			continue
		}
		if matchTask(t, q.query) {
			rows = append(rows, t)
		}
	}
	slices.SortStableFunc(rows, func(x, y task) int {
		var n int
		switch q.sort.Column {
		case "name":
			n = strings.Compare(strings.ToLower(x.title()), strings.ToLower(y.title()))
		case "state":
			n = strings.Compare(x.Status, y.Status)
		case "progress":
			n = cmp.Compare(x.progress(), y.progress())
		case "speed":
			n = cmp.Compare(x.Speed, y.Speed)
		case "size":
			n = cmp.Compare(x.Total, y.Total)
		default:
			n = cmp.Compare(x.Updated, y.Updated)
		}
		if q.sort.Descending || q.sort.Column == "" {
			return -n
		}
		return n
	})
	return rows
}

func (q *queuePane) selectedIDs(rows []task) []string {
	var result []string
	for _, t := range rows {
		if q.chosen.Has(t.ID) {
			result = append(result, t.ID)
		}
	}
	if len(result) == 0 && q.selected >= 0 && q.selected < len(rows) {
		return []string{rows[q.selected].ID}
	}
	return result
}

func (a *desktop) queueView(c *ui.Context) {
	q := &a.queue
	history := a.page == "history"
	title := a.t("Current Downloads", "当前下载")
	if history {
		title = a.t("Download History", "下载历史")
	}
	heading(c, title)
	a.transferStrip(c, history)

	cutoff := time.Now().AddDate(0, 0, -30).Unix()
	if q.layoutPage != a.page {
		q.layoutPage = a.page
		q.selected = -1
		q.chosen.Clear()
		q.sort = ui.SortOrder{}
		q.list = ui.ListState{Columns: copyColumns(a.prefs.Columns[a.page])}
	}
	rows := q.visible(a.state.Tasks, history, cutoff)
	q.list.Key = func(i int) any { return rows[i].ID }
	q.list.Label = func(i int) string { return rows[i].title() }
	q.list.Selected, q.list.Selection, q.list.Sort = &q.selected, &q.chosen, &q.sort
	t := c.Theme()
	palette := appearance(t.Dark)
	scale := textScale(c)
	q.list.SelectionColor = palette.selection
	q.list.RoundRows = true
	q.list.RowHeight = 54 * scale
	if a.prefs.Dense {
		q.list.RowHeight = 39 * scale
	}
	columns := []ui.TableColumn{
		{ID: "name", Title: a.t("Name", "名称"), MinWidth: 130 * scale, Sortable: true},
	}
	if history {
		columns = append(columns,
			ui.TableColumn{ID: "size", Title: a.t("Size", "大小"), Width: 105 * scale, Sortable: true},
			ui.TableColumn{ID: "updated", Title: a.t("Completed", "完成时间"), Width: 156 * scale, Sortable: true},
		)
	} else {
		columns = append(columns,
			ui.TableColumn{ID: "progress", Title: a.t("Progress", "进度"), Width: 116 * scale, Sortable: true},
			ui.TableColumn{ID: "speed", Title: a.t("Speed", "速度"), Width: 105 * scale, Sortable: true},
			ui.TableColumn{ID: "eta", Title: a.t("Remaining", "剩余时间"), Width: 92 * scale},
		)
	}
	columns = append(columns,
		ui.TableColumn{ID: "state", Title: a.t("Status", "状态"), Width: 125 * scale, Sortable: true},
		ui.TableColumn{ID: "actions", Title: a.t("Actions", "操作"), Width: 95 * scale},
	)

	a.columnSettings(c, columns)
	shown := slices.DeleteFunc(slices.Clone(columns), func(col ui.TableColumn) bool {
		return col.ID != "name" && slices.Contains(a.prefs.Hidden[a.page], col.ID)
	})

	table := surface(c).Grow(1).MinHeight(0)
	table.MaxHeight(139*scale + max(2, float32(len(rows)))*q.list.RowHeight)
	table.Children(func() {
		a.queueFilters(c, history)
		ui.Box(c).Height(1).FillWidth().Background(t.Border)
		if len(rows) == 0 {
			a.emptyQueue(c, history)
		} else {
			grid := ui.Table(c.Key(a.page), &q.list, shown, len(rows), func(row, col int) {
				item := rows[row]
				switch shown[col].ID {
				case "name":
					ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(30, 30).Shrink(0).Radius(8).Background(palette.selection).Center().Children(func() {
							ui.Icon(c, iconFile).Size(16, 16).TextColor(t.Accent)
						})
						ui.Column(c).MinWidth(0).Grow(1).Gap(2).Children(func() {
							ui.Text(c, item.title()).FontWeight(650).SingleLine().Tooltip(item.title())
							if !a.prefs.Dense {
								source := strings.ToUpper(item.Kind)
								if item.Category != "" {
									source += " · " + item.Category
								}
								ui.Text(c, source).TextColor(t.TextMuted).FontSize(12 * scale).SingleLine()
							}
						})
					})
				case "state":
					icon, color := statusAppearance(c, item.Status)
					ui.Row(c).Gap(4).AlignItems(ui.Center).Tooltip(item.Error).Children(func() {
						ui.Icon(c, icon).Size(13, 13).TextColor(color)
						ui.Text(c, a.statusName(item.Status)).TextColor(color).FontSize(12 * scale).SingleLine()
					})
				case "progress":
					value := item.progress()
					group := ui.Column(c).FillWidth().Gap(3)
					visual := value
					if !c.Preferences().ReduceMotion {
						visual = float64(group.Animate("transfer-progress", float32(value), 220*time.Millisecond))
					}
					group.Children(func() {
						ui.Text(c, fmt.Sprintf("%.0f%%", value*100)).FontFeatures("tnum").SingleLine()
						ui.Progress(c, visual).Label(a.t("Download progress", "下载进度")).FillWidth()
					})
				case "speed":
					ui.Text(c, bytesText(item.Speed)+"/s").FontFeatures("tnum").SingleLine()
				case "eta":
					ui.Text(c, item.eta()).FontFeatures("tnum").SingleLine()
				case "size":
					ui.Text(c, bytesText(item.Total)).FontFeatures("tnum").SingleLine()
				case "updated":
					ui.Text(c, stamp(item.Updated)).SingleLine()
				case "actions":
					a.rowActions(c, item)
				}
			}).Label(title).Grow(1)
			if grid.Changed() {
				before, after := a.prefs.Columns[a.page], q.list.Columns
				if !slices.Equal(before.Order, after.Order) || !maps.Equal(before.Widths, after.Widths) {
					if a.prefs.Columns == nil {
						a.prefs.Columns = map[string]ui.TableLayout{}
					}
					a.prefs.Columns[a.page] = copyColumns(after)
					a.savePreferences()
				}
			}
			if grid.Submitted() && q.selected >= 0 && q.selected < len(rows) {
				a.inspect(rows[q.selected].ID)
			}
		}
		ui.Box(c).Height(1).FillWidth().Background(t.Border)
		a.queueActions(c, rows, history)
	})
}

func (a *desktop) queueFilters(c *ui.Context, history bool) {
	q := &a.queue
	ui.Row(c).Padding(8, 11).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if history {
			ui.Segmented(c, &q.period, a.t("All", "全部"), a.t("Recent", "最近"), a.t("Archive", "归档"))
		} else {
			options := []choice{{"", a.t("All statuses", "所有状态")}}
			for _, status := range []string{"active", "queued", "paused", "error", "metadata"} {
				options = append(options, choice{status, a.statusName(status)})
			}
			choose(c, a.t("Status", "状态"), &q.status, options).Width(135 * textScale(c))
		}
		tags := map[string]bool{}
		for _, item := range a.state.Tasks {
			if item.Category != "" {
				tags[item.Category] = true
			}
		}
		options := []choice{{"", a.t("All categories", "所有分类")}}
		for _, category := range slices.Sorted(maps.Keys(tags)) {
			options = append(options, choice{category, category})
		}
		choose(c, a.t("Category", "分类"), &q.category, options).Width(150 * textScale(c))
		ui.Spacer(c).Grow(1)
		if ui.Button(c, a.t("Columns", "表格列")).Clicked() {
			q.columnPicker = true
		}
	})
}

func (a *desktop) rowActions(c *ui.Context, item task) {
	action, title, icon := "pause", a.t("Pause", "暂停"), iconPause
	switch item.Status {
	case "completed":
		action, title, icon = "open_file", a.t("Open file", "打开文件"), iconFolder
	case "paused":
		action, title, icon = "resume", a.t("Resume", "恢复"), iconPlay
	case "error":
		action, title, icon = "retry", a.t("Retry", "重试"), iconRefresh
	}
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		if glyphButton(c.Key(action), icon, title).Disabled(a.busy || !a.ready).Clicked() {
			a.changeTasks([]string{item.ID}, action, nil)
		}
		if glyphButton(c, iconMore, a.t("Task details", "任务详情")).Disabled(a.busy || !a.ready).Clicked() {
			a.inspect(item.ID)
		}
	})
}

func copyColumns(layout ui.TableLayout) ui.TableLayout {
	return ui.TableLayout{Order: slices.Clone(layout.Order), Widths: maps.Clone(layout.Widths)}
}

func (a *desktop) columnSettings(c *ui.Context, columns []ui.TableColumn) {
	sheet(c, &a.queue.columnPicker, a.t("Table columns", "表格列"), 353, func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, a.t("Table columns", "表格列")).FontSize(21).Bold()
			for _, column := range columns {
				if column.ID == "name" {
					continue
				}
				shown := !slices.Contains(a.prefs.Hidden[a.page], column.ID)
				if ui.Checkbox(c.Key(column.ID), &shown, column.Title).Changed() {
					if a.prefs.Hidden == nil {
						a.prefs.Hidden = map[string][]string{}
					}
					if shown {
						a.prefs.Hidden[a.page] = slices.DeleteFunc(a.prefs.Hidden[a.page], func(id string) bool { return id == column.ID })
					} else {
						a.prefs.Hidden[a.page] = append(a.prefs.Hidden[a.page], column.ID)
					}
					a.savePreferences()
				}
			}
			if ui.Button(c, a.t("Restore defaults", "恢复默认")).Clicked() {
				delete(a.prefs.Hidden, a.page)
				delete(a.prefs.Columns, a.page)
				a.queue.list.Columns = ui.TableLayout{}
				a.savePreferences()
			}
			if ui.Button(c, a.t("Close", "关闭")).Clicked() {
				a.queue.columnPicker = false
			}
		})
	})
}

func (a *desktop) retryFailed() {
	var ids []string
	for _, task := range a.state.Tasks {
		if task.Status == "error" {
			ids = append(ids, task.ID)
		}
	}
	if len(ids) != 0 {
		a.changeTasks(ids, "retry", nil)
	} else {
		a.result(a.t("No failed transfers", "没有失败的传输"), nil)
	}
}

func (a *desktop) transferStrip(c *ui.Context, history bool) {
	t := c.Theme()
	palette := appearance(t.Dark)
	var down, up, total, received, expected int64
	var done, today, count int
	counts := map[string]int{}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	for _, item := range a.state.Tasks {
		down += item.Speed
		up += item.Upload
		if item.Status == "completed" {
			total += item.Total
			done++
			if item.Updated >= start {
				today++
			}
			continue
		}
		count++
		counts[item.Status]++
		if item.Total > 0 {
			received += min(item.Done, item.Total)
			expected += item.Total
		}
	}

	w, _ := c.Size()
	scale := textScale(c)
	if scale > 1.35 {
		// Keep a useful table viewport when text needs more room.
		if history {
			ui.Text(c, fmt.Sprintf("%d %s · %s", done, a.t("completed", "已完成"), bytesText(total))).TextColor(t.TextMuted)
		} else {
			ui.Text(c, fmt.Sprintf("%s %s/s · %s %s/s · %d %s", a.t("Down", "下载"), bytesText(down),
				a.t("Up", "上传"), bytesText(up), count, a.t("tasks", "个任务"))).TextColor(t.TextMuted)
		}
		return
	}
	if history {
		surface(c).Padding(14, 18).Children(func() {
			ui.Row(c).Gap(16).Children(func() {
				a.metric(c, a.t("Completed", "已完成"), fmt.Sprint(done))
				a.metric(c, a.t("Completed today", "今天完成"), fmt.Sprint(today))
				a.metric(c, a.t("History size", "历史总大小"), bytesText(total))
			})
		})
		return
	}

	ui.Row(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
		heroWidth := float32(288)
		if w < 1050 {
			heroWidth = 247
		}
		ui.Column(c).Width(heroWidth).Shrink(0).Gap(7).Padding(14, 16).Radius(14).
			Background(palette.hero).Children(func() {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconDownload).Size(16, 16).TextColor(palette.heroDetail)
				ui.Text(c, a.t("Download Speed", "下载速度")).FontWeight(650).TextColor(palette.heroText)
			})
			ui.Text(c, bytesText(down)+"/s").FontSize(32 * scale).FontWeight(650).FontFeatures("tnum").
				TextColor(palette.heroText).SingleLine()
			progress := float64(0)
			if expected > 0 {
				progress = float64(received) / float64(expected)
			}
			ui.Progress(c, progress).Label(a.t("Overall queue progress", "队列总进度")).FillWidth().Height(4).
				Background(ui.Hex("#66506D")).TextColor(ui.Hex("#F0A3C2"))
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("%d %s", count, a.t("tasks", "个任务"))).TextColor(palette.heroDetail).SingleLine()
				ui.Spacer(c).Grow(1)
				ui.Text(c, a.t("Up", "上传")+" "+bytesText(up)+"/s").TextColor(palette.heroDetail).SingleLine()
			})
		})
		surface(c).Padding(13, 14).Gap(9).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.t("Queue Status", "队列状态")).FontWeight(680)
				ui.Spacer(c).Grow(1)
				if a.state.Storage.Directory != "" {
					ui.Icon(c, iconFolder).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, bytesText(a.state.Storage.Free)+" "+a.t("free", "可用")).TextColor(t.TextMuted).
						FontSize(12 * scale).SingleLine().Tooltip(a.state.Storage.Directory)
				}
			})
			ui.Row(c).Gap(6).Grow(1).AlignItems(ui.Stretch).Children(func() {
				for _, state := range []string{"active", "queued", "paused", "error"} {
					icon, color := statusAppearance(c, state)
					total := counts[state]
					label := a.statusName(state)
					if state == "active" {
						label = a.t("Active", "活动")
					}
					create := ui.Button
					if a.queue.status == state {
						create = ui.PrimaryButton
						color = t.AccentText
					}
					b := create(c.Key(state), "").Label(fmt.Sprintf("%s  %d", label, total)).
						Grow(1).Width(0).MinWidth(0).Padding(7).FocusRingOffset(0)
					b.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, icon).Size(13, 13).Shrink(0).TextColor(color)
								ui.Text(c, label).FontSize(12 * scale).SingleLine()
							})
							ui.Text(c, fmt.Sprint(total)).FontSize(20 * scale).Bold().SingleLine()
						})
					})
					if b.Clicked() {
						if a.queue.status == state {
							a.queue.status = ""
						} else {
							a.queue.status = state
						}
					}
				}
			})
		})
	})
}

func (a *desktop) metric(c *ui.Context, title, value string) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Text(c, title).TextColor(c.Theme().TextMuted)
		ui.Text(c, value).FontSize(23 * textScale(c)).Bold().FontFeatures("tnum").SingleLine()
	})
}

func (a *desktop) emptyQueue(c *ui.Context, history bool) {
	message := a.t("Drop a link or a torrent here, or start a new transfer.", "将链接或种子拖到此处，或创建传输任务。")
	if history {
		message = a.t("Completed transfers appear here.", "已完成的传输会显示在这里。")
	}
	if a.queue.query != "" || a.queue.status != "" || a.queue.category != "" {
		message = a.t("No transfers match the current filters.", "没有符合筛选条件的任务。")
	}
	if a.ready && !setting[bool](a.settings, "first_run_done") {
		message = a.t("Set up your download folder and aria2 to get started.", "先配置下载目录和 aria2，即可开始传输。")
	}
	ui.Column(c).Grow(1).Center().Gap(12).Children(func() {
		ui.Text(c, message).TextColor(c.Theme().TextMuted)
		if a.ready && !setting[bool](a.settings, "first_run_done") {
			if ui.Button(c, a.t("Set up engine", "设置引擎")).Clicked() {
				a.navigate("settings")
			}
		}
	})
}

func (a *desktop) queueActions(c *ui.Context, rows []task, history bool) {
	q := &a.queue
	ids := q.selectedIDs(rows)
	ui.Row(c).Padding(7, 11).Gap(7).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, fmt.Sprintf("%d  %s", len(rows), a.t("shown", "条记录"))).TextColor(c.Theme().TextMuted)
		if len(ids) > 0 {
			ui.Badge(c, fmt.Sprintf("%d %s", len(ids), a.t("selected", "已选")))
		}
		ui.Spacer(c).Grow(1)
		if history {
			if ui.Button(c, a.t("History totals", "历史统计")).Clicked() {
				q.historySummary = true
			}
			if ui.Button(c, a.t("Clear history", "清理历史")).Disabled(a.busy).Clicked() {
				a.confirm(a.t("Remove completed records and keep their files?", "清理已完成的记录并保留文件？"), func() { a.runTool("clear_completed") })
			}
		}
		if len(ids) == 0 {
			return
		}
		disabled := a.busy
		if ui.Button(c, a.t("Inspect", "查看详情")).Disabled(disabled).Clicked() {
			a.inspect(ids[0])
		}
		if !history {
			for _, action := range []choice{
				{"pause", a.t("Pause", "暂停")}, {"resume", a.t("Resume", "恢复")}, {"retry", a.t("Retry", "重试")},
			} {
				if ui.Button(c.Key(action.value), action.label).Disabled(disabled).Clicked() {
					a.changeTasks(ids, action.value, nil)
				}
			}
		}
		if ui.Button(c, a.t("Remove", "移除")).Disabled(disabled).Clicked() {
			a.removeTasks(ids)
		}
	})
}

func (a *desktop) changeTasks(ids []string, action string, data object) {
	request := object{"ids": ids, "action": action}
	maps.Copy(request, data)
	call[[]outcome](a, "change", request, func(results []outcome, err error) {
		if err == nil {
			err = batchError(results)
		}
		if err == nil && action == "copy_path" && len(results) > 0 {
			var path string
			if decodeErr := json.Unmarshal(results[0].Value, &path); decodeErr == nil {
				mygo.Clipboard.WriteText(path)
			}
		}
		a.result(a.t("Transfer updated", "任务已更新"), err)
	})
}

func (a *desktop) removeTasks(ids []string) {
	window := a.window
	message := fmt.Sprintf("%s (%d)", a.t("Remove transfers?", "移除传输任务？"), len(ids))
	buttons := []string{a.t("Cancel", "取消"), a.t("Keep files", "保留文件"), a.t("Delete files", "删除文件")}
	go func() {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: window, Type: mygo.MessageWarning, Message: message, Buttons: buttons,
			CancelButton: 0, DefaultButton: 1, DestructiveButtons: []int{2},
		})
		if err != nil {
			window.Update(func() { a.result("", err) })
		} else if result.Button == 1 || result.Button == 2 {
			window.Update(func() {
				a.queue.inspect = false
				a.changeTasks(ids, "remove", object{"delete_files": result.Button == 2})
			})
		}
	}()
}

func (a *desktop) inspect(id string) {
	call[taskInfo](a, "inspect", object{"id": id}, func(info taskInfo, err error) {
		if err != nil {
			a.result("", err)
			return
		}
		q := &a.queue
		q.task, q.inspect, q.tab = info, true, 0
		q.categoryDraft = info.Task.Category
		q.options = map[string]string{}
		q.runtime = ""
		q.fileFlags = make([]bool, len(info.Files))
		for i, file := range info.Files {
			q.fileFlags[i] = file.Selected
		}
	})
}

func (a *desktop) taskInspector(c *ui.Context) {
	q := &a.queue
	sheet(c, &q.inspect, a.t("Task details", "任务详情"), 720, func() {
		t := q.task.Task
		ids := []string{t.ID}
		ui.Column(c).Gap(10).Children(func() {
			ui.Text(c, t.title()).FontSize(22).Bold().MaxLines(2)
			ui.Text(c, t.Source).TextColor(c.Theme().TextMuted).SingleLine().Tooltip(t.Source)
			ui.Tabs(c, &q.tab, a.t("Overview", "概览"), a.t("Files", "文件"), a.t("Runtime", "运行参数"))
			ui.Scroll(c.Key(q.tab)).Height(255).Children(func() {
				ui.Column(c).Gap(8).Children(func() {
					switch q.tab {
					case 1:
						a.inspectFiles(c, ids)
					case 2:
						a.inspectRuntime(c, t.ID)
					default:
						a.inspectOverview(c, t)
					}
				})
			})
			ui.Row(c).Gap(8).Wrap().Children(func() {
				for _, action := range []choice{
					{"open_file", a.t("Open file", "打开文件")},
					{"open_directory", a.t("Open folder", "打开目录")},
					{"copy_path", a.t("Copy path", "复制路径")},
					{"retry", a.t("Retry", "重试")},
					{"stop_seeding", a.t("Stop seeding", "停止做种")},
				} {
					isBT := t.Kind == "magnet" || t.Kind == "torrent"
					disabled := a.busy || action.value == "stop_seeding" && !isBT || action.value == "open_file" && t.Status != "completed"
					if ui.Button(c.Key(action.value), action.label).Disabled(disabled).Clicked() {
						a.changeTasks(ids, action.value, nil)
					}
				}
				ui.Spacer(c).Grow(1)
				if ui.Button(c, a.t("Close", "关闭")).Clicked() {
					q.inspect = false
				}
			})
		})
	})
}

func (a *desktop) inspectOverview(c *ui.Context, t task) {
	q := &a.queue
	label := fmt.Sprintf("%s · %s / %s · %s", a.statusName(t.Status), bytesText(t.Done), bytesText(t.Total), bytesText(t.Speed)+"/s")
	ui.Text(c, label).Bold()
	ui.Progress(c, t.progress())
	ui.Text(c, t.Directory).MaxLines(2)
	if t.Error != "" {
		ui.Text(c, t.ErrorCode+" "+t.Error).TextColor(c.Theme().Danger)
		ui.Text(c, t.Health+" "+t.Remediation)
	}
	ui.Text(c, fmt.Sprintf("%s %d · %s %s", a.t("Retries", "重试次数"), t.RetryCount, a.t("Checksum", "校验"), t.Checksum))
	if t.Expected != "" || t.Actual != "" {
		ui.Text(c, a.t("Expected ", "预期 ")+t.Expected+"\n"+a.t("Actual ", "实际 ")+t.Actual)
	}
	if q.task.Merge != nil {
		data, _ := json.MarshalIndent(q.task.Merge, "", "  ")
		ui.Text(c, a.t("Media merge", "媒体合并")).Bold()
		ui.Text(c, string(data)).MaxLines(10)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.TextInput(c, &q.categoryDraft).Label(a.t("Category", "分类")).Placeholder(a.t("Category", "分类")).Grow(1)
		if ui.Button(c, a.t("Save category", "保存分类")).Disabled(a.busy).Clicked() {
			a.changeTasks([]string{t.ID}, "category", object{"category": q.categoryDraft})
		}
	})
	ui.Row(c).Gap(8).Children(func() {
		for _, position := range []choice{
			{"top", a.t("To top", "移到顶部")}, {"up", a.t("Up", "上移")},
			{"down", a.t("Down", "下移")}, {"bottom", a.t("To bottom", "移到底部")},
		} {
			if ui.Button(c.Key(position.value), position.label).Disabled(a.busy || t.Status == "completed").Clicked() {
				a.changeTasks([]string{t.ID}, "move", object{"position": position.value})
			}
		}
	})
}

func (a *desktop) inspectFiles(c *ui.Context, ids []string) {
	q := &a.queue
	if len(q.task.Files) == 0 {
		ui.Text(c, a.t("The engine has not reported files yet.", "下载引擎尚未返回文件。"))
		return
	}
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, a.t("Select all", "全选")).Clicked() {
			for i := range q.fileFlags {
				q.fileFlags[i] = true
			}
		}
		if ui.Button(c, a.t("Invert", "反选")).Clicked() {
			for i := range q.fileFlags {
				q.fileFlags[i] = !q.fileFlags[i]
			}
		}
		if ui.PrimaryButton(c, a.t("Apply file selection", "应用文件选择")).Disabled(a.busy).Clicked() {
			indexes := make([]int, 0)
			for i, selected := range q.fileFlags {
				if selected {
					indexes = append(indexes, i)
				}
			}
			a.changeTasks(ids, "select_files", object{"indexes": indexes})
		}
	})
	for i, file := range q.task.Files {
		ui.Checkbox(c.Key(i), &q.fileFlags[i], file.Path+"  ·  "+bytesText(file.Done)+" / "+bytesText(file.Length))
	}
}

func (a *desktop) inspectRuntime(c *ui.Context, id string) {
	q := &a.queue
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		if ui.Button(c, a.t("Load peers and runtime status", "读取节点及实时状态")).Disabled(a.busy).Clicked() {
			call[object](a, "tool", object{"action": "runtime", "id": id}, func(data object, err error) {
				if err == nil {
					raw, _ := json.MarshalIndent(data, "", "  ")
					q.runtime = string(raw)
				}
				a.result("", err)
			})
		}
		if ui.PrimaryButton(c, a.t("Apply overrides", "应用参数")).Disabled(a.busy || len(q.options) == 0).Clicked() {
			a.changeTasks([]string{id}, "runtime_options", object{"options": maps.Clone(q.options)})
		}
	})
	ui.Form(c, func() {
		for _, field := range []choice{
			{"max-download-limit", a.t("Download limit", "下载限速")},
			{"max-upload-limit", a.t("Upload limit", "上传限速")},
			{"max-connection-per-server", a.t("Connections per host", "单服务器连接数")},
			{"split", a.t("Segments", "分片数")},
			{"seed-ratio", a.t("Seed ratio", "做种比例")},
			{"seed-time", a.t("Seed minutes", "做种分钟数")},
		} {
			value := q.options[field.value]
			ui.Field(c.Key(field.value), field.label, func() {
				if ui.TextInput(c, &value).Placeholder(a.t("Keep current", "保持当前值")).Changed() {
					if value == "" {
						delete(q.options, field.value)
					} else {
						q.options[field.value] = value
					}
				}
			})
		}
	})
	if q.runtime != "" {
		ui.Text(c, q.runtime).Selectable()
	}
}

func (a *desktop) historyInspector(c *ui.Context) {
	sheet(c, &a.queue.historySummary, a.t("History totals", "历史统计"), 490, func() {
		groups, domains := map[string]int{}, map[string]int{}
		var total int64
		count := 0
		for _, task := range a.state.Tasks {
			if task.Status == "completed" {
				total += task.Total
				count++
				if task.Category != "" {
					groups[task.Category]++
				}
				if domain := domainOf(task.Source); domain != "" {
					domains[domain]++
				}
			}
		}
		ui.Column(c).Gap(10).Children(func() {
			ui.Text(c, a.t("History totals", "历史统计")).FontSize(22).Bold()
			ui.Text(c, fmt.Sprintf("%d  ·  %s", count, bytesText(total)))
			ui.Scroll(c).Height(230).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					for _, group := range []struct {
						name string
						data map[string]int
					}{
						{a.t("Categories", "分类"), groups}, {a.t("Domains", "来源域名"), domains},
					} {
						ui.Text(c, group.name).Bold()
						for _, key := range slices.Sorted(maps.Keys(group.data)) {
							ui.Text(c, fmt.Sprintf("%s  ·  %d", key, group.data[key]))
						}
					}
				})
			})
			if ui.Button(c, a.t("Close", "关闭")).Clicked() {
				a.queue.historySummary = false
			}
		})
	})
}
