package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dafydd-t/profile-explorer/internal/profile"
)

type colourMode int

const (
	byPackage colourMode = iota
	byHeat
)

func (c colourMode) String() string {
	if c == byHeat {
		return "heat"
	}
	return "package"
}

// icicle is everything renderIcicle needs to draw one frame of the graph.
type icicle struct {
	flame  *profile.Flame
	nav    *profile.Nav
	width  int
	height int
	// scroll is the number of levels below the zoom root hidden above the
	// top row.
	scroll int
	colour colourMode
	// match marks function names that match the search; nil when there is
	// no search.
	match []bool
}

// renderIcicle draws the flamegraph root at the top, one row per stack level.
// Frames narrower than a cell are dropped; frames wider than two cells end
// in a gap so neighbours in the same package stay distinct.
func renderIcicle(st styles, ic icicle) string {
	f, n := ic.flame, ic.nav
	rootX, rootW := n.RootSpan(f)
	if ic.width <= 0 || ic.height <= 0 || rootW <= 0 {
		return ""
	}
	maxSelf := viewMaxSelf(f, n)

	rows := make([]string, 0, ic.height)
	for lvl := n.Root.Level + ic.scroll; lvl < len(f.Levels) && len(rows) < ic.height; lvl++ {
		var row strings.Builder
		cursor := 0
		for idx, fr := range f.Levels[lvl] {
			if !n.Visible(f, fr) {
				continue
			}
			start, end := profile.Cells(fr, rootX, rootW, ic.width)
			if start < cursor {
				start = cursor
			}
			if end <= start {
				continue
			}
			row.WriteString(strings.Repeat(" ", start-cursor))
			row.WriteString(frameCell(st, ic, f.Name(fr), fr, maxSelf, end-start, profile.Pos{Level: lvl, Index: idx} == n.Sel))
			cursor = end
		}
		rows = append(rows, row.String())
	}
	return strings.Join(rows, "\n")
}

func frameCell(st styles, ic icicle, name string, fr profile.Frame, maxSelf int64, width int, selected bool) string {
	gap := 0
	if width > 2 {
		gap = 1
	}
	label := fitLabel(name, width-gap)

	var style lipgloss.Style
	switch {
	case selected:
		style = st.selected
	case ic.match != nil && !ic.match[fr.Name]:
		style = st.dimFrame
	default:
		style = st.frameText.Background(frameColour(ic.colour, name, fr, maxSelf))
		if ic.match != nil {
			style = style.Bold(true)
		}
	}
	return style.Render(label) + strings.Repeat(" ", gap)
}

func frameColour(mode colourMode, name string, fr profile.Frame, maxSelf int64) color.Color {
	if mode == byHeat {
		return heatColor(fr.Self, maxSelf)
	}
	return packageColor(name)
}

// viewMaxSelf is the largest self cost inside the zoomed viewport, which the
// heat palette scales against.
func viewMaxSelf(f *profile.Flame, n *profile.Nav) int64 {
	rootX, rootW := n.RootSpan(f)
	var m int64
	for lvl := n.Root.Level; lvl < len(f.Levels); lvl++ {
		for _, fr := range f.Levels[lvl] {
			if fr.Self > m && fr.End() > rootX && fr.X < rootX+rootW {
				m = fr.Self
			}
		}
	}
	return m
}

// fitLabel fits a function name into width cells. A qualified name that
// does not fit drops its import path, then its package and receiver, so a
// narrow frame still reads as "Accept" rather than "…cept".
func fitLabel(name string, width int) string {
	if width <= 0 {
		return ""
	}
	for _, candidate := range labelCandidates(name) {
		padded := " " + candidate
		if w := ansi.StringWidth(padded); w <= width {
			return padded + strings.Repeat(" ", width-w)
		}
	}
	if width <= 2 {
		return strings.Repeat(" ", width)
	}
	short := labelCandidates(name)
	return ansi.Truncate(" "+short[len(short)-1], width, "…")
}

// labelCandidates lists ever shorter forms of a function name:
// "github.com/x/y/pkg.(*T).Method", "pkg.(*T).Method", "Method". Closures
// keep their parent, so "pkg.Serve.func1.2" shortens to "Serve.func1.2"
// rather than "2".
func labelCandidates(name string) []string {
	out := []string{name}
	if i := strings.LastIndex(name, "/"); i >= 0 && i < len(name)-1 {
		name = name[i+1:]
		out = append(out, name)
	}
	parts := strings.Split(name, ".")
	i := len(parts) - 1
	for i > 0 && isClosure(parts[i]) {
		i--
	}
	if i > 0 {
		out = append(out, strings.Join(parts[i:], "."))
	}
	return out
}

// isClosure matches the segments Go appends for closures: "func1", "2".
func isClosure(seg string) bool {
	seg = strings.TrimPrefix(seg, "func")
	if seg == "" {
		return false
	}
	for _, r := range seg {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

var sparkRunes = []rune("▁▂▃▄▅▆▇█")

// sparkline resamples values into width cells. It scales over the values'
// range, with a quarter of it as headroom below the minimum, so changes show
// without a steady service looking like it swings to zero.
func sparkline(values []float64, width int) string {
	if width <= 0 || len(values) == 0 {
		return ""
	}
	buckets := make([]float64, width)
	if len(values) <= width {
		// Stretch: each value covers one or more cells.
		for i := range buckets {
			buckets[i] = values[i*len(values)/width]
		}
	} else {
		counts := make([]int, width)
		for i, v := range values {
			b := i * width / len(values)
			buckets[b] += v
			counts[b]++
		}
		for i := range buckets {
			if counts[i] > 0 {
				buckets[i] /= float64(counts[i])
			}
		}
	}
	lo, hi := buckets[0], buckets[0]
	for _, v := range buckets {
		lo, hi = min(lo, v), max(hi, v)
	}
	lo = max(0, lo-(hi-lo)/4)
	var b strings.Builder
	for _, v := range buckets {
		if hi <= lo {
			b.WriteRune(sparkRunes[len(sparkRunes)/2])
			continue
		}
		i := int((v - lo) / (hi - lo) * float64(len(sparkRunes)-1))
		b.WriteRune(sparkRunes[max(0, min(i, len(sparkRunes)-1))])
	}
	return b.String()
}

// bar draws a proportion as a fixed-width meter.
func bar(st styles, pct float64, width int, fill color.Color) string {
	if width <= 0 {
		return ""
	}
	cells := pct / 100 * float64(width)
	full := int(cells)
	partials := []string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}
	part := partials[int((cells-float64(full))*8)%8]
	used := full
	if part != "" {
		used++
	}
	if used > width {
		full, part, used = width, "", width
	}
	filled := lipgloss.NewStyle().Foreground(fill).Render(strings.Repeat("█", full) + part)
	return filled + st.faintText.Render(strings.Repeat("░", width-used))
}
