package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

var (
	iconAdd      = lineIcon("M12 5v14 M5 12h14")
	iconDownload = lineIcon("M12 3v12 m-4-4 4 4 4-4 M4 15v5h16v-5")
	iconHistory  = lineIcon("M4 7h16v13H4z M3 4h18v3H3z M9 11h6")
	iconDiscover = lineIcon("M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z M15.5 8.5l-2 5-5 2 2-5z")
	iconRules    = lineIcon("M12 3l7 3v5c0 5-3 8-7 10-4-2-7-5-7-10V6z M9 12l2 2 4-4")
	iconSettings = lineIcon("M5 4v16 m7-16v16 m7-16v16 M3 9h4 m3 6h4 m3-7h4")
	iconConsole  = lineIcon("M3 5h18v14H3z M7 9l3 3-3 3 m6 0h4")
	iconRefresh  = lineIcon("M20 11a8 8 0 1 0-2 6 M20 5v6h-6")
	iconMore     = lineIcon("M5 12h.2 M12 12h.2 M19 12h.2")
	iconFolder   = lineIcon("M3 19V5h6l2 3h10v11z")
	iconFile     = lineIcon("M6 3h8l4 4v14H6z M14 3v5h4 M9 13h6 m-6 4h6")
	iconClock    = lineIcon("M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z M12 7v5l3 2")
	iconPause    = lineIcon("M9 5v14 m6-14v14")
	iconPlay     = lineIcon("M8 5l11 7-11 7z")
	iconWarning  = lineIcon("M12 4l9 16H3z M12 9v4 m0 3v.2")
	iconCheck    = lineIcon("M5 12l4 4L19 6")
)

func lineIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" d="` + path + `"/></svg>`))
}

type workspaceColors struct {
	sidebar, card, selection, hero, heroText, heroDetail ui.Color
	active, queued, paused, failed, completed            ui.Color
}

func appearance(dark bool) workspaceColors {
	if dark {
		return workspaceColors{
			ui.Hex("#211D29"), ui.Hex("#25212C"), ui.Hex("#473042"),
			ui.Hex("#372436"), ui.Hex("#FFF5FA"), ui.Hex("#EBC5D8"),
			ui.Hex("#F1A6C5"), ui.Hex("#9CC5F1"), ui.Hex("#F2C586"), ui.Hex("#FFAAA9"), ui.Hex("#8CD7B6"),
		}
	}
	return workspaceColors{
		ui.Hex("#EFEBF3"), ui.Hex("#FFFFFF"), ui.Hex("#F5E4ED"),
		ui.Hex("#2B2035"), ui.Hex("#FFF5FA"), ui.Hex("#EBC5D8"),
		ui.Hex("#963052"), ui.Hex("#345D87"), ui.Hex("#805216"), ui.Hex("#A1303C"), ui.Hex("#236B4F"),
	}
}

func statusAppearance(c *ui.Context, status string) (*ui.SVG, ui.Color) {
	palette := appearance(c.Theme().Dark)
	switch status {
	case "active":
		return iconDownload, palette.active
	case "queued", "metadata":
		return iconClock, palette.queued
	case "paused":
		return iconPause, palette.paused
	case "error":
		return iconWarning, palette.failed
	case "completed":
		return iconCheck, palette.completed
	default:
		return iconFile, c.Theme().TextMuted
	}
}

func heading(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(30 * textScale(c)).Bold()
}

func textScale(c *ui.Context) float32 {
	return max(1, c.Preferences().TextScale)
}

func surface(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Column(c).Background(appearance(t.Dark).card).Border(1, t.Border).Radius(14)
}

func glyphButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return ui.Button(c, "").Label(label).Tooltip(label).Size(34, 34).Padding(0).Center().
		Children(func() { ui.Icon(c, icon).Size(16, 16) })
}

// A sheet keeps the current workspace visible and uses MyGO's modal focus
// handling. The panel uses a strongly tinted fill to keep its form legible.
func sheet(c *ui.Context, open *bool, label string, width float32, content func()) {
	t, prefs := c.Theme(), c.Preferences()
	w, h := c.Size()
	ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		scrim := ui.RGBA(24, 16, 31, 0.42)
		fill := appearance(t.Dark).card.Alpha(0.95)
		if prefs.ReduceTransparency || prefs.HighContrast {
			scrim = ui.Hex("#211B2A")
			fill = appearance(t.Dark).card
		}
		backdrop.Background(scrim)
		panel.Label(label).Width(min(width, w-48)).MaxHeight(h-40).Padding(22).Gap(14).
			Radius(18).Background(fill).Border(1, t.Border).
			Shadow(0, 14, 42, 0, ui.RGBA(16, 9, 22, 0.30))
		if !prefs.ReduceMotion {
			backdrop.Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Enter: &ui.Motion{}})
			panel.Transition(ui.ElementTransition{
				Duration: 180 * time.Millisecond,
				Enter:    &ui.Motion{Y: 12, Scale: 0.98},
			})
		}
		content()
	})
}
