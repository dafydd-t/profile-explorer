package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dafydd-t/profile-explorer/internal/profile"
)

// Layout, top to bottom: header, context line, rule, body, rule, details
// (flame screen only), footer.
const (
	flameTop     = 3
	detailsLines = 2
)

func (m *Model) flameHeight() int {
	return max(1, m.height-flameTop-1-detailsLines-1)
}

func (m *Model) applyInputStyles() {
	s := textinput.DefaultStyles(m.st.dark)
	s.Focused.Text = m.st.bold
	s.Focused.Placeholder = m.st.faintText
	s.Focused.Suggestion = m.st.faintText
	m.input.SetStyles(s)
}

// View draws the screen.
func (m *Model) View() tea.View {
	var body string
	bodyH := m.height - flameTop - 2
	switch {
	case m.modal == modalHelp:
		body = m.helpView(bodyH)
	case m.modal == modalTypes:
		body = m.types.view(m.st, m.width, bodyH, m.spin.View())
	case m.screen == screenDatasources:
		body = m.errOr(func() string { return m.datasources.view(m.st, m.width, bodyH, m.spin.View()) }, bodyH)
	case m.screen == screenServices:
		body = m.errOr(func() string { return m.services.view(m.st, m.width, bodyH, m.spin.View()) }, bodyH)
	default:
		body = m.flameView()
	}

	parts := []string{m.headerView(), m.contextLine(), m.rule()}
	parts = append(parts, fitHeight(body, m.bodyHeight()))
	parts = append(parts, m.rule())
	if m.screen == screenFlame && m.modal == modalNone {
		parts = append(parts, m.detailsView())
	}
	parts = append(parts, m.footerView())

	v := tea.NewView(strings.Join(parts, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "profile explorer"
	if m.expr != "" {
		v.WindowTitle = "profiles · " + serviceOf(m.expr)
	}
	return v
}

func (m *Model) bodyHeight() int {
	if m.screen == screenFlame && m.modal == modalNone {
		return m.flameHeight()
	}
	return max(1, m.height-flameTop-2)
}

func (m *Model) errOr(view func() string, height int) string {
	if m.err == nil {
		return view()
	}
	return m.errorView(height)
}

func (m *Model) errorView(height int) string {
	hint := "r reload · esc back"
	if m.screen != screenFlame {
		hint = "ctrl+r reload · esc back"
	}
	msg := m.err.Error()
	title := "Something went wrong"
	if strings.Contains(msg, "no profile data") {
		title = "No profile data"
		msg = fmt.Sprintf("%s has no %s samples in the last %s.", serviceOf(m.expr), m.profileType.Short(), m.since())
		hint = "t longer range · p profile type · S services"
	}
	box := m.st.errBox.Width(min(m.width-4, 80)).Render(
		m.st.err.Bold(true).Render(title) + "\n\n" +
			lipgloss.NewStyle().Foreground(m.st.text).Render(msg) + "\n\n" +
			m.st.mutedText.Render(hint))
	return lipgloss.Place(m.width, height, lipgloss.Center, lipgloss.Center, box)
}

func (m *Model) rule() string { return m.st.rule.Render(strings.Repeat("─", max(0, m.width))) }

// headerView is the title and where the user is: context, datasource and
// service, with the query's shape as chips on the right.
func (m *Model) headerView() string {
	sep := m.st.crumbSep.Render(" › ")
	crumbs := []string{m.st.title.Render("▍profile explorer")}
	ctx := m.opts.Context
	if ctx == "" {
		ctx = "current context"
	}
	crumbs = append(crumbs, m.st.mutedText.Render(ctx))
	if m.ds.UID != "" {
		crumbs = append(crumbs, m.st.crumb.Render(m.ds.Name))
	}
	if m.screen == screenFlame && m.expr != "" {
		crumbs = append(crumbs, m.st.bold.Render(serviceOf(m.expr)))
	}
	left := strings.Join(crumbs, sep)

	var chips []string
	if m.profileType.ID != "" {
		chips = append(chips, m.chip("type", m.profileType.Short()))
	}
	chips = append(chips, m.chip("last", m.since()))
	if m.screen == screenFlame && m.flame != nil && m.nav.Zoomed() {
		if root, ok := m.flame.Frame(m.nav.Root); ok {
			chips = append([]string{m.chip("zoom", ansi.Truncate(shortName(m.flame.Name(root)), 28, "…"))}, chips...)
		}
	}
	right := strings.Join(chips, " ")
	// On the flamegraph only the profile itself is worth a spinner; the
	// services list may still be loading behind it.
	if (m.screen == screenFlame && m.loading["profile"]) || (m.screen != screenFlame && len(m.loading) > 0) {
		right = m.st.match.Render(m.spin.View()) + " " + right
	}
	if lipgloss.Width(left)+lipgloss.Width(right)+2 > m.width {
		left = ansi.Truncate(left, max(0, m.width-lipgloss.Width(right)-2), "…")
	}
	return left + padBetween(left, right, m.width)
}

func (m *Model) chip(k, v string) string {
	return m.st.chipKey.Render(" "+k+" ") + m.st.chip.Render(v+" ")
}

// contextLine is the second header row: the timeline on the flame screen,
// otherwise what enter will do.
func (m *Model) contextLine() string {
	switch {
	case m.modal == modalTypes:
		return m.st.mutedText.Render("choose a profile type · enter selects · esc cancels")
	case m.screen == screenDatasources:
		return m.st.mutedText.Render("choose a Pyroscope datasource")
	case m.screen == screenServices && m.profileType.ID == "":
		return m.st.mutedText.Render("choose a service")
	case m.screen == screenServices:
		return m.st.mutedText.Render("choose a service to load its " + m.profileType.Short() + " profile")
	}
	return m.timelineView()
}

func (m *Model) timelineView() string {
	t := m.timeline
	// The header already names a plain service selector.
	label := ""
	if m.expr != fmt.Sprintf("{service_name=%q}", serviceOf(m.expr)) {
		label = m.st.mutedText.Render(m.expr + "  ")
	}
	if len(t.Values) == 0 {
		return label
	}
	var sum, peak float64
	for _, v := range t.Values {
		sum += v
		peak = max(peak, v)
	}
	unit := m.profileType.SampleUnit
	format := func(v float64) string { return profile.FormatRate(v, t.Step.Seconds(), unit) }
	if t.Gauge {
		format = func(v float64) string { return profile.Format(int64(v), unit) }
	}
	stats := m.st.mutedText.Render("avg ") + m.st.bold.Render(format(sum/float64(len(t.Values)))) +
		m.st.mutedText.Render("  peak ") + m.st.bold.Render(format(peak))
	w := m.width - lipgloss.Width(label) - lipgloss.Width(stats) - 2
	return label + m.st.spark.Render(sparkline(t.Values, max(0, w))) + "  " + stats
}

func (m *Model) flameView() string {
	h := m.flameHeight()
	if m.err != nil {
		return m.errorView(h)
	}
	if m.flame == nil {
		box := m.st.mutedText.Render(m.spin.View() + " loading " + serviceOf(m.expr) + "…")
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, box)
	}
	if m.table {
		return m.tableView(h)
	}
	return renderIcicle(m.st, icicle{
		flame:  m.flame,
		nav:    &m.nav,
		width:  m.width,
		height: h,
		scroll: m.scroll,
		colour: m.colour,
		match:  m.match,
	})
}

func (m *Model) tableView(h int) string {
	rows := m.topRows()
	f := m.flame
	_, rootW := m.nav.RootSpan(f)
	const valW, pctW = 9, 6
	barW := max(8, min(24, m.width/8))
	nameW := max(10, m.width-2-2*(valW+1+pctW+2)-barW-2)

	// Bars compare rows with each other, so they scale to the largest.
	var top int64
	for _, r := range rows {
		top = max(top, m.sortBy.Value(r))
	}
	head := func(k profile.SortKey) string {
		label := k.String()
		if m.sortBy == k {
			return m.st.match.Render(padLeft(label+" ↓", valW+1+pctW))
		}
		return m.st.mutedText.Render(padLeft(label, valW+1+pctW))
	}
	lines := []string{"  " + head(profile.BySelf) + "  " + head(profile.ByTotal) + "  " +
		strings.Repeat(" ", barW) + "  " + m.st.mutedText.Render("function")}

	visible := h - 1
	if m.tableCur < m.tableOff {
		m.tableOff = m.tableCur
	}
	if m.tableCur >= m.tableOff+visible {
		m.tableOff = m.tableCur - visible + 1
	}
	for i := m.tableOff; i < len(rows) && len(lines) < h; i++ {
		r := rows[i]
		cell := func(v int64) string {
			return padLeft(profile.Format(v, f.Unit), valW) + " " +
				m.st.mutedText.Render(padLeft(profile.FormatPercent(profile.Percent(v, rootW)), pctW))
		}
		name := r.Name
		if ansi.StringWidth(name) > nameW {
			name = ansi.TruncateLeft(name, ansi.StringWidth(name)-nameW+1, "…")
		}
		marker, nameStyle := "  ", m.st.crumb
		if i == m.tableCur {
			marker, nameStyle = m.st.match.Render("▌ "), m.st.bold
		}
		lines = append(lines, marker+cell(r.Self)+"  "+cell(r.Total)+"  "+
			bar(m.st, profile.Percent(m.sortBy.Value(r), top), barW, packageColor(r.Name))+"  "+
			nameStyle.Render(name))
	}
	return strings.Join(lines, "\n")
}

func padLeft(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return strings.Repeat(" ", gap) + s
	}
	return s
}

