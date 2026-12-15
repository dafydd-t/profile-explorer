package tui

import "charm.land/bubbles/v2/key"

func bind(help, desc string, keys ...string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(help, desc))
}

// Lists filter as you type, so their bindings avoid printable keys.
type pickerKeys struct {
	Up, Down, PageUp, PageDown, Top, Bottom key.Binding
	Choose, Back, ClearFilter               key.Binding
	ProfileType, Range, RangeBack, Selector key.Binding
	Reload, Help, Quit                      key.Binding
}

var listKeys = pickerKeys{
	Up:          bind("↑", "up", "up", "ctrl+k"),
	Down:        bind("↓", "down", "down", "ctrl+j"),
	PageUp:      bind("pgup", "page up", "pgup"),
	PageDown:    bind("pgdn", "page down", "pgdown"),
	Top:         bind("home", "first", "home"),
	Bottom:      bind("end", "last", "end"),
	Choose:      bind("enter", "open", "enter"),
	Back:        bind("esc", "back", "esc"),
	ClearFilter: bind("ctrl+u", "clear filter", "ctrl+u"),
	ProfileType: bind("ctrl+p", "profile type", "ctrl+p"),
	Range:       bind("ctrl+t", "time range", "ctrl+t"),
	RangeBack:   bind("ctrl+b", "shorter range", "ctrl+b"),
	Selector:    bind("ctrl+e", "label selector", "ctrl+e"),
	Reload:      bind("ctrl+r", "reload", "ctrl+r"),
	Help:        bind("f1", "help", "f1", "ctrl+h"),
	Quit:        bind("ctrl+c", "quit", "ctrl+c"),
}

type flameKeys struct {
	Left, Right, Up, Down          key.Binding
	ZoomIn, ZoomOut, Reset         key.Binding
	Search, Next, Prev             key.Binding
	Table, Sort, Colour            key.Binding
	ProfileType, Range, RangeBack  key.Binding
	Selector, Reload, Open, Copy   key.Binding
	ScrollUp, ScrollDown, Services key.Binding
	Help, Quit                     key.Binding
}

var graphKeys = flameKeys{
	Left:        bind("←/h", "prev sibling", "left", "h"),
	Right:       bind("→/l", "next sibling", "right", "l"),
	Up:          bind("↑/k", "caller", "up", "k"),
	Down:        bind("↓/j", "callee", "down", "j"),
	ZoomIn:      bind("enter", "zoom in", "enter", "z"),
	ZoomOut:     bind("esc", "zoom out", "esc", "backspace", "u"),
	Reset:       bind("0", "reset zoom", "0", "g"),
	Search:      bind("/", "search", "/"),
	Next:        bind("n", "next match", "n"),
	Prev:        bind("N", "prev match", "N"),
	Table:       bind("tab", "top functions", "tab"),
	Sort:        bind("s", "sort self/total", "s"),
	Colour:      bind("c", "colour by package/heat", "c"),
	ProfileType: bind("p", "profile type", "p"),
	Range:       bind("t", "longer range", "t"),
	RangeBack:   bind("T", "shorter range", "T"),
	Selector:    bind("e", "label selector", "e"),
	Reload:      bind("r", "reload", "r"),
	Open:        bind("o", "open in Grafana", "o"),
	Copy:        bind("y", "copy name", "y"),
	ScrollUp:    bind("pgup", "scroll up", "pgup", "ctrl+u"),
	ScrollDown:  bind("pgdn", "scroll down", "pgdown", "ctrl+d"),
	Services:    bind("S", "services", "S"),
	Help:        bind("?", "help", "?"),
	Quit:        bind("q", "quit", "q", "ctrl+c"),
}

type helpGroup struct {
	title    string
	bindings []key.Binding
}

func (k flameKeys) groups() []helpGroup {
	return []helpGroup{
		{"Navigate", []key.Binding{k.Up, k.Down, k.Left, k.Right, k.ZoomIn, k.ZoomOut, k.Reset, k.ScrollUp, k.ScrollDown}},
		{"Find", []key.Binding{k.Search, k.Next, k.Prev, k.Table, k.Sort, k.Colour, k.Copy}},
		{"Query", []key.Binding{k.ProfileType, k.Range, k.RangeBack, k.Selector, k.Reload, k.Open, k.Services, k.Quit}},
	}
}

func (k pickerKeys) groups() []helpGroup {
	return []helpGroup{
		{"Lists", []key.Binding{k.Up, k.Down, k.PageUp, k.PageDown, k.Choose, k.Back, k.ClearFilter}},
		{"Query", []key.Binding{k.ProfileType, k.Range, k.RangeBack, k.Selector, k.Reload, k.Quit}},
	}
}
