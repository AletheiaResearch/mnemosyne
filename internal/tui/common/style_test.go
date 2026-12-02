package common

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestSetThemeAndIsDarkTheme(t *testing.T) {
	t.Cleanup(func() { SetTheme(true) })

	if !IsDarkTheme() {
		t.Fatalf("expected default theme to be dark")
	}

	SetTheme(true)
	darkText := ColorText
	darkEmphasis := ColorEmphasis
	darkMuted := ColorMuted
	darkSubtle := ColorSubtle
	darkBorder := ColorBorder
	darkBorderHi := ColorBorderHi

	SetTheme(false)
	if IsDarkTheme() {
		t.Fatalf("expected IsDarkTheme() == false after SetTheme(false)")
	}
	if ColorText == darkText {
		t.Fatalf("expected ColorText to change for light theme")
	}
	if ColorEmphasis == darkEmphasis {
		t.Fatalf("expected ColorEmphasis to change for light theme")
	}
	if ColorMuted == darkMuted {
		t.Fatalf("expected ColorMuted to change for light theme")
	}
	if ColorSubtle == darkSubtle {
		t.Fatalf("expected ColorSubtle to change for light theme")
	}
	if ColorBorder == darkBorder {
		t.Fatalf("expected ColorBorder to change for light theme")
	}
	if ColorBorderHi == darkBorderHi {
		t.Fatalf("expected ColorBorderHi to change for light theme")
	}
	if got := TitleStyle.Render("hello"); !strings.Contains(got, "hello") {
		t.Fatalf("expected TitleStyle to render text, got %q", got)
	}

	SetTheme(true)
	if !IsDarkTheme() {
		t.Fatalf("expected IsDarkTheme() == true after SetTheme(true)")
	}
	if ColorText != darkText || ColorBorder != darkBorder {
		t.Fatalf("expected dark palette colors to be restored")
	}
}

func TestPill(t *testing.T) {
	cases := []struct {
		name  string
		style lipgloss.Style
		text  string
	}{
		{"brand", BrandPillStyle, "MNEMOSYNE"},
		{"accent", AccentPillStyle, "PREPARING"},
		{"success", SuccessPillStyle, "CLEARED"},
		{"warn", WarnPillStyle, "PENDING"},
		{"error", ErrorPillStyle, "FAILED"},
		{"muted", MutedPillStyle, "INITIAL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Pill(tc.style, tc.text)
			if !strings.Contains(got, tc.text) {
				t.Fatalf("expected pill to contain %q, got %q", tc.text, got)
			}
			if lipgloss.Width(got) < len(tc.text)+2 {
				t.Fatalf("expected pill width to include horizontal padding, got %d", lipgloss.Width(got))
			}
		})
	}
}

