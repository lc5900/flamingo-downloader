package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type discoveryPane struct {
	source, query, kind, domain, size string
	rows                              []candidate
	duplicates                        int
	review                            bool
	selected                          int
	chosen                            ui.Selection[string]
	list                              ui.ListState
	sort                              ui.SortOrder
}

func (a *desktop) discover(source string, scan, review bool) {
	call[discovery](a, "discover", object{"text": source, "scan": scan}, func(data discovery, err error) {
		if err != nil {
			a.result("", err)
			return
		}
		p := &a.discovery
		*p = discoveryPane{source: source, rows: data.Candidates, duplicates: data.Duplicates, review: review, selected: -1}
		if review {
			a.composer = false
		}
		a.navigate("discover")
		a.result(a.t("Resource review ready", "资源已就绪"), nil)
	})
}

func (p *discoveryPane) visible() []candidate {
	query := strings.ToLower(strings.TrimSpace(p.query))
	var list []candidate
	for _, row := range p.rows {
		if p.kind != "" && row.Kind != p.kind || p.domain != "" && domainOf(row.URL) != p.domain {
			continue
		}
		size := "unknown"
		switch {
		case row.Length >= 1<<30:
			size = "large"
		case row.Length >= 100<<20:
			size = "medium"
		case row.Length > 0:
			size = "small"
		}
		if p.size != "" && p.size != size {
			continue
		}
		if strings.Contains(strings.ToLower(row.Name+" "+row.URL+" "+row.Final+" "+row.Content), query) {
			list = append(list, row)
		}
	}
	if p.sort.Column != "" {
		slices.SortStableFunc(list, func(a, b candidate) int {
			var result int
			switch p.sort.Column {
			case "size":
				result = cmp.Compare(a.Length, b.Length)
			case "score":
				result = cmp.Compare(a.Score, b.Score)
			default:
				result = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
			}
			if p.sort.Descending {
				return -result
			}
			return result
		})
	}
	return list
}