// detailsView describes the selected frame: its cost, and the stack that
// leads to it.
func (m *Model) detailsView() string {
	f := m.flame
	if f == nil {
		return strings.Repeat("\n", detailsLines-1)
	}
	fr, ok := m.nav.Selected(f)
	if !ok {
		return m.st.mutedText.Render("nothing selected") + strings.Repeat("\n", detailsLines-1)
	}
	name := f.Name(fr)
	if m.table {
		if rows := m.topRows(); m.tableCur < len(rows) {
			r := rows[m.tableCur]
			line := lipgloss.NewStyle().Foreground(packageColor(r.Name)).Render("● ") + m.st.bold.Render(r.Name)
			return ansi.Truncate(line, m.width, "…") + "\n" +
				ansi.Truncate(m.st.mutedText.Render(fmt.Sprintf("sorted by %s · enter shows it in the flamegraph · s sorts by %s", m.sortBy, 1-m.sortBy)), m.width, "…")
		}
	}

	_, rootW := m.nav.RootSpan(f)
	totalPct := profile.Percent(fr.Total, f.Total)
	selfPct := profile.Percent(fr.Self, f.Total)
	// The meter shows the share of what is on screen, so it stays useful
	// when zoomed into a small corner of the profile.
	stats := m.st.mutedText.Render("total ") + m.st.bold.Render(profile.Format(fr.Total, f.Unit)) + " " +
		m.st.mutedText.Render(profile.FormatPercent(totalPct)) + " " + bar(m.st, profile.Percent(fr.Total, rootW), 10, m.st.accent) +
		m.st.mutedText.Render("   self ") + m.st.bold.Render(profile.Format(fr.Self, f.Unit)) + " " +
		m.st.mutedText.Render(profile.FormatPercent(selfPct))
	if m.nav.Zoomed() {
		stats += m.st.mutedText.Render("   " + profile.FormatPercent(profile.Percent(fr.Total, rootW)) + " of zoom")
	}
	dot := lipgloss.NewStyle().Foreground(frameColour(m.colour, name, fr, viewMaxSelf(f, &m.nav))).Render("● ")
	nameW := max(10, m.width-lipgloss.Width(stats)-4)
	shown := name
	if ansi.StringWidth(shown) > nameW {
		shown = ansi.TruncateLeft(shown, ansi.StringWidth(shown)-nameW+1, "…")
	}
	first := dot + m.st.bold.Render(shown)
	first += padBetween(first, stats, m.width)

	stack := f.Stack(m.nav.Sel)
	if len(stack) > 0 {
		stack = stack[1:] // "total" says nothing
	}
	trail := m.st.mutedText.Render(fmt.Sprintf("depth %d  ", len(stack))) + m.stackTrail(stack, m.width-10)
	return ansi.Truncate(first, m.width, "…") + "\n" + trail
}

