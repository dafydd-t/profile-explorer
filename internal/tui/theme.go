package tui

import (
	"image/color"
	"math"
	"math/bits"
	"strings"

	"charm.land/lipgloss/v2"
)

// styles holds every style the UI draws with. It is rebuilt when the
// terminal reports its background, so chrome reads on light and dark themes.
type styles struct {
	dark bool

	accent, muted, faint, text, danger, success color.Color

	title, crumb, crumbSep, chip, chipKey  lipgloss.Style
	rule, mutedText, faintText, bold, err  lipgloss.Style
	key, keyDesc, status, match, cursorRow lipgloss.Style
	errBox, helpBox, helpGroup, spark      lipgloss.Style
	frameText, selected, dimFrame          lipgloss.Style
}

func newStyles(dark bool) styles {
	ld := lipgloss.LightDark(dark)
	s := styles{
		dark:    dark,
		accent:  lipgloss.Color("#F46800"),
		muted:   ld(lipgloss.Color("#5C6370"), lipgloss.Color("#9CA3AF")),
		faint:   ld(lipgloss.Color("#B4BAC4"), lipgloss.Color("#4B5160")),
		text:    ld(lipgloss.Color("#1F2328"), lipgloss.Color("#E6E8EB")),
		danger:  ld(lipgloss.Color("#C9302C"), lipgloss.Color("#FF7383")),
		success: ld(lipgloss.Color("#1A7F37"), lipgloss.Color("#6CCF8E")),
	}
	chipBg := ld(lipgloss.Color("#ECEEF1"), lipgloss.Color("#2A2F38"))

	s.title = lipgloss.NewStyle().Bold(true).Foreground(s.accent)
	s.crumb = lipgloss.NewStyle().Foreground(s.text)
	s.crumbSep = lipgloss.NewStyle().Foreground(s.faint)
	s.chip = lipgloss.NewStyle().Foreground(s.text).Background(chipBg)
	s.chipKey = lipgloss.NewStyle().Foreground(s.muted).Background(chipBg)
	s.rule = lipgloss.NewStyle().Foreground(s.faint)
	s.mutedText = lipgloss.NewStyle().Foreground(s.muted)
	s.faintText = lipgloss.NewStyle().Foreground(s.faint)
	s.bold = lipgloss.NewStyle().Bold(true).Foreground(s.text)
	s.err = lipgloss.NewStyle().Foreground(s.danger)
	s.key = lipgloss.NewStyle().Foreground(s.text).Bold(true)
	s.keyDesc = lipgloss.NewStyle().Foreground(s.muted)
	s.status = lipgloss.NewStyle().Foreground(s.success)
	s.match = lipgloss.NewStyle().Foreground(s.accent).Bold(true)
	s.cursorRow = lipgloss.NewStyle().Background(chipBg).Foreground(s.text).Bold(true)
	s.errBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(s.danger).Padding(0, 2)
	s.helpBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(s.faint).Padding(1, 3)
	s.helpGroup = lipgloss.NewStyle().Foreground(s.accent).Bold(true)
	s.spark = lipgloss.NewStyle().Foreground(s.accent)

	s.frameText = lipgloss.NewStyle().Foreground(lipgloss.Color("#111111"))
	s.selected = lipgloss.NewStyle().Bold(true).
		Foreground(ld(lipgloss.Color("#FFFFFF"), lipgloss.Color("#111111"))).
		Background(ld(lipgloss.Color("#1F2328"), lipgloss.Color("#FFFFFF")))
	s.dimFrame = lipgloss.NewStyle().
		Foreground(ld(lipgloss.Color("#8C929B"), lipgloss.Color("#6B7280"))).
		Background(ld(lipgloss.Color("#E4E7EB"), lipgloss.Color("#272B33")))
	return s
}

