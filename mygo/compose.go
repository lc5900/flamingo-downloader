package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type composePane struct {
	source, clipboard, preset string
	options                   map[string]string
	advanced, showPresets     bool
}

type preset struct {
	Name    string `json:"name"`
	Kind    string `json:"task_type"`
	Options object `json:"options"`
}

type fieldSpec struct {
	key, en, zh, kind string
}

var advancedOptions = []fieldSpec{
	{"out", "Output name", "输出文件名", "text"},
	{"merge_format", "Merge format", "合并格式", "text"},
	{"max_download_limit", "Download limit", "下载限速", "text"},
	{"max_upload_limit", "Upload limit", "上传限速", "text"},
	{"split", "Segments", "分片数", "integer"},
	{"max_connection_per_server", "Connections per host", "单服务器连接数", "integer"},
	{"seed_ratio", "Seed ratio", "做种比例", "decimal"},
	{"seed_time", "Seed minutes", "做种分钟数", "integer"},
	{"user_agent", "User-Agent", "User-Agent", "text"},
	{"referer", "Referer", "Referer", "text"},
	{"checksum_algorithm", "Checksum algorithm", "校验算法", "text"},
	{"checksum_value", "Expected checksum", "预期校验值", "text"},
	{"headers", "Request headers", "请求头", "multiline"},
	{"cookie", "Cookie", "Cookie", "secret"},
}

func (a *desktop) composeDialog(c *ui.Context) {
	sheet(c, &a.composer, a.t("New Download", "新建下载"), 690, func() { a.composeView(c) })
}

func (a *desktop) composeView(c *ui.Context) {
	p := &a.compose
	if p.options == nil {
		p.options = map[string]string{}
	}
	t := c.Theme()
	_, h := c.Size()
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(44, 44).Radius(12).Background(appearance(t.Dark).selection).Center().Children(func() {
			ui.Icon(c, iconDownload).Size(23, 23).TextColor(t.Accent)
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, a.t("New Download", "新建下载")).FontSize(23 * textScale(c)).Bold()
			ui.Text(c, a.t("Enter one link or torrent path per line.", "每行填写一个链接或种子路径。")).TextColor(t.TextMuted)
		})
	})
	ui.Scroll(c).Height(min(425, h-205)).MinHeight(100).Shrink(1).Children(func() {
		ui.Column(c).Gap(11).Padding(3, 5, 3, 3).Children(func() {
			ui.Text(c, a.t("Transfer sources", "传输来源")).FontWeight(650)
			ui.TextArea(c, &p.source).Height(105).Label(a.t("Transfer sources", "传输来源")).
				AutoFocus().
				Placeholder("https://example.com/archive.zip\nmagnet:?xt=urn:btih:…")
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Button(c, a.t("Choose file", "选择种子或 Metalink")).Clicked() {
					a.pickTorrents()
				}
				if ui.Button(c, a.t("Paste", "粘贴")).Clicked() {
					a.openSources(mygo.Clipboard.ReadText())
				}
				if ui.Button(c, a.t("Review links", "复核链接")).Disabled(a.busy || !a.ready || strings.TrimSpace(p.source) == "").Clicked() {
					a.discover(p.source, false, true)
				}
			})
			ui.Box(c).Height(1).FillWidth().Background(t.Border)
			ui.Form(c, func() {
				a.optionField(c, p.options, fieldSpec{"save_dir", "Save directory", "保存目录", "folder"})
				a.optionField(c, p.options, fieldSpec{"category", "Category", "分类", "text"})
			})
			ui.Row(c).Children(func() {
				if ui.Button(c, a.t("Suggest directory from rules", "按规则推荐目录")).Disabled(a.busy || !a.ready).Clicked() {
					source, _, _ := strings.Cut(strings.TrimSpace(p.source), "\n")
					options := p.options
					call[object](a, "suggest", object{"source": strings.TrimSpace(source)}, func(data object, err error) {
						if err == nil {
							options["save_dir"] = setting[string](data, "save_dir")
						}
						a.result(a.t("Directory suggested", "已推荐保存目录"), err)
					})
				}
			})
			ui.Collapsible(c, a.t("Presets", "下载预设"), &p.showPresets, func() { a.presetControls(c) })
			ui.Collapsible(c, a.t("Advanced parameters", "高级参数"), &p.advanced, func() {
				ui.Form(c, func() {
					for _, field := range advancedOptions {
						a.optionField(c, p.options, field)
					}
				})
			})
		})
	})
	if a.failed {
		ui.Text(c, a.status).TextColor(t.Danger).MaxLines(2)
	}
	ui.Box(c).Height(1).FillWidth().Background(t.Border)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Spacer(c).Grow(1)
		if ui.Button(c, a.t("Cancel", "取消")).Clicked() {
			a.composer = false
		}
		label := a.t("Add to queue", "加入队列")
		if a.busy {
			label = a.t("Working…", "处理中…")
		}
		if ui.PrimaryButton(c, label).Disabled(a.busy || !a.ready || strings.TrimSpace(p.source) == "").Clicked() {
			a.submitTransfer()
		}
	})
}

