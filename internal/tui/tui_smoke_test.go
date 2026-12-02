package tui

import (
	"errors"
	"image/color"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AletheiaResearch/mnemosyne/internal/config"
	"github.com/AletheiaResearch/mnemosyne/internal/tui/common"
)

// TestSmokeViewsDoNotPanic walks each screen once and exercises its View at a
// representative terminal size. It's a coarse guard against layout regressions
// — e.g. Width<=0 panics in lipgloss, nil pointers on unloaded command state.
func TestSmokeViewsDoNotPanic(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"

	screens := []screenKey{
		screenSurvey,
		screenConfigure,
		screenExtract,
		screenAttest,
		screenPublish,
		screenRunlog,
		screenTransform,
		screenValidate,
	}
	for _, key := range screens {
		t.Run(string(key), func(t *testing.T) {
			m := newScreen(key, configPath)
			if m == nil {
				t.Fatalf("newScreen returned nil")
			}
			if sz, ok := m.(sizeAware); ok {
				sz.SetSize(100, 30)
			}
			_ = m.Init()
			updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			if view := strings.TrimSpace(updated.View()); view == "" {
				t.Fatalf("empty view for %s", key)
			}
		})
	}
}

func TestSmokeAppInitialView(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"
	app := NewApp(configPath)
	updated, _ := app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	v := updated.View()
	if !v.AltScreen {
		t.Fatalf("expected View.AltScreen to be true")
	}
	if v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected View.MouseMode to be MouseModeCellMotion, got %v", v.MouseMode)
	}
	if !strings.Contains(v.Content, "MNEMOSYNE") {
		t.Fatalf("expected brand in header, got: %s", v.Content)
	}
	if !strings.Contains(v.Content, "Survey") {
		t.Fatalf("expected first menu item in body, got: %s", v.Content)
	}
}

// TestFormScreenErrorPanelPrefersOutput ensures the Error panel surfaces the
// captured stdout/stderr of the failed subcommand, falling back to the bare
// exit-status string only when the child produced no output. Without this,
// validator messages from commands like `attest` would be replaced by the
// useless `exit status 1`.
func TestFormScreenErrorPanelPrefersOutput(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"

	newForm := func(t *testing.T) *formScreen {
		t.Helper()
		base := newScreen(screenAttest, configPath)
		form, ok := base.(*formScreen)
		if !ok {
			t.Fatalf("expected *formScreen, got %T", base)
		}
		form.SetSize(120, 30)
		return form
	}

	deliver := func(form *formScreen, output string, err error) string {
		updated, _ := form.Update(commandResultMsg{output: output, err: err})
		return updated.View()
	}

	t.Run("captured output wins over exit status", func(t *testing.T) {
		view := deliver(newForm(t), "identity attestation must include every word", errors.New("exit status 1"))
		if !strings.Contains(view, "identity attestation must include every word") {
			t.Fatalf("expected captured output in view, got: %s", view)
		}
		if strings.Contains(view, "exit status 1") {
			t.Fatalf("exit status string should be hidden when output is present, got: %s", view)
		}
	})

	t.Run("falls back to exit status when output empty", func(t *testing.T) {
		view := deliver(newForm(t), "   ", errors.New("exit status 1"))
		if !strings.Contains(view, "exit status 1") {
			t.Fatalf("expected fallback to exit-status string, got: %s", view)
		}
	})
}

