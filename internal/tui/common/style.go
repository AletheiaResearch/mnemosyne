package common

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

var (
	ColorBrand    = lipgloss.Color("#7d56f4")
	ColorBrandDim = lipgloss.Color("#5b3fd6")
	ColorAccent   = lipgloss.Color("#22d3ee")
	ColorSuccess  = lipgloss.Color("#34d399")
	ColorWarn     = lipgloss.Color("#fbbf24")
	ColorError    = lipgloss.Color("#f87171")
	ColorOnBrand  = lipgloss.Color("#ffffff")
	ColorOnAccent = lipgloss.Color("#0c4a6e")

	ColorText     color.Color
	ColorEmphasis color.Color
	ColorMuted    color.Color
	ColorSubtle   color.Color
	ColorBorder   color.Color
	ColorBorderHi color.Color

	TitleStyle    lipgloss.Style
	SubtitleStyle lipgloss.Style
	MutedStyle    lipgloss.Style
	SubtleStyle   lipgloss.Style
	LabelStyle    lipgloss.Style
	ValueStyle    lipgloss.Style
	FocusStyle    lipgloss.Style
	AccentStyle   lipgloss.Style
	ErrorStyle    lipgloss.Style
	SuccessStyle  lipgloss.Style
	WarnStyle     lipgloss.Style

	PanelStyle      lipgloss.Style
	PanelTitleStyle lipgloss.Style

	BrandPillStyle   lipgloss.Style
	AccentPillStyle  lipgloss.Style
	SuccessPillStyle lipgloss.Style
	WarnPillStyle    lipgloss.Style
	ErrorPillStyle   lipgloss.Style
	MutedPillStyle   lipgloss.Style

	darkTheme = true
)

func init() {
	SetTheme(true)
}

// IsDarkTheme reports whether the active palette targets a dark terminal background.
func IsDarkTheme() bool {
	return darkTheme
}

// SetTheme refreshes the adaptive palette and shared styles for either a dark
// or light terminal background (typically driven by tea.BackgroundColorMsg).
// It mutates package-level styles and is not safe for concurrent use; call it
// only from Bubble Tea's single-threaded Update loop (or sequential tests).
func SetTheme(isDark bool) {
	darkTheme = isDark
	lightDark := lipgloss.LightDark(isDark)

	ColorText = lightDark(lipgloss.Color("#111827"), lipgloss.Color("#e5e7eb"))
	ColorEmphasis = lightDark(lipgloss.Color("#030712"), lipgloss.Color("#f9fafb"))
	ColorMuted = lightDark(lipgloss.Color("#6b7280"), lipgloss.Color("#9ca3af"))
	ColorSubtle = lightDark(lipgloss.Color("#9ca3af"), lipgloss.Color("#6b7280"))
	ColorBorder = lightDark(lipgloss.Color("#d1d5db"), lipgloss.Color("#3f3f46"))
	ColorBorderHi = lightDark(lipgloss.Color("#7d56f4"), lipgloss.Color("#a78bfa"))

	TitleStyle = lipgloss.NewStyle().Bold(true).Foreground(ColorEmphasis)
	SubtitleStyle = lipgloss.NewStyle().Foreground(ColorMuted)
	MutedStyle = lipgloss.NewStyle().Foreground(ColorMuted)
	SubtleStyle = lipgloss.NewStyle().Foreground(ColorSubtle)
	LabelStyle = lipgloss.NewStyle().Foreground(ColorMuted)
	ValueStyle = lipgloss.NewStyle().Foreground(ColorText)
	FocusStyle = lipgloss.NewStyle().Foreground(ColorBrand).Bold(true)
	AccentStyle = lipgloss.NewStyle().Foreground(ColorAccent).Bold(true)
	ErrorStyle = lipgloss.NewStyle().Foreground(ColorError).Bold(true)
	SuccessStyle = lipgloss.NewStyle().Foreground(ColorSuccess).Bold(true)
	WarnStyle = lipgloss.NewStyle().Foreground(ColorWarn).Bold(true)

	PanelStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorder).
		Padding(0, 1)

	PanelTitleStyle = lipgloss.NewStyle().
		Foreground(ColorBrand).
		Bold(true).
		PaddingRight(1)

	BrandPillStyle = lipgloss.NewStyle().
		Background(ColorBrand).
		Foreground(ColorOnBrand).
		Bold(true).
		Padding(0, 1)

	AccentPillStyle = lipgloss.NewStyle().
		Background(ColorAccent).
		Foreground(ColorOnAccent).
		Bold(true).
		Padding(0, 1)

	SuccessPillStyle = lipgloss.NewStyle().
		Background(ColorSuccess).
		Foreground(lipgloss.Color("#064e3b")).
		Bold(true).
		Padding(0, 1)

	WarnPillStyle = lipgloss.NewStyle().
		Background(ColorWarn).
		Foreground(lipgloss.Color("#78350f")).
		Bold(true).
		Padding(0, 1)

	ErrorPillStyle = lipgloss.NewStyle().
		Background(ColorError).
		Foreground(lipgloss.Color("#450a0a")).
		Bold(true).
		Padding(0, 1)

	MutedPillStyle = lipgloss.NewStyle().
		Background(ColorSubtle).
		Foreground(lipgloss.Color("#111827")).
		Bold(true).
		Padding(0, 1)
}

func Pill(style lipgloss.Style, text string) string {
	return style.Render(text)
}