func (a *desktop) optionField(c *ui.Context, values map[string]string, spec fieldSpec) {
	value := values[spec.key]
	ui.Field(c.Key(spec.key), a.t(spec.en, spec.zh), func() {
		switch spec.kind {
		case "multiline":
			if ui.TextArea(c, &value).Height(72).Changed() {
				values[spec.key] = value
			}
		case "folder":
			ui.Row(c).Gap(8).Children(func() {
				if ui.TextInput(c, &value).Grow(1).Changed() {
					values[spec.key] = value
				}
				if ui.Button(c, a.t("Browse", "浏览")).Clicked() {
					a.pickDirectory(values, spec.key)
				}
			})
		default:
			input := ui.TextInput(c, &value)
			if spec.kind == "secret" {
				input.Password()
			}
			if input.Changed() {
				values[spec.key] = value
			}
		}
	})
}

func parseOption(spec fieldSpec, value string) (any, error) {
	if value == "" {
		return nil, nil
	}
	switch spec.kind {
	case "integer":
		number, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("%s: enter a nonnegative whole number", spec.en)
		}
		return number, nil
	case "decimal":
		number, err := strconv.ParseFloat(value, 64)
		if err != nil || number < 0 || !json.Valid([]byte(value)) {
			return nil, fmt.Errorf("%s: enter a nonnegative number", spec.en)
		}
		return number, nil
	case "multiline":
		if spec.key == "headers" {
			return sourceLines(value), nil
		}
	}
	return value, nil
}

func (p *composePane) payload() (object, error) {
	options := object{}
	for _, key := range []string{"save_dir", "category"} {
		if value := strings.TrimSpace(p.options[key]); value != "" {
			options[key] = value
		}
	}
	for _, spec := range advancedOptions {
		if spec.key == "cookie" {
			continue
		}
		value, err := parseOption(spec, strings.TrimSpace(p.options[spec.key]))
		if err != nil {
			return nil, err
		}
		if value != nil {
			options[spec.key] = value
		}
	}
	if cookie := strings.TrimSpace(p.options["cookie"]); cookie != "" {
		if strings.ContainsAny(cookie, "\r\n") {
			return nil, fmt.Errorf("Cookie must be a single header value")
		}
		headers := setting[[]string](options, "headers")
		options["headers"] = append(headers, "Cookie: "+cookie)
	}
	return options, nil
}

func sourceLines(input string) []string {
	out := make([]string, 0)
	for line := range strings.SplitSeq(input, "\n") {
		if text := strings.TrimSpace(line); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func (a *desktop) submitTransfer() {
	revision := a.composeRevision
	sources := sourceLines(a.compose.source)
	options, err := a.compose.payload()
	if err != nil {
		a.result("", err)
		return
	}
	known := make(map[string]bool, len(a.state.Tasks)+len(sources))
	for _, t := range a.state.Tasks {
		known[t.Source] = true
	}
	duplicate := false
	for _, source := range sources {
		if !validSource(source) {
			a.result("", fmt.Errorf("%s: %s", a.t("Invalid URL or torrent path", "链接或种子路径无效"), source))
			return
		}
		duplicate = duplicate || known[source]
		known[source] = true
	}
	submit := func() {
		call[[]outcome](a, "add", object{"sources": sources, "options": options}, func(values []outcome, err error) {
			if err == nil && a.composer && revision == a.composeRevision {
				var remaining []string
				for _, result := range values {
					if result.Error != "" {
						remaining = append(remaining, result.Key)
					}
				}
				a.compose.source = strings.Join(remaining, "\n")
				if len(remaining) == 0 {
					a.composer = false
					a.navigate("queue")
				}
			}
			if err == nil {
				err = batchError(values)
			}
			a.result(a.t("Added to the queue", "已加入队列"), err)
		})
	}
	if duplicate {
		a.confirm(a.t("Some sources already appear in your queue. Add them again?", "部分来源已在队列中。仍要添加吗？"), submit)
	} else {
		submit()
	}
}

func (a *desktop) pickTorrents() {
	window := a.window
	title := a.t("Choose a torrent or Metalink file", "选择种子或 Metalink 文件")
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window, Title: title, Multiple: true,
			Filters: []mygo.FileFilter{{Name: "Torrent or Metalink", Extensions: []string{"torrent", "metalink", "meta4"}}},
		})
		window.Update(func() {
			if err != nil {
				a.result("", err)
			} else if len(files) > 0 {
				a.openSources(strings.Join(files, "\n"))
			}
		})
	}()
}

