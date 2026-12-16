package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

//go:embed icon.png
var appIcon []byte

var brandIcon, _ = ui.DecodeImage(appIcon)

type desktop struct {
	window   *mygo.Window
	tray     *mygo.Tray
	engine   *engine
	path     string
	profile  string
	done     chan struct{}
	prefs    preferences
	settings object
	state    snapshot
	page     string
	composer bool
	status   string
	failed   bool
	busy     bool
	ready    bool
	lastClip string
	clipSeen bool

	queue           queuePane
	compose         composePane
	composeRevision uint64
	discovery       discoveryPane
	panels          settingsPane
	tools           toolsPane
	palette         bool
	command         string
	completions     []task
}

func (a *desktop) t(en, zh string) string {
	if a.prefs.Locale == "zh-CN" {
		return zh
	}
	return en
}

func loadPreferences(path string) preferences {
	var p preferences
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &p)
	}
	if p.Width < 930 || p.Width > 4000 || p.Height < 620 || p.Height > 2500 {
		p.Width, p.Height = 1240, 790
	}
	return p
}

func (a *desktop) savePreferences() {
	data, err := json.MarshalIndent(a.prefs, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(a.profile, "desktop.json"), data, 0600)
	}
	if err != nil {
		log.Printf("write desktop preferences: %v", err)
	}
}

func main() {
	root, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	profile := flag.String("profile", filepath.Join(root, "Flamingo Native"), "directory for application data")
	program := flag.String("aria2", "", "path to the aria2c executable")
	locale := flag.String("locale", "", "en-US or zh-CN")
	flag.Parse()
	absoluteProfile, err := filepath.Abs(*profile)
	if err != nil {
		log.Fatal(err)
	}
	*profile = absoluteProfile
	if *profile == filepath.Join(root, "Flamingo Native") && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := os.MkdirAll(*profile, 0700); err != nil {
		log.Fatal(err)
	}

	a := &desktop{
		profile: *profile, path: *program, done: make(chan struct{}), page: "queue",
		settings: object{}, prefs: loadPreferences(filepath.Join(*profile, "desktop.json")),
	}
	if *locale == "en-US" || *locale == "zh-CN" {
		a.prefs.Locale = *locale
	}
	a.queue.selected = -1
	a.discovery.selected = -1
	a.tools.selectedLog = -1
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		var sources []string
		for _, arg := range args {
			if validSource(arg) {
				sources = append(sources, arg)
			}
		}
		if len(sources) > 0 {
			a.openSources(strings.Join(sources, "\n"))
		} else if a.window != nil {
			a.window.Show()
			a.window.Restore()
			a.window.Focus()
		}
	})
	mygo.App.WhenReady(func() {
		if a.prefs.Locale == "" {
			a.prefs.Locale = "en-US"
			for _, language := range mygo.App.PreferredLanguages() {
				if strings.HasPrefix(language, "zh") {
					a.prefs.Locale = "zh-CN"
					break
				}
				if strings.HasPrefix(language, "en") {
					break
				}
			}
		}
		mygo.App.SetLanguages(a.prefs.Locale)
		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Flamingo Native", Content: ui.View(a.view),
			Width: a.prefs.Width, Height: a.prefs.Height, MinWidth: 930, MinHeight: 620,
		})
		a.installMenu()
		a.installTray()
		a.window.OnClose(func(event *mygo.CloseEvent) {
			w, h := a.window.ContentSize()
			a.prefs.Width, a.prefs.Height = w, h
			a.savePreferences()
			if a.tray != nil && setting[bool](a.settings, "minimize_to_tray") {
				event.PreventDefault()
				a.window.Hide()
			}
		})
		a.window.OnClosed(func() { mygo.App.Quit() })
		mygo.App.OnOpenURL(func(value string) { a.openSources(value) })
		mygo.App.OnOpenFile(func(value string) { a.openSources(value) })
		if flag.NArg() != 0 {
			a.openSources(strings.Join(flag.Args(), "\n"))
		}
		a.connect()
	})
	err = mygo.App.Run()
	close(a.done)
	if a.engine != nil {
		a.engine.close()
	}
	if err != nil {
		log.Fatal(err)
	}
}