// packagePalette is @grafana/flamegraph's palette, so a function is the same
// colour here as in the Grafana flamegraph panel.
var packagePalette = [24]string{
	"#df8b53", "#e0ad6c", "#68b7cf", "#59c0a3", "#6897ca", "#8982c9",
	"#eba8e6", "#ffe175", "#b7dbab", "#f4d598", "#4e92f9", "#f9ba8f",
	"#f29191", "#82b5d8", "#e5a8e2", "#aea2e0", "#9ac48a", "#f2c96d",
	"#65c5db", "#f9934e", "#ea6460", "#5195ce", "#d683ce", "#806eb7",
}

// heatPalette runs from frames that spend nothing in themselves to the
// hottest leaf in view.
var heatPalette = [8]string{
	"#d9dde3", "#fde68a", "#fcd34d", "#fbbf24", "#f59e0b", "#f97316", "#ea580c", "#dc2626",
}

func packageColor(label string) color.Color {
	return lipgloss.Color(packagePalette[murmur3(packageName(label))%uint32(len(packagePalette))])
}

func heatColor(self, maxSelf int64) color.Color {
	if self <= 0 || maxSelf <= 0 {
		return lipgloss.Color(heatPalette[0])
	}
	// The square root spreads the long tail of small leaves across the
	// palette instead of leaving everything but the top frame pale.
	f := math.Sqrt(float64(self) / float64(maxSelf))
	i := 1 + int(f*float64(len(heatPalette)-2)+0.5)
	return lipgloss.Color(heatPalette[min(i, len(heatPalette)-1)])
}

// murmur3 is the 32-bit MurmurHash3, seed 0, that the Grafana flamegraph
// keys its palette on.
func murmur3(key string) uint32 {
	const c1, c2 = 0xcc9e2d51, 0x1b873593
	b := []byte(key)
	var h1 uint32
	i := 0
	for ; i+4 <= len(b); i += 4 {
		k1 := uint32(b[i]) | uint32(b[i+1])<<8 | uint32(b[i+2])<<16 | uint32(b[i+3])<<24
		h1 ^= bits.RotateLeft32(k1*c1, 15) * c2
		h1 = bits.RotateLeft32(h1, 13)*5 + 0xe6546b64
	}
	var k1 uint32
	switch len(b) & 3 {
	case 3:
		k1 ^= uint32(b[i+2]) << 16
		fallthrough
	case 2:
		k1 ^= uint32(b[i+1]) << 8
		fallthrough
	case 1:
		k1 ^= uint32(b[i])
		h1 ^= bits.RotateLeft32(k1*c1, 15) * c2
	}
	h1 ^= uint32(len(b))
	h1 ^= h1 >> 16
	h1 *= 0x85ebca6b
	h1 ^= h1 >> 13
	h1 *= 0xc2b2ae35
	h1 ^= h1 >> 16
	return h1
}

// packageName mirrors @grafana/flamegraph's getPackageName, so frames from
// one package share a colour.
func packageName(label string) string {
	for _, ext := range []string{".php", ".py", ".rb"} {
		if before, _, ok := strings.Cut(label, ext); ok {
			if slash := strings.LastIndex(before, "/"); slash >= 0 {
				return label[:slash+1]
			}
		}
	}
	if before, _, ok := strings.Cut(label, "::"); ok {
		return before
	}
	if before, _, ok := strings.Cut(label, ":"); ok {
		path := strings.TrimPrefix(before, "./node_modules/")
		pkg, _, _ := strings.Cut(path, "/")
		return pkg
	}
	if slash := strings.LastIndex(label, "/"); slash >= 0 {
		if dot := strings.Index(label[slash+1:], "."); dot >= 0 {
			return label[:slash+1+dot+1]
		}
		return label[:slash+1]
	}
	trimmed := label
	if p := strings.Index(trimmed, "("); p >= 0 {
		trimmed = trimmed[:p]
	}
	if dot := strings.Index(trimmed, "."); dot >= 0 {
		return label[:dot+1]
	}
	return label
}