func (a *desktop) discoveryView(c *ui.Context) {
	p := &a.discovery
	heading(c, a.t("Media Discovery", "媒体发现"))
	surface(c).Padding(15).Gap(10).Children(func() {
		ui.Text(c, a.t("Page or pasted text", "网页或粘贴文本")).FontWeight(650)
		ui.TextArea(c, &p.source).Height(68).Label(a.t("Page or pasted text", "网页或粘贴文本")).Placeholder("https://example.com/media")
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			disabled := a.busy || !a.ready || strings.TrimSpace(p.source) == ""
			if ui.PrimaryButton(c, a.t("Scan page", "扫描网页")).Disabled(disabled).Clicked() {
				a.discover(p.source, true, p.review)
			}
			if ui.Button(c, a.t("Extract links", "提取链接")).Disabled(disabled).Clicked() {
				a.discover(p.source, false, p.review)
			}
			if p.duplicates > 0 {
				ui.Badge(c, fmt.Sprintf("%s %d", a.t("Duplicates", "重复项"), p.duplicates))
			}
		})
	})
	if len(p.rows) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, a.t("Scan a page or paste text to find downloadable links.", "扫描网页或粘贴文本以查找下载链接。")).
				TextColor(c.Theme().TextMuted)
		})
		return
	}
	a.discoveryFilters(c)
	rows := p.visible()
	p.list.Selected, p.list.Selection, p.list.Sort = &p.selected, &p.chosen, &p.sort
	p.list.Key = func(i int) any { return rows[i].URL }
	cols := []ui.TableColumn{
		{ID: "name", Title: a.t("Resource", "资源"), Sortable: true},
		{ID: "kind", Title: a.t("Type", "类型"), Width: 85},
		{ID: "size", Title: a.t("Size", "大小"), Width: 104, Sortable: true},
		{ID: "score", Title: a.t("Score", "评分"), Width: 78, Sortable: true},
	}
	ui.Table(c, &p.list, cols, len(rows), func(i, j int) {
		row := rows[i]
		switch j {
		case 0:
			name := row.Name
			if name == "" {
				name = row.URL
			}
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, name).SingleLine().Bold()
				ui.Text(c, row.URL).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().Tooltip(row.URL)
			})
		case 1:
			ui.Text(c, strings.ToUpper(row.Kind)).SingleLine()
		case 2:
			if row.Length > 0 {
				ui.Text(c, bytesText(row.Length))
			} else {
				ui.Text(c, "—").Tooltip(row.Content)
			}
		case 3:
			ui.Text(c, fmt.Sprint(row.Score)).Tooltip(fmt.Sprintf("%s: %d", a.t("Duplicates", "重复项"), row.Duplicates))
		}
	}).Grow(1)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		for _, action := range []choice{{"all", a.t("Select visible", "选择可见项")}, {"none", a.t("Clear selection", "取消选择")}, {"invert", a.t("Invert", "反选")}} {
			if ui.Button(c.Key(action.value), action.label).Clicked() {
				switch action.value {
				case "all":
					for _, r := range rows {
						p.chosen.Add(r.URL)
					}
				case "none":
					p.chosen.Clear()
				case "invert":
					for _, r := range rows {
						if p.chosen.Has(r.URL) {
							p.chosen.Remove(r.URL)
						} else {
							p.chosen.Add(r.URL)
						}
					}
				}
			}
		}
		if p.selected >= 0 && p.selected < len(rows) {
			row := rows[p.selected]
			if ui.Button(c, a.t("Open source", "打开来源")).Clicked() {
				mygo.Shell.OpenExternal(row.URL)
			}
		}
		ui.Spacer(c).Grow(1)
		if ui.PrimaryButton(c, fmt.Sprintf("%s (%d)", a.t("Prepare selection", "准备所选任务"), p.chosen.Len())).Disabled(p.chosen.Len() == 0).Clicked() {
			var sources []string
			for _, row := range p.rows {
				if p.chosen.Has(row.URL) {
					sources = append(sources, row.URL)
				}
			}
			if p.review {
				a.compose.source = strings.Join(sources, "\n")
				a.composer = true
			} else {
				a.openSources(strings.Join(sources, "\n"))
			}
		}
	})
}

func (a *desktop) discoveryFilters(c *ui.Context) {
	p := &a.discovery
	kinds, domains := map[string]bool{}, map[string]bool{}
	for _, row := range p.rows {
		if row.Kind != "" {
			kinds[row.Kind] = true
		}
		if domain := domainOf(row.URL); domain != "" {
			domains[domain] = true
		}
	}
	typeChoices := []choice{{"", a.t("All types", "所有类型")}}
	for _, kind := range slices.Sorted(maps.Keys(kinds)) {
		typeChoices = append(typeChoices, choice{kind, strings.ToUpper(kind)})
	}
	domainChoices := []choice{{"", a.t("All hosts", "所有主机")}}
	for _, domain := range slices.Sorted(maps.Keys(domains)) {
		domainChoices = append(domainChoices, choice{domain, domain})
	}
	ui.Row(c).Gap(8).Children(func() {
		ui.SearchField(c, &p.query).Label(a.t("Filter resources", "筛选资源")).Placeholder(a.t("Filter resources", "筛选资源")).Grow(1)
		choose(c, a.t("Type", "类型"), &p.kind, typeChoices).Width(105)
		choose(c, a.t("Domain", "域名"), &p.domain, domainChoices).Width(145)
		choose(c, a.t("Size", "大小"), &p.size, []choice{
			{"", a.t("Any size", "任意大小")}, {"small", "< 100 MiB"}, {"medium", "100 MiB–1 GiB"},
			{"large", "≥ 1 GiB"}, {"unknown", a.t("Unknown size", "大小未知")},
		}).Width(126)
	})
}