func (a *desktop) connect() {
	if a.busy || a.engine != nil {
		return
	}
	a.busy = true
	go func() {
		engine, err := launchEngine(a.path, a.profile)
		settings := object{}
		if err == nil {
			err = engine.call("settings", nil, &settings)
		}
		if err != nil && engine != nil {
			engine.close()
			engine = nil
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.result("", err)
				return
			}
			a.engine, a.settings, a.ready = engine, settings, true
			if setting[bool](settings, "start_minimized") {
				a.window.Minimize()
			}
			a.result("", nil)
			go a.poll(engine)
		})
	}()
}

func (a *desktop) poll(engine *engine) {
	refresh := func() bool {
		var state snapshot
		err := engine.call("snapshot", nil, &state)
		select {
		case <-a.done:
			return false
		default:
		}
		disconnected := errors.Is(err, errEngineDisconnected)
		if disconnected {
			engine.close()
		}
		mygo.RunOnMain(func() {
			if err != nil {
				if disconnected && a.engine == engine {
					a.engine, a.ready = nil, false
				}
				a.result("", err)
				a.window.Invalidate()
			} else if a.receive(state) {
				a.window.Invalidate()
			}
			a.watchClipboard()
			if a.tools.follow {
				a.logRefresh()
			}
		})
		return !disconnected
	}
	if !refresh() {
		return
	}
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			if !refresh() {
				return
			}
		case <-a.done:
			return
		}
	}
}

func (a *desktop) receive(state snapshot) bool {
	completions := state.Completions
	state.Completions = nil
	changed := len(completions) > 0 || !reflect.DeepEqual(a.state, state)
	notice := state.Notice
	if notice != nil {
		a.result(notice.Message, nil)
	}
	if a.state.Tasks != nil {
		prior := make(map[string]string, len(a.state.Tasks))
		for _, t := range a.state.Tasks {
			prior[t.ID] = t.Status
		}
		for _, t := range state.Tasks {
			if previous := prior[t.ID]; previous != "" && previous != t.Status && t.Status == "error" {
				a.onTaskFinished(t)
			}
		}
	}
	a.state = state
	for _, item := range completions {
		a.onTaskFinished(item)
	}
	if len(completions) > 0 && a.showCompletionDialog() {
		a.completions = append(a.completions, completions...)
		if window := a.window; window != nil && (!window.IsVisible() || window.IsMinimized()) {
			window.Show()
			window.Restore()
		}
	}
	return changed
}

func (a *desktop) showCompletionDialog() bool {
	enabled, configured := a.settings["show_completion_dialog"].(bool)
	return !configured || enabled
}

func (a *desktop) onTaskFinished(task task) {
	if task.Status == "completed" {
		engine := a.engine
		action := setting[string](a.settings, "post_complete_action")
		if action == "open_dir" || action == "open_file" {
			if action == "open_dir" {
				action = "open_directory"
			}
			go func() {
				_ = engine.call("change", object{"ids": []string{task.ID}, "action": action}, nil)
			}()
		}
	}
	if !setting[bool](a.settings, "notify_on_complete") {
		return
	}
	title := a.statusName(task.Status)
	window := a.window
	go func() {
		n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: task.title()})
		n.OnClick(func() { window.Show(); window.Restore(); window.Focus() })
		_ = n.Show()
	}()
}

func (a *desktop) watchClipboard() {
	if !setting[bool](a.settings, "clipboard_watch_enabled") {
		a.clipSeen = false
		return
	}
	next := strings.TrimSpace(mygo.Clipboard.ReadText())
	if !a.clipSeen {
		a.lastClip, a.clipSeen = next, true
		return
	}
	if next == a.lastClip {
		return
	}
	a.lastClip = next
	if !strings.ContainsAny(next, "\r\n") && validSource(next) {
		a.compose.clipboard = next
		a.window.Invalidate()
	}
}

func (a *desktop) result(message string, err error) {
	a.failed = err != nil
	if err != nil {
		a.status = err.Error()
	} else {
		a.status = message
	}
}

func work[T any](a *desktop, request func(*engine) (T, error), done func(T, error)) {
	if a.busy || a.engine == nil {
		return
	}
	a.busy = true
	engine := a.engine
	go func() {
		value, err := request(engine)
		select {
		case <-a.done:
			return
		default:
		}
		a.window.Update(func() {
			a.busy = false
			done(value, err)
		})
	}()
}