// stackTrail joins short function names from the root, eliding from the
// left so the frames nearest the selection stay readable.
func (m *Model) stackTrail(stack []string, width int) string {
	sep := " › "
	parts := make([]string, len(stack))
	for i, s := range stack {
		parts[i] = shortName(s)
	}
	for len(parts) > 1 && ansi.StringWidth(strings.Join(parts, sep))+2 > width {
		parts = parts[1:]
		if parts[0] != "…" {
			parts[0] = "…"
		}
	}
	out := make([]string, len(parts))
	for i, p := range parts {
		if i == len(parts)-1 {
			out[i] = m.st.crumb.Render(p)
		} else {
			out[i] = m.st.faintText.Render(p)
		}
	}
	return strings.Join(out, m.st.crumbSep.Render(sep))
}

// shortName drops the import path from a qualified function name.
func shortName(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 && i < len(s)-1 {
		return s[i+1:]
	}
	return s
}

func (m *Model) footerView() string {
	switch m.modal {
	case modalSearch:
		left := m.st.match.Render("/ ") + m.input.View()
		return left + padBetween(left, m.searchSummary(), m.width)
	case modalSelector:
		left := m.st.match.Render("selector ") + m.input.View()
		return left + padBetween(left, m.keyHints(bindings("enter", "load", "tab", "complete", "esc", "cancel")), m.width)
	case modalHelp:
		return m.st.mutedText.Render("press any key to close")
	}

	var hints string
	switch {
	case m.modal == modalTypes:
		hints = m.keyHints(bindings("↑↓", "move", "enter", "select", "esc", "cancel"))
	case m.screen == screenDatasources:
		hints = m.keyHints(bindings("↑↓", "move", "enter", "open", "?", "help", "esc", "quit"))
	case m.screen == screenServices:
		hints = m.keyHints(bindings("↑↓", "move", "enter", "load", "ctrl+p", "type", "ctrl+t", "range", "ctrl+e", "selector", "?", "help"))
	case m.flame == nil:
		hints = m.keyHints(bindings("t", "longer range", "p", "profile type", "e", "selector", "S", "services", "r", "reload", "q", "quit"))
	case m.table:
		hints = m.keyHints(bindings("↑↓", "move", "enter", "show in graph", "s", "sort", "tab", "flamegraph", "?", "help"))
	case m.search.Term != "":
		hints = m.keyHints(bindings("hjkl", "move", "n/N", "next/prev match", "/", "edit search", "esc", "clear", "?", "help"))
	default:
		hints = m.keyHints(bindings("hjkl", "move", "enter", "zoom", "esc", "out", "/", "search", "tab", "top", "o", "grafana", "?", "help"))
	}
	right := ""
	switch {
	case m.status != "":
		right = m.st.status.Render(m.status)
	case m.search.Term != "" && m.screen == screenFlame:
		right = m.searchSummary()
	case m.flame != nil && m.screen == screenFlame:
		right = m.st.faintText.Render(fmt.Sprintf("%s nodes · %dms", thousands(nodeCount(m.flame)), m.took.Milliseconds()))
	}
	if lipgloss.Width(hints)+lipgloss.Width(right)+2 > m.width {
		hints = ansi.Truncate(hints, max(0, m.width-lipgloss.Width(right)-2), "…")
	}
	return hints + padBetween(hints, right, m.width)
}

