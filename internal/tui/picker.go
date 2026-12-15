package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sahilm/fuzzy"
)

// item is one picker row. Detail is drawn muted after the title.
type item struct {
	Title, Detail string
	// Key is what the picker returns; it defaults to Title.
	Key string
}

func (i item) key() string {
	if i.Key != "" {
		return i.Key
	}
	return i.Title
}

// picker is a list that filters as you type, ranking fuzzy matches and
// highlighting the matched characters.
type picker struct {
	noun    string // "services", for counts and empty states
	items   []item
	filter  string
	shown   []fuzzy.Match // nil when unfiltered
	cursor  int
	offset  int
	height  int
	loading bool
}

func newPicker(noun string) picker { return picker{noun: noun, loading: true} }

func (p *picker) setItems(items []item) {
	p.items, p.loading = items, false
	p.refilter()
}

// selectKey moves the cursor to the item with the given key, if present.
func (p *picker) selectKey(k string) {
	for i := range p.len() {
		if p.at(i).key() == k {
			p.cursor = i
			p.clampOffset()
			return
		}
	}
}

func (p *picker) len() int {
	if p.filter == "" {
		return len(p.items)
	}
	return len(p.shown)
}

func (p *picker) at(i int) item {
	if p.filter == "" {
		return p.items[i]
	}
	return p.items[p.shown[i].Index]
}

// Selected returns the item under the cursor.
func (p *picker) selected() (item, bool) {
	if p.cursor < 0 || p.cursor >= p.len() {
		return item{}, false
	}
	return p.at(p.cursor), true
}

func (p *picker) refilter() {
	p.cursor, p.offset = 0, 0
	if p.filter == "" {
		p.shown = nil
		return
	}
	p.shown = fuzzy.FindFrom(p.filter, pickerSource(p.items))
}

type pickerSource []item

func (s pickerSource) String(i int) string { return s[i].Title }
func (s pickerSource) Len() int            { return len(s) }

// update handles list movement and filter editing.
func (p *picker) update(msg tea.KeyPressMsg) {
	page := max(1, p.height-1)
	switch {
	case key.Matches(msg, listKeys.Up):
		p.move(-1)
	case key.Matches(msg, listKeys.Down):
		p.move(1)
	case key.Matches(msg, listKeys.PageUp):
		p.move(-page)
	case key.Matches(msg, listKeys.PageDown):
		p.move(page)
	case key.Matches(msg, listKeys.Top):
		p.move(-p.len())
	case key.Matches(msg, listKeys.Bottom):
		p.move(p.len())
	case key.Matches(msg, listKeys.ClearFilter):
		p.filter = ""
		p.refilter()
	case msg.Code == tea.KeyBackspace:
		if p.filter == "" {
			return
		}
		r := []rune(p.filter)
		p.filter = string(r[:len(r)-1])
		p.refilter()
	case msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && printable(msg.Text):
		p.filter += msg.Text
		p.refilter()
	}
}

func printable(s string) bool {
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func (p *picker) move(delta int) {
	if p.len() == 0 {
		return
	}
	p.cursor = max(0, min(p.cursor+delta, p.len()-1))
	p.clampOffset()
}

func (p *picker) clampOffset() {
	h := max(1, p.height)
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+h {
		p.offset = p.cursor - h + 1
	}
	p.offset = max(0, min(p.offset, max(0, p.len()-h)))
}

// view draws the filter line, a count, and as many rows as fit.
func (p *picker) view(st styles, width, height int, spin string) string {
	p.height = max(1, height-2)
	p.clampOffset()

	var b strings.Builder
	prompt := st.match.Render("› ")
	if p.filter == "" {
		b.WriteString(prompt + st.faintText.Render("type to filter "+p.noun))
	} else {
		b.WriteString(prompt + st.bold.Render(p.filter) + st.match.Render("▏"))
	}
	count := fmt.Sprintf("%s %s", thousands(len(p.items)), p.noun)
	if p.filter != "" {
		count = fmt.Sprintf("%s of %s", thousands(p.len()), count)
	}
	if p.loading {
		count = spin + " loading " + p.noun
	}
	b.WriteString(padBetween(b.String(), st.mutedText.Render(count), width))
	b.WriteString("\n\n")

	rows := 0
	if p.len() == 0 && !p.loading {
		msg := "no " + p.noun
		if p.filter != "" {
			msg = "no " + p.noun + " match " + fmt.Sprintf("%q", p.filter) + " · ctrl+u clears the filter"
		}
		b.WriteString("  " + st.mutedText.Render(msg))
		rows++
	}
	for i := p.offset; i < p.len() && rows < p.height; i++ {
		b.WriteString(p.row(st, i, width))
		b.WriteString("\n")
		rows++
	}
	return strings.TrimRight(b.String(), "\n")
}

func (p *picker) row(st styles, i, width int) string {
	it := p.at(i)
	var matched []int
	if p.filter != "" {
		matched = p.shown[i].MatchedIndexes
	}
	title := highlight(it.Title, matched, st, i == p.cursor)
	line := title
	if it.Detail != "" {
		line += "  " + st.mutedText.Render(it.Detail)
	}
	if i == p.cursor {
		line = st.match.Render("▌ ") + line
	} else {
		line = "  " + line
	}
	return ansi.Truncate(line, width, "…")
}

// highlight draws a title with the namespace part of "namespace/name" muted
// and fuzzy-matched characters accented.
func highlight(title string, matched []int, st styles, current bool) string {
	set := map[int]bool{}
	for _, m := range matched {
		set[m] = true
	}
	prefixEnd := strings.LastIndex(title, "/") + 1
	base := st.crumb
	if current {
		base = st.bold
	}
	var b strings.Builder
	for i, r := range title {
		s := base
		if i < prefixEnd && !current {
			s = st.mutedText
		}
		if set[i] {
			s = st.match
		}
		b.WriteString(s.Render(string(r)))
	}
	return b.String()
}

// padBetween returns the spaces and right text that right-align right on a
// line that already holds left.
func padBetween(left, right string, width int) string {
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return " " + right
	}
	return strings.Repeat(" ", gap) + right
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
