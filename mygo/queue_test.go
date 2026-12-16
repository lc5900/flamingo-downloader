package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func exampleDesktop() *desktop {
	now := time.Now().Unix()
	return &desktop{
		page: "queue", ready: true, prefs: preferences{Locale: "en-US"},
		settings: object{"first_run_done": true},
		state: snapshot{Tasks: []task{
			{ID: "1", Name: "Media kit.zip", Status: "active", Kind: "http", Source: "https://example.com/media.zip", Total: 50 << 20, Done: 16 << 20, Speed: 3 << 20, Updated: now},
			{ID: "2", Name: "Design reference.pdf", Status: "queued", Kind: "http", Source: "https://example.com/reference.pdf", Updated: now - 1},
			{ID: "3", Name: "Workshop archive.zip", Status: "completed", Kind: "http", Total: 24 << 20, Updated: now - 2},
		}},
		queue: queuePane{selected: -1},
	}
}

func TestNativeWorkspaceNavigation(t *testing.T) {
	app := exampleDesktop()
	view := ui.NewTester(app.view, 1240, 790)
	if !view.HasText("Media kit.zip") || view.HasText("Workshop archive.zip") {
		t.Fatalf("unexpected queue: %q", view.Texts())
	}
	if err := view.Click("Queued  1"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if app.queue.status != "queued" || !view.HasText("Design reference.pdf") || view.HasText("Media kit.zip") {
		t.Fatalf("status filter %q was not applied: %q", app.queue.status, view.Texts())
	}
	if err := view.Click("History"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("Workshop archive.zip") {
		t.Fatalf("history was not shown: %q", view.Texts())
	}
	if err := view.Click("New Download"); err != nil {
		t.Fatal(err)
	}
	if !app.composer || app.page != "history" || !view.HasText("Transfer sources") {
		t.Fatalf("composer did not open: %q", view.Texts())
	}
	opening := view.Image().At(330, 126)
	view.Advance(200 * time.Millisecond)
	if settled := view.Image().At(330, 126); opening == settled {
		t.Fatal("the dialog did not animate into view")
	}
	if err := view.Click("Transfer sources"); err != nil {
		t.Fatal(err)
	}
	view.Type("https://example.com/release.zip")
	if app.compose.source != "https://example.com/release.zip" {
		t.Errorf("source editor wrote %q", app.compose.source)
	}
	view.Key(0, ui.KeyEscape)
	if app.composer || app.page != "history" || !view.HasText("Workshop archive.zip") {
		t.Fatalf("dismissing the dialog did not return to history: %q", view.Texts())
	}
}

func TestNativeOptionsRetainEditsAndLanguage(t *testing.T) {
	app := exampleDesktop()
	app.composer, app.prefs.Locale = true, "zh-CN"
	view := ui.NewTester(app.view, 930, 650)
	view.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true, HighContrast: true, TextScale: 1.15})
	if !view.HasText("新建下载") {
		t.Fatalf("Chinese composer did not render: %q", view.Texts())
	}
	if err := view.Click("分类"); err != nil {
		t.Fatal(err)
	}
	view.Type("Design")
	view.Frame()
	if app.compose.options["category"] != "Design" {
		t.Errorf("category field did not retain text: %#v", app.compose.options)
	}
}

func TestDownloadCompletionDialog(t *testing.T) {
	app := exampleDesktop()
	view := ui.NewTester(app.view, 1240, 790)
	app.receive(app.state)
	view.Frame()
	if view.HasText("Download complete") {
		t.Fatal("a historical download opened the completion dialog")
	}
	first := task{ID: "fast", Name: "Finished instantly.zip", Status: "completed", Directory: "Downloads"}
	second := task{ID: "second", Name: "Second download.zip", Status: "completed", Directory: "Downloads"}
	if err := view.Click("New Download"); err != nil {
		t.Fatal(err)
	}
	state := snapshot{Tasks: []task{first, second}, Completions: []task{first, second}}
	app.receive(state)
	view.Frame()
	if view.HasText("Download complete") {
		t.Fatal("the completion dialog interrupted the download composer")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	for _, label := range []string{"Download complete", first.Name, "Open file", "Open folder"} {
		if !view.HasText(label) {
			t.Fatalf("completion dialog is missing %q: %q", label, view.Texts())
		}
	}
	if err := view.Click("Close"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if len(app.completions) != 1 || !view.HasText(second.Name) {
		t.Fatalf("the next completion was not shown: %q", view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if view.HasText("Download complete") || len(app.completions) != 0 {
		t.Fatal("the completion dialog did not dismiss")
	}
	app.settings["show_completion_dialog"] = false
	app.receive(state)
	view.Frame()
	if view.HasText("Download complete") || len(app.completions) != 0 {
		t.Fatal("the completion dialog opened after being turned off")
	}
}

func TestNativeWorkspacePreview(t *testing.T) {
	path := os.Getenv("FLAMINGO_NATIVE_PREVIEW")
	if path == "" {
		t.Skip("preview path not requested")
	}
	for _, name := range []string{"queue", "new-download"} {
		app := exampleDesktop()
		now := time.Now().Unix()
		app.state.Tasks = append(app.state.Tasks,
			task{ID: "4", Name: "Workshop recording.mp4", Status: "active", Kind: "http", Category: "Video", Total: 235 << 20, Done: 154 << 20, Speed: 9 << 20, Updated: now - 5},
			task{ID: "5", Name: "Typeface samples.zip", Status: "paused", Kind: "http", Category: "Archive", Total: 23 << 20, Done: 12 << 20, Updated: now - 6},
			task{ID: "6", Name: "Image references.tar", Status: "error", Kind: "http", Category: "Images", Total: 37 << 20, Done: 8 << 20, Error: "Source disconnected", Updated: now - 7},
		)
		capture := ui.NewTesterWith(app.view, 1240, 790, ui.TesterOptions{Dark: name == "new-download"})
		if name == "new-download" {
			if err := capture.Click("New Download"); err != nil {
				t.Fatal(err)
			}
			capture.Advance(250 * time.Millisecond)
			capture.Type("https://example.com/workshop-recording.mp4")
		}
		renderPreview(t, path, name, capture)
	}
}

func renderPreview(t *testing.T, path, name string, view *ui.Tester) {
	t.Helper()
	file, err := os.Create(filepath.Join(path, "mygo-"+name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}