func call[T any](a *desktop, method string, data any, done func(T, error)) {
	work(a, func(e *engine) (T, error) {
		var value T
		err := e.call(method, data, &value)
		return value, err
	}, done)
}

func (a *desktop) openSources(sources string) {
	if !a.composer {
		a.compose = composePane{source: sources}
		a.composeRevision++
		a.result("", nil)
	} else if sources != "" {
		a.compose.source = strings.TrimSpace(a.compose.source + "\n" + sources)
	}
	a.composer = true
	if a.window != nil {
		a.window.Show()
		a.window.Restore()
		a.window.Invalidate()
	}
}

func (a *desktop) navigate(page string) {
	if page != a.page {
		a.page = page
		a.command = ""
		if page == "settings" || page == "automation" {
			a.loadPanel()
		}
	}
	if a.window != nil {
		a.window.Invalidate()
	}
}

func (a *desktop) view(c *ui.Context) {
	base := c.Theme()
	switch setting[string](a.settings, "ui_theme") {
	case "light":
		base = ui.LightTheme()
	case "dark":
		base = ui.DarkTheme()
	}
	theme := *base
	if theme.Dark {
		theme.Background = ui.Hex("#1B1822")
		theme.Surface = ui.Hex("#2C2734")
		theme.SurfaceHover = ui.Hex("#3A3141")
		theme.Border = ui.Hex("#474052")
		theme.Text = ui.Hex("#FAF5FB")
		theme.TextMuted = ui.Hex("#C5B9CB")
		theme.Accent = ui.Hex("#F4A8C8")
		theme.AccentText = ui.Hex("#2B1423")
		theme.AccentHover = ui.Hex("#FFC2DA")
		theme.AccentPressed = ui.Hex("#E695B8")
	} else {
		theme.Background = ui.Hex("#F6F3F8")
		theme.Surface = ui.Hex("#F8F5FA")
		theme.SurfaceHover = ui.Hex("#F1E7F1")
		theme.Border = ui.Hex("#DED6E4")
		theme.Text = ui.Hex("#21192C")
		theme.TextMuted = ui.Hex("#64596F")
		theme.Accent = ui.Hex("#98284F")
		theme.AccentText = ui.Hex("#FFFFFF")
		theme.AccentHover = ui.Hex("#852044")
		theme.AccentPressed = ui.Hex("#721C3A")
	}
	theme.SurfacePressed = appearance(theme.Dark).selection
	theme.Focus, theme.InactiveAccent = theme.Accent, theme.Accent
	theme.Radius = 8
	prefs := c.Preferences()
	prefs.Accent = ui.Transparent
	if base == c.Theme() {
		// MyGO has already scaled the default theme's font.
		theme.FontSize = ui.LightTheme().FontSize
	}
	theme.FontSize = max(13, theme.FontSize)
	ui.Themed(c, theme.WithPreferences(prefs)).Fill().Children(func() { a.workspace(c) })
}

