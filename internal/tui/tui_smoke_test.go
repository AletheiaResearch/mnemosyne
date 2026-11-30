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