func nodeCount(f *profile.Flame) int {
	n := 0
	for _, l := range f.Levels {
		n += len(l)
	}
	return n
}

func (m *Model) searchSummary() string {
	s := m.search
	switch {
	case s.Term == "":
		return m.st.faintText.Render("type to highlight matching functions")
	case len(s.Matches) == 0:
		return m.st.err.Render("no matches")
	}
	pos := ""
	if i := m.matchIndex(); i >= 0 {
		pos = fmt.Sprintf("%d/", i+1)
	}
	pct := ""
	if m.flame != nil {
		_, rootW := m.nav.RootSpan(m.flame)
		pct = " · " + profile.FormatPercent(profile.Percent(s.Total, rootW))
	}
	return m.st.match.Render(fmt.Sprintf("%s%d matches%s", pos, len(s.Matches), pct))
}

func bindings(pairs ...string) []key.Binding {
	out := make([]key.Binding, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, key.NewBinding(key.WithHelp(pairs[i], pairs[i+1])))
	}
	return out
}

func (m *Model) keyHints(bs []key.Binding) string {
	parts := make([]string, 0, len(bs))
	for _, b := range bs {
		h := b.Help()
		parts = append(parts, m.st.key.Render(h.Key)+" "+m.st.keyDesc.Render(h.Desc))
	}
	return strings.Join(parts, m.st.faintText.Render("  ·  "))
}