func (a *desktop) pickDirectory(values map[string]string, key string) {
	window := a.window
	title := a.t("Choose save directory", "选择保存目录")
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title, Directory: true})
		window.Update(func() {
			if err != nil {
				a.result("", err)
			} else if len(files) > 0 {
				values[key] = files[0]
			}
		})
	}()
}

func (a *desktop) presets() []preset {
	var list []preset
	_ = json.Unmarshal([]byte(setting[string](a.settings, "task_option_presets")), &list)
	return list
}

func presetKind(input string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(input), "\n")
	if strings.HasPrefix(line, "magnet:") {
		return "magnet"
	}
	if !strings.Contains(line, "://") && strings.EqualFold(".torrent", filepath.Ext(line)) {
		return "torrent"
	}
	return "http"
}

func (a *desktop) presetControls(c *ui.Context) {
	p := &a.compose
	list := a.presets()
	kind := presetKind(p.source)
	options := []choice{{"", a.t("Choose preset", "选择预设")}}
	label := p.preset
	for _, match := range list {
		if match.Kind != kind {
			continue
		}
		options = append(options, choice{match.Name, match.Name})
	}
	ui.Row(c).Gap(8).Wrap().Children(func() {
		choose(c, a.t("Saved presets", "已保存的预设"), &label, options).Width(137)
		if label != p.preset {
			p.preset = label
		}
		ui.TextInput(c, &p.preset).Width(124).Label(a.t("Preset name", "预设名称")).Placeholder(a.t("Preset name", "预设名称"))
		selected := slices.IndexFunc(list, func(item preset) bool { return item.Kind == kind && item.Name == p.preset })
		if ui.Button(c, a.t("Apply", "应用")).Disabled(selected < 0).Clicked() {
			clear(p.options)
			for key, entry := range list[selected].Options {
				if key == "headers" {
					if raw, ok := entry.([]any); ok {
						var lines []string
						for _, v := range raw {
							lines = append(lines, fmt.Sprint(v))
						}
						p.options[key] = strings.Join(lines, "\n")
					}
				} else if entry != nil {
					p.options[key] = fmt.Sprint(entry)
				}
			}
		}
		if ui.Button(c, a.t("Save preset", "保存预设")).Disabled(a.busy || !a.ready || strings.TrimSpace(p.preset) == "").Clicked() {
			data, err := p.payload()
			if err != nil {
				a.result("", err)
				return
			}
			name := strings.TrimSpace(p.preset)
			list = slices.DeleteFunc(list, func(x preset) bool { return x.Name == name && x.Kind == kind })
			a.savePresets(append(list, preset{name, kind, data}))
		}
		if ui.Button(c, a.t("Import presets", "导入预设")).Disabled(a.busy || !a.ready).Clicked() {
			a.importPresets()
		}
		if ui.Button(c, a.t("Export presets", "导出预设")).Clicked() {
			a.saveText("flamingo-presets.json", setting[string](a.settings, "task_option_presets"))
		}
	})
}

func (a *desktop) savePresets(list []preset) {
	data, err := json.Marshal(list)
	if err != nil {
		a.result("", err)
		return
	}
	a.configure(object{"task_option_presets": string(data)})
}

func (a *desktop) importPresets() {
	a.openJSON(a.t("Import transfer presets", "导入传输预设"), func(data []byte) {
		var list []preset
		if err := json.Unmarshal(data, &list); err != nil {
			a.result("", err)
			return
		}
		for _, p := range list {
			if strings.TrimSpace(p.Name) == "" || !slices.Contains([]string{"http", "magnet", "torrent"}, p.Kind) || p.Options == nil {
				a.result("", fmt.Errorf("invalid preset: %s", p.Name))
				return
			}
		}
		current := a.presets()
		for _, p := range list {
			current = slices.DeleteFunc(current, func(x preset) bool { return x.Name == p.Name && x.Kind == p.Kind })
			current = append(current, p)
		}
		a.savePresets(current)
	})
}

func (a *desktop) openJSON(title string, accept func([]byte)) {
	window := a.window
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window, Title: title, Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		})
		var data []byte
		if err == nil && len(paths) > 0 {
			data, err = readInputFile(paths[0], 32<<20)
		}
		window.Update(func() {
			if err != nil {
				a.result("", err)
			} else if data != nil {
				accept(data)
			}
		})
	}()
}

func (a *desktop) saveText(defaultName, text string) {
	window := a.window
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, DefaultPath: defaultName})
		if path == "" && err == nil {
			return
		}
		if err == nil {
			err = os.WriteFile(path, []byte(text), 0600)
		}
		window.Update(func() { a.result(path, err) })
	}()
}