func (a *desktop) workspace(c *ui.Context) {
	t := c.Theme()
	w, h := c.Size()
	root := ui.Row(c).Size(w, h).AlignItems(ui.Stretch).Background(t.Background)
	modalOpen := a.composer || a.queue.inspect || a.queue.columnPicker || a.queue.historySummary || a.palette
	completionOpen := !modalOpen && len(a.completions) > 0
	if (modalOpen || completionOpen) && !c.Preferences().ReduceTransparency && !c.Preferences().HighContrast {
		root.Blur(2)
	}
	if drop, ok := ui.DropData(root, transfer.DropOptions{Formats: []transfer.Format{transfer.FileList, transfer.URIList, transfer.Text}}); ok {
		if files, err := drop.Data.Files(); err == nil && len(files) != 0 {
			a.openSources(strings.Join(files, "\n"))
		} else if text, err := drop.Data.Read(transfer.Text); err == nil {
			a.openSources(string(text))
		} else if text, err := drop.Data.Read(transfer.URIList); err == nil {
			a.openSources(string(text))
		}
	}
	root.Children(func() {
		a.sidebar(c)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			a.toolbar(c)
			ui.Box(c).Height(1).FillWidth().Background(t.Border)
			margin := float32(26)
			if w < 1050 {
				margin = 18
			}
			ui.Column(c.Key(a.page)).Grow(1).MinHeight(0).Gap(14).Padding(19, margin, 16).Children(func() {
				if !a.composer && a.failed {
					ui.Text(c, a.status).TextColor(t.Danger).MaxLines(2)
				}
				switch a.page {
				case "discover":
					a.discoveryView(c)
				case "settings", "automation":
					a.settingsView(c)
				case "diagnostics":
					a.diagnostics(c)
				default:
					a.queueView(c)
				}
				if !a.composer && !a.failed && (a.busy || a.status != "") {
					message := a.status
					if a.busy {
						message = a.t("Working…", "处理中…")
					}
					ui.Text(c, message).TextColor(t.TextMuted).MaxLines(2)
				}
			})
		})
	})
	a.commandPalette(c)
	a.composeDialog(c)
	a.taskInspector(c)
	a.historyInspector(c)
	if completionOpen {
		a.completionDialog(c)
	} else if modalOpen && len(a.completions) > 0 &&
		!(a.composer || a.queue.inspect || a.queue.columnPicker || a.queue.historySummary || a.palette) {
		c.Invalidate()
	}
}

func (a *desktop) completionDialog(c *ui.Context) {
	item := a.completions[0]
	open := true
	title := a.t("Download complete", "下载完成")
	sheet(c.Key(item.ID), &open, title, 520, func() {
		ui.Text(c, title).FontSize(22).Bold()
		ui.Text(c, item.title()).MaxLines(2)
		ui.Text(c, item.Directory).TextColor(c.Theme().TextMuted).MaxLines(2).Tooltip(item.Directory)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if ui.Button(c, a.t("Close", "关闭")).Clicked() {
				open = false
			}
			ui.Spacer(c).Grow(1)
			for _, action := range []choice{
				{"open_directory", a.t("Open folder", "打开目录")},
				{"open_file", a.t("Open file", "打开文件")},
			} {
				if ui.Button(c.Key(action.value), action.label).Disabled(a.busy || a.engine == nil).Clicked() {
					a.changeTasks([]string{item.ID}, action.value, nil)
					open = false
				}
			}
		})
	})
	if !open {
		a.completions = a.completions[1:]
		c.Invalidate()
	}
}

func (a *desktop) sidebar(c *ui.Context) {
	t := c.Theme()
	w, _ := c.Size()
	sideWidth := float32(210)
	if w < 1050 {
		sideWidth = 182
	}
	bg := appearance(t.Dark).sidebar
	ui.Column(c).Width(sideWidth).Shrink(0).Padding(12).Gap(14).Background(bg).Children(func() {
		ui.Row(c).Padding(6, 8).Gap(10).AlignItems(ui.Center).Children(func() {
			if brandIcon != nil {
				ui.Image(c, brandIcon).Size(36, 36).Radius(9)
			}
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, "Flamingo").FontSize(19 * textScale(c)).Bold().SingleLine()
				ui.Text(c, a.t("Downloader", "下载器")).TextColor(t.TextMuted).SingleLine()
			})
		})
		var currentCount, historyCount int
		for _, item := range a.state.Tasks {
			if item.Status == "completed" {
				historyCount++
			} else {
				currentCount++
			}
		}
		current := a.page
		menu := ui.Sidebar(c, &current, func() {
			ui.SidebarSection(c, a.t("Library", "下载资料库"), nil, func() {
				ui.SidebarItem(c, "queue", iconDownload, a.t("Downloading", "下载中")).MinHeight(36).
					Children(func() { ui.Badge(c, fmt.Sprint(currentCount)) })
				ui.SidebarItem(c, "history", iconHistory, a.t("History", "下载历史")).MinHeight(36).
					Children(func() { ui.Badge(c, fmt.Sprint(historyCount)) })
				ui.SidebarItem(c, "discover", iconDiscover, a.t("Media Discovery", "媒体发现")).MinHeight(36)
			})
			ui.SidebarSection(c, a.t("Manage", "管理"), nil, func() {
				ui.SidebarItem(c, "automation", iconRules, a.t("Rules", "规则")).MinHeight(36)
				ui.SidebarItem(c, "settings", iconSettings, a.t("Preferences", "偏好设置")).MinHeight(36)
				ui.SidebarItem(c, "diagnostics", iconConsole, a.t("Service console", "服务控制台")).MinHeight(36)
			})
		}).Background(bg).Padding(0).Grow(1)
		if menu.Changed() {
			a.navigate(current)
		}
		if a.ready {
			ui.Box(c).Height(1).FillWidth().Background(t.Border)
			ui.Row(c).Padding(2, 7, 5).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(appearance(t.Dark).completed)
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, a.t("Download engine", "下载引擎")).FontWeight(600)
					ui.Text(c, a.t("Connected", "已连接")).TextColor(t.TextMuted)
				})
			})
		} else if ui.Button(c, a.t("Connect engine", "连接引擎")).Disabled(a.busy).Clicked() {
			a.connect()
		}
	})
}