func TestExtractFormBuildArgs(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"
	cfg := config.Default()
	cfg.OriginScope = "claude"
	cfg.IsolateExport = true
	cfg.AttachImages = true
	if err := config.Save(configPath, cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	form := newScreen(screenExtract, configPath).(*formScreen)
	got := form.buildArgs(form)
	want := []string{
		"extract",
		"--scope", "claude",
		"--isolate=true",
		"--attach-images=true",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("defaults mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	// Toggling Isolate Export and Attach Images off emits explicit =false so
	// persisted config defaults are overridden, and enabling Verify Secrets
	// appends --verify-secrets.
	form.fields[4].enabled = false
	form.fields[5].enabled = false
	form.fields[6].enabled = true
	got = form.buildArgs(form)
	want = []string{
		"extract",
		"--scope", "claude",
		"--isolate=false",
		"--attach-images=false",
		"--verify-secrets",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("toggled mismatch:\ngot:  %v\nwant: %v", got, want)
	}
}

func TestPublishFormBuildArgs(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"
	cfg := config.Default()
	cfg.DestinationRepo = "octocat/mnemosyne-traces"
	cfg.IsolateExport = true
	if err := config.Save(configPath, cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	form := newScreen(screenPublish, configPath).(*formScreen)
	got := form.buildArgs(form)
	want := []string{
		"publish",
		"--repo", "octocat/mnemosyne-traces",
		"--isolate=true",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("defaults mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	form.fields[2].enabled = false
	got = form.buildArgs(form)
	want = []string{
		"publish",
		"--repo", "octocat/mnemosyne-traces",
		"--isolate=false",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("toggled off mismatch:\ngot:  %v\nwant: %v", got, want)
	}
}

func TestTransformFormBuildArgs(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"
	form := newScreen(screenTransform, configPath).(*formScreen)
	form.fields[0].text.SetValue("in.jsonl")
	form.fields[1].text.SetValue("out.jsonl")
	form.fields[3].text.SetValue("hermes")
	form.fields[8].text.SetValue("tools.json")
	form.fields[9].enabled = true

	got := form.buildArgs(form)
	want := []string{
		"transform",
		"--input", "in.jsonl",
		"--output", "out.jsonl",
		"--format", "canonical",
		"--template-name", "hermes",
		"--bos-token", "",
		"--eos-token", "",
		"--add-generation-prompt=false",
		"--tools-file", "tools.json",
		"--no-tools",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("transform args mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	if !strings.Contains(form.fields[3].placeholder, "hermes") || !strings.Contains(form.fields[3].placeholder, "deepseekr1") {
		t.Fatalf("expected updated template placeholder, got %q", form.fields[3].placeholder)
	}

	cfgForm := newScreen(screenConfigure, configPath).(*formScreen)
	if !strings.Contains(cfgForm.fields[6].placeholder, "hermes") || !strings.Contains(cfgForm.fields[6].placeholder, "deepseekr1") {
		t.Fatalf("expected updated configure template placeholder, got %q", cfgForm.fields[6].placeholder)
	}
}

func TestFormBoolToggleWithSpaceKeyPress(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"
	form := newScreen(screenExtract, configPath).(*formScreen)
	form.Init()

	// Move focus to field 4 (Isolate Export, initially false).
	for form.focus != 4 {
		form.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if form.fields[4].enabled {
		t.Fatalf("expected Isolate Export initially false")
	}

	// Spacebar in Bubble Tea v2 produces Code: tea.KeySpace, Text: " " (String() == "space").
	form.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !form.fields[4].enabled {
		t.Fatalf("expected space key press to toggle bool field on")
	}

	form.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if form.fields[4].enabled {
		t.Fatalf("expected second space key press to toggle bool field off")
	}
}

func TestAppBackgroundColorMsgSwitchesTheme(t *testing.T) {
	t.Cleanup(func() { common.SetTheme(true) })

	configPath := t.TempDir() + "/settings.json"
	app := NewApp(configPath)
	app, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// Enter a form screen so RefreshTheme is exercised on an active screen too.
	app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Switch to light background.
	app, _ = app.Update(tea.BackgroundColorMsg{Color: color.White})
	if common.IsDarkTheme() {
		t.Fatalf("expected light theme after white BackgroundColorMsg")
	}
	lightText := common.ColorText
	lightView := app.View().Content

	// Switch back to dark background.
	app, _ = app.Update(tea.BackgroundColorMsg{Color: color.Black})
	if !common.IsDarkTheme() {
		t.Fatalf("expected dark theme after black BackgroundColorMsg")
	}
	darkText := common.ColorText
	darkView := app.View().Content

	if lightText == darkText {
		t.Fatalf("expected adaptive ColorText to differ between light and dark themes")
	}
	if lightView == "" || darkView == "" {
		t.Fatalf("expected non-empty rendered views for both themes")
	}
}

func TestFormScreenShortTerminalScrollsFocusedFields(t *testing.T) {
	openScreen := func(t *testing.T, configPath string, width, height int, target screenKey) tea.Model {
		t.Helper()
		app := NewApp(configPath)
		app, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})
		m := app.(*model)
		for steps := 0; m.menu.Selected() != string(target); steps++ {
			if steps > len(m.menu.items) {
				t.Fatalf("menu item %q not found", target)
			}
			app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			m = app.(*model)
		}
		app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.screen != target {
			t.Fatalf("expected active screen %q, got %q", target, m.screen)
		}
		return app
	}

	t.Run("Transform on 80x18 shows focused bottom fields", func(t *testing.T) {
		configPath := t.TempDir() + "/settings.json"
		app := openScreen(t, configPath, 80, 18, screenTransform)
		form := app.(*model).active.(*formScreen)

		initial := app.View().Content
		if !strings.Contains(initial, "Input Path") {
			t.Fatalf("expected first field Input Path in initial 80x18 view:\n%s", initial)
		}
		if !strings.Contains(initial, "↓") {
			t.Fatalf("expected downward scroll indicator in initial 80x18 Transform view:\n%s", initial)
		}

		// Step through every field with tab/down and verify the focused label is visible.
		for i := 1; i < len(form.fields); i++ {
			key := tea.KeyPressMsg{Code: tea.KeyTab}
			if i%2 == 0 {
				key = tea.KeyPressMsg{Code: tea.KeyDown}
			}
			app, _ = app.Update(key)
			view := app.View().Content
			wantLabel := form.fields[form.focus].label
			if !strings.Contains(view, wantLabel) {
				t.Fatalf("field %d (%q) not visible in 80x18 composed view:\n%s", form.focus, wantLabel, view)
			}
		}

		// Specifically confirm Tools File (8) and Skip Tools (9), the top scroll
		// indicator, and that the Inputs panel bottom border is not clipped.
		lastView := app.View().Content
		if form.fields[form.focus].label != "Skip Tools" {
			t.Fatalf("expected focus on Skip Tools, got %q", form.fields[form.focus].label)
		}
		for _, want := range []string{"Tools File", "Skip Tools", "↑", "╰"} {
			if !strings.Contains(lastView, want) {
				t.Fatalf("expected %q in scrolled 80x18 Transform view:\n%s", want, lastView)
			}
		}

		// Navigate back up one field at a time and confirm every focused field is visible.
		for form.focus != 0 {
			app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			view := app.View().Content
			wantLabel := form.fields[form.focus].label
			if !strings.Contains(view, wantLabel) {
				t.Fatalf("field %d (%q) not visible while scrolling up:\n%s", form.focus, wantLabel, view)
			}
		}
		topView := app.View().Content
		if !strings.Contains(topView, "Input Path") || !strings.Contains(topView, "╰") {
			t.Fatalf("expected Input Path and unclipped panel border after scrolling back up:\n%s", topView)
		}
	})

	t.Run("Extract on 80x18 shows Verify Secrets", func(t *testing.T) {
		configPath := t.TempDir() + "/settings.json"
		app := openScreen(t, configPath, 80, 18, screenExtract)
		form := app.(*model).active.(*formScreen)

		for i := 1; i < len(form.fields); i++ {
			app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			view := app.View().Content
			wantLabel := form.fields[form.focus].label
			if !strings.Contains(view, wantLabel) {
				t.Fatalf("field %d (%q) not visible in 80x18 Extract view:\n%s", form.focus, wantLabel, view)
			}
		}
		if form.fields[form.focus].label != "Verify Secrets" {
			t.Fatalf("expected focus on Verify Secrets, got %q", form.fields[form.focus].label)
		}
		if view := app.View().Content; !strings.Contains(view, "Verify Secrets") || !strings.Contains(view, "╰") {
			t.Fatalf("expected Verify Secrets and unclipped panel border in 80x18 Extract view:\n%s", view)
		}
	})

	t.Run("Extract on 80x15 scrolls to Verify Secrets", func(t *testing.T) {
		configPath := t.TempDir() + "/settings.json"
		app := openScreen(t, configPath, 80, 15, screenExtract)
		form := app.(*model).active.(*formScreen)

		for form.fields[form.focus].label != "Verify Secrets" {
			app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		}
		view := app.View().Content
		if !strings.Contains(view, "Verify Secrets") || !strings.Contains(view, "↑") || !strings.Contains(view, "╰") {
			t.Fatalf("expected Verify Secrets, scroll indicator, and bottom border in 80x15 Extract view:\n%s", view)
		}
	})

	t.Run("Transform on tiny 80x13 keeps focused field visible", func(t *testing.T) {
		configPath := t.TempDir() + "/settings.json"
		app := openScreen(t, configPath, 80, 13, screenTransform)

		if view := app.View().Content; !strings.Contains(view, "Input Path") || !strings.Contains(view, "↓") {
			t.Fatalf("expected Input Path and downward indicator on 80x13:\n%s", view)
		}
		// Wrap directly to the last field via Shift+Tab.
		app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if view := app.View().Content; !strings.Contains(view, "Skip Tools") || !strings.Contains(view, "↑") {
			t.Fatalf("expected Skip Tools and upward indicator on 80x13:\n%s", view)
		}
	})

	t.Run("uninitialized height renders all fields without clipping", func(t *testing.T) {
		configPath := t.TempDir() + "/settings.json"
		form := newScreen(screenTransform, configPath).(*formScreen)
		form.Init()
		view := form.View()
		for _, f := range form.fields {
			if !strings.Contains(view, f.label) {
				t.Fatalf("expected field %q when height == 0, got:\n%s", f.label, view)
			}
		}
		if strings.Contains(view, "↑") || strings.Contains(view, "↓") {
			t.Fatalf("unexpected scroll indicator when height == 0:\n%s", view)
		}
	})

	t.Run("80x18 with status and output keeps focused field visible", func(t *testing.T) {
		configPath := t.TempDir() + "/settings.json"
		app := openScreen(t, configPath, 80, 18, screenTransform)
		form := app.(*model).active.(*formScreen)
		form.lastArgs = []string{"transform", "--input", "in.jsonl"}
		app, _ = app.Update(commandResultMsg{output: "done"})

		for form.fields[form.focus].label != "Skip Tools" {
			app, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		}
		if view := app.View().Content; !strings.Contains(view, "Skip Tools") {
			t.Fatalf("expected focused field Skip Tools visible with status+output on 80x18:\n%s", view)
		}
	})
}

func TestFormScreenShiftWheelHorizontalScroll(t *testing.T) {
	configPath := t.TempDir() + "/settings.json"
	form := newScreen(screenTransform, configPath).(*formScreen)
	form.SetSize(80, 24)
	form.Init()

	longLine := strings.Repeat("a", 200)
	updated, _ := form.Update(commandResultMsg{output: longLine})
	form = updated.(*formScreen)
	if !form.outputReady {
		t.Fatalf("expected output viewport to be ready")
	}
	if !form.outputVP.AtTop() || !form.outputVP.AtBottom() {
		t.Fatalf("expected single-line output to be both AtTop and AtBottom")
	}
	if got := form.outputVP.XOffset(); got != 0 {
		t.Fatalf("expected initial XOffset 0, got %d", got)
	}

	updated, _ = form.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, Mod: tea.ModShift})
	form = updated.(*formScreen)
	if got := form.outputVP.XOffset(); got <= 0 {
		t.Fatalf("expected Shift+MouseWheelDown to scroll right (XOffset > 0), got %d", got)
	}

	updated, _ = form.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp, Mod: tea.ModShift})
	form = updated.(*formScreen)
	if got := form.outputVP.XOffset(); got != 0 {
		t.Fatalf("expected Shift+MouseWheelUp to scroll back left to XOffset 0, got %d", got)
	}
}