func TestInnerSize(t *testing.T) {
	cases := []struct {
		name  string
		w, h  int
		wantW int
		wantH int
	}{
		{"normal", 100, 30, 100, 30 - ChromeRows},
		{"exact chrome", 80, ChromeRows, 80, 0},
		{"height below chrome", 80, 2, 80, 0},
		{"negative width", -10, 20, 0, 20 - ChromeRows},
		{"both negative", -1, -5, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotW, gotH := InnerSize(tc.w, tc.h)
			if gotW != tc.wantW || gotH != tc.wantH {
				t.Fatalf("InnerSize(%d, %d) = (%d, %d), want (%d, %d)",
					tc.w, tc.h, gotW, gotH, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestHeader(t *testing.T) {
	if got := Header("MNEMOSYNE", "menu", "v1.0.0", 0); got != "" {
		t.Fatalf("expected empty header for width 0, got %q", got)
	}
	if got := Header("MNEMOSYNE", "menu", "v1.0.0", -5); got != "" {
		t.Fatalf("expected empty header for negative width, got %q", got)
	}

	withCrumb := Header("MNEMOSYNE", "menu › transform", "v1.0.0", 80)
	for _, want := range []string{"MNEMOSYNE", "menu › transform", "v1.0.0", "─"} {
		if !strings.Contains(withCrumb, want) {
			t.Fatalf("expected header with breadcrumb to contain %q, got %q", want, withCrumb)
		}
	}
	if h := lipgloss.Height(withCrumb); h != 2 {
		t.Fatalf("expected header height 2, got %d", h)
	}

	noCrumb := Header("MNEMOSYNE", "", "v1.0.0", 80)
	if !strings.Contains(noCrumb, "MNEMOSYNE") || !strings.Contains(noCrumb, "v1.0.0") {
		t.Fatalf("expected header without breadcrumb to contain brand and trailing, got %q", noCrumb)
	}
	if h := lipgloss.Height(noCrumb); h != 2 {
		t.Fatalf("expected header without breadcrumb height 2, got %d", h)
	}

	narrow := Header("MNEMOSYNE", "menu › transform", "v1.0.0", 10)
	if !strings.Contains(narrow, "MNEMOSYNE") || !strings.Contains(narrow, "v1.0.0") {
		t.Fatalf("expected narrow header to still render content, got %q", narrow)
	}
}

func TestFooter(t *testing.T) {
	if got := Footer("q quit", "v1.0.0", 0); got != "" {
		t.Fatalf("expected empty footer for width 0, got %q", got)
	}
	if got := Footer("q quit", "v1.0.0", -1); got != "" {
		t.Fatalf("expected empty footer for negative width, got %q", got)
	}

	normal := Footer("↑↓ navigate · q quit", "ok", 80)
	for _, want := range []string{"↑↓ navigate · q quit", "ok", "─"} {
		if !strings.Contains(normal, want) {
			t.Fatalf("expected footer to contain %q, got %q", want, normal)
		}
	}
	if h := lipgloss.Height(normal); h != 2 {
		t.Fatalf("expected footer height 2, got %d", h)
	}

	narrow := Footer("↑↓ navigate · enter select · q quit", "running…", 10)
	if !strings.Contains(narrow, "running…") {
		t.Fatalf("expected narrow footer to render status, got %q", narrow)
	}
}

func TestCompose(t *testing.T) {
	header := Header("MNEMOSYNE", "menu", "v1", 60)
	footer := Footer("q quit", "v1", 60)

	t.Run("normal pads and clips body", func(t *testing.T) {
		body := "line-1\nline-2\nline-3"
		out := Compose(header, body, footer, 60, 12)
		if !strings.Contains(out, "MNEMOSYNE") || !strings.Contains(out, "line-1") || !strings.Contains(out, "q quit") {
			t.Fatalf("expected header, body, and footer in composed frame, got:\n%s", out)
		}
		if h := lipgloss.Height(out); h != 12 {
			t.Fatalf("expected composed height 12, got %d", h)
		}

		// Body taller than inner height (12 - 4 = 8) should be clipped.
		tall := strings.Join([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "clipped-line"}, "\n")
		clipped := Compose(header, tall, footer, 60, 12)
		if strings.Contains(clipped, "clipped-line") {
			t.Fatalf("expected lines beyond inner height to be clipped")
		}
		if h := lipgloss.Height(clipped); h != 12 {
			t.Fatalf("expected clipped composed height 12, got %d", h)
		}
	})

	t.Run("height below ChromeRows clamps inner to zero", func(t *testing.T) {
		out := Compose(header, "body", footer, 60, ChromeRows-2)
		if !strings.Contains(out, "MNEMOSYNE") || !strings.Contains(out, "q quit") {
			t.Fatalf("expected chrome to remain rendered when height < ChromeRows, got:\n%s", out)
		}
	})
}

func TestHintLine(t *testing.T) {
	if got := HintLine(); got != "" {
		t.Fatalf("expected empty string for no hints, got %q", got)
	}
	if got := HintLine("", "   ", "\t\n"); got != "" {
		t.Fatalf("expected empty string for whitespace-only hints, got %q", got)
	}
	got := HintLine("  tab move ", "", "  ", "ctrl+s run", "\tesc back\n")
	want := "tab move · ctrl+s run · esc back"
	if got != want {
		t.Fatalf("HintLine() = %q, want %q", got, want)
	}
}

func TestPanel(t *testing.T) {
	titled := Panel("Inputs", "body text", 40)
	if !strings.Contains(titled, "Inputs") || !strings.Contains(titled, "body text") {
		t.Fatalf("expected titled panel to contain title and body, got:\n%s", titled)
	}
	if !strings.Contains(titled, "╭") || !strings.Contains(titled, "╯") {
		t.Fatalf("expected rounded border in panel, got:\n%s", titled)
	}

	untitled := Panel("", "body text", 40)
	if !strings.Contains(untitled, "body text") {
		t.Fatalf("expected untitled panel to contain body, got:\n%s", untitled)
	}
	if lipgloss.Height(titled) != lipgloss.Height(untitled)+1 {
		t.Fatalf("expected titled panel to be 1 line taller than untitled (%d vs %d)",
			lipgloss.Height(titled), lipgloss.Height(untitled))
	}

	narrow := Panel("T", "x", 2)
	if !strings.Contains(narrow, "T") || !strings.Contains(narrow, "x") {
		t.Fatalf("expected narrow panel (width < 6) to clamp cleanly and render content, got:\n%s", narrow)
	}
	if lipgloss.Width(narrow) < 6 {
		t.Fatalf("expected panel width clamped to at least 6, got %d", lipgloss.Width(narrow))
	}
}

func TestKV(t *testing.T) {
	got := KV("scope", ValueStyle.Render("all"), 12)
	if !strings.Contains(got, "scope") || !strings.Contains(got, "all") {
		t.Fatalf("expected KV to contain key and value, got %q", got)
	}
	if lipgloss.Height(got) != 1 {
		t.Fatalf("expected single-line KV row, got height %d", lipgloss.Height(got))
	}
	if lipgloss.Width(got) < 12+1+len("all") {
		t.Fatalf("expected KV width to include padded key, space, and value, got %d", lipgloss.Width(got))
	}
}