func (a *desktop) toolbar(c *ui.Context) {
	palette := appearance(c.Theme().Dark)
	ui.Row(c).Padding(10, 18).Gap(10).AlignItems(ui.Center).Background(palette.card).Children(func() {
		label := a.t("New Download", "新建下载")
		button := ui.PrimaryButton(c, "").Label(label).MinHeight(36).Children(func() {
			ui.Icon(c, iconAdd).Size(16, 16)
			ui.Text(c, label).FontWeight(650).SingleLine()
		})
		if button.Clicked() {
			a.openSources("")
		}
		if a.page == "queue" || a.page == "history" {
			search := ui.SearchField(c, &a.queue.query).Label(a.t("Search transfers", "搜索任务")).
				Placeholder(a.t("Search downloads", "搜索下载")).Grow(1).MinWidth(90).MaxWidth(345)
			if a.queue.focusSearch {
				search.Focus()
				a.queue.focusSearch = false
			}
		}
		ui.Spacer(c).Grow(1)
		if a.compose.clipboard != "" {
			if ui.Button(c, a.t("Review clipboard link", "查看剪贴板链接")).Clicked() {
				a.openSources(a.compose.clipboard)
				a.compose.clipboard = ""
			}
		}
		if glyphButton(c, iconRefresh, a.t("Refresh", "刷新")).Disabled(a.busy || !a.ready).Clicked() {
			a.refresh()
		}
		if glyphButton(c, iconMore, a.t("Commands", "命令")).Clicked() {
			a.palette = true
		}
	})
}

func (a *desktop) refresh() {
	call[snapshot](a, "snapshot", nil, func(data snapshot, err error) {
		if err != nil {
			a.result("", err)
		} else {
			a.receive(data)
		}
	})
}

func (a *desktop) installTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "flamingo-native", Icon: appIcon, ToolTip: "Flamingo Native"})
	if err != nil {
		log.Printf("create tray: %v", err)
		return
	}
	restore := func() { a.window.Show(); a.window.Restore(); a.window.Focus() }
	tray.OnClick(restore)
	tray.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Label: a.t("Show Flamingo", "显示 Flamingo"), Click: func(*mygo.MenuItem, *mygo.Window) { restore() }},
		{Role: mygo.RoleQuit},
	}))
	a.tray = tray
}

type appAction struct {
	id, title, shortcut string
	run                 func()
}