func (m *Model) helpView(height int) string {
	groups := graphKeys.groups()
	note := "Click a frame to select it, click again to zoom. Percentages and search count against the zoomed frame."
	if m.screen != screenFlame {
		groups = listKeys.groups()
		note = "Letters and digits filter the list. ? opens this help while the filter is empty."
	}
	cols := make([]string, 0, len(groups))
	for _, g := range groups {
		lines := []string{m.st.helpGroup.Render(g.title)}
		for _, b := range g.bindings {
			h := b.Help()
			lines = append(lines, m.st.key.Render(fmt.Sprintf("%-8s", h.Key))+" "+m.st.keyDesc.Render(h.Desc))
		}
		cols = append(cols, strings.Join(lines, "\n"))
	}
	// Side by side where they fit, else stacked; a short terminal trims the
	// bottom rather than breaking the layout.
	box := m.st.helpBox
	content := strings.Join(cols, "\n\n")
	if wide := lipgloss.JoinHorizontal(lipgloss.Top, spaced(cols)...); lipgloss.Width(wide)+box.GetHorizontalFrameSize() <= m.width {
		content = wide
	}
	inner := max(10, min(lipgloss.Width(content), m.width-box.GetHorizontalFrameSize()))
	content += "\n\n" + m.st.mutedText.Width(inner).Render(note)
	if lipgloss.Height(content)+box.GetVerticalFrameSize() > height {
		box = box.Padding(0, 1)
	}
	rendered := box.Render(content)
	if lipgloss.Width(rendered) > m.width {
		rendered = content
	}
	return lipgloss.Place(m.width, height, lipgloss.Center, lipgloss.Center, rendered)
}

func spaced(cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		if i < len(cols)-1 {
			c = lipgloss.NewStyle().MarginRight(4).Render(c)
		}
		out[i] = c
	}
	return out
}

// fitHeight pads or trims s to exactly h lines, so the footer stays put.
func fitHeight(s string, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// serviceOf pulls the service name out of a selector for display, falling
// back to the selector itself.
func serviceOf(expr string) string {
	_, rest, ok := strings.Cut(expr, `service_name="`)
	if !ok {
		return expr
	}
	if name, _, ok := strings.Cut(rest, `"`); ok {
		return name
	}
	return expr
}