func (a *desktop) actions() []appAction {
	return []appAction{
		{"add", a.t("New Download", "新建下载"), "CmdOrCtrl+N", func() { a.openSources("") }},
		{"paste", a.t("Review clipboard", "查看剪贴板"), "CmdOrCtrl+Shift+V", func() { a.openSources(mygo.Clipboard.ReadText()) }},
		{"refresh", a.t("Refresh", "刷新"), "CmdOrCtrl+R", a.refresh},
		{"search", a.t("Search transfers", "搜索任务"), "CmdOrCtrl+F", func() {
			if a.page != "history" {
				a.navigate("queue")
			}
			a.queue.focusSearch = true
			a.window.Invalidate()
		}},
		{"queue", a.t("Transfers", "传输任务"), "CmdOrCtrl+1", func() { a.navigate("queue") }},
		{"history", a.t("History", "下载历史"), "CmdOrCtrl+2", func() { a.navigate("history") }},
		{"discover", a.t("Find resources", "查找资源"), "CmdOrCtrl+3", func() { a.navigate("discover") }},
		{"settings", a.t("Preferences", "偏好设置"), "CmdOrCtrl+,", func() { a.navigate("settings") }},
		{"console", a.t("Service console", "服务控制台"), "CmdOrCtrl+L", func() { a.navigate("diagnostics") }},
		{"logs", a.t("Operation log", "操作日志"), "CmdOrCtrl+Shift+L", a.openLogs},
		{"pause", a.t("Pause all", "全部暂停"), "", func() { a.runTool("pause_all") }},
		{"resume", a.t("Resume all", "全部恢复"), "", func() { a.runTool("resume_all") }},
		{"retry", a.t("Retry failed transfers", "重试失败任务"), "", a.retryFailed},
		{"export", a.t("Export tasks", "导出任务"), "", a.exportTasks},
		{"import", a.t("Import tasks", "导入任务"), "", a.importTasks},
		{"palette", a.t("Commands", "命令面板"), "CmdOrCtrl+Shift+P", func() { a.palette = true; a.window.Invalidate() }},
	}
}

func (a *desktop) installMenu() {
	var file, view, queue []*mygo.MenuItem
	for _, action := range a.actions() {
		shortcut := action.shortcut
		if binding, ok := a.prefs.Shortcuts[action.id]; ok {
			shortcut = binding
		}
		item := &mygo.MenuItem{Label: action.title, Accelerator: shortcut, Click: func(*mygo.MenuItem, *mygo.Window) { action.run() }}
		switch action.id {
		case "add", "paste", "export", "import":
			file = append(file, item)
		case "pause", "resume", "retry":
			queue = append(queue, item)
		default:
			view = append(view, item)
		}
	}
	file = append(file, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: a.t("File", "文件"), Submenu: file},
		{Role: mygo.RoleEditMenu},
		{Label: a.t("View", "视图"), Submenu: view},
		{Label: a.t("Transfers", "传输"), Submenu: queue},
		{Role: mygo.RoleWindowMenu},
	})
	if runtime.GOOS == "darwin" {
		mygo.App.SetMenu(menu)
	} else {
		a.window.SetMenu(menu)
	}
}

func (a *desktop) commandPalette(c *ui.Context) {
	sheet(c, &a.palette, a.t("Commands", "命令"), 510, func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, a.t("Commands", "命令")).FontSize(20).Bold()
			ui.SearchField(c, &a.command).Placeholder(a.t("Find a command", "搜索命令")).AutoFocus()
			ui.Scroll(c).Height(275).Children(func() {
				ui.Column(c).Gap(5).Children(func() {
					for _, action := range a.actions() {
						if action.id != "palette" && strings.Contains(strings.ToLower(action.title), strings.ToLower(a.command)) {
							if ui.Button(c.Key(action.id), action.title).Clicked() {
								a.palette, a.command = false, ""
								action.run()
							}
						}
					}
				})
			})
			if ui.Button(c, a.t("Close", "关闭")).Clicked() {
				a.palette = false
			}
		})
	})
}

func (a *desktop) confirm(message string, action func()) {
	window := a.window
	cancel, confirm := a.t("Cancel", "取消"), a.t("Continue", "继续")
	go func() {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: window, Type: mygo.MessageWarning, Message: message,
			Buttons: []string{cancel, confirm}, CancelButton: 0, DefaultButton: 0, DestructiveButtons: []int{1},
		})
		if err != nil {
			window.Update(func() { a.result("", err) })
		} else if result.Button == 1 {
			window.Update(action)
		}
	}()
}

func validSource(source string) bool {
	if filepath.IsAbs(source) && slices.Contains([]string{".torrent", ".metalink", ".meta4"}, strings.ToLower(filepath.Ext(source))) {
		return true
	}
	u, err := url.Parse(source)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https", "ftp":
		return u.Host != ""
	case "magnet":
		return u.Query().Get("xt") != ""
	}
	return false
}

func readInputFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("choose a regular file")
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("file exceeds %s", bytesText(limit))
	}
	return os.ReadFile(path)
}
