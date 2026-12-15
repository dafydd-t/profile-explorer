// Package tui is the interactive profile explorer.
package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/dafydd-t/profile-explorer/internal/profile"
	"github.com/dafydd-t/profile-explorer/internal/source"
)

// Source fetches what the explorer shows. *source.GCX implements it.
type Source interface {
	Datasources(ctx context.Context) ([]source.Datasource, error)
	ProfileTypes(ctx context.Context, ds, since string) ([]source.ProfileType, error)
	Services(ctx context.Context, ds, since string) ([]string, error)
	Flamegraph(ctx context.Context, q source.Query) (*profile.Flame, string, error)
	Timeline(ctx context.Context, q source.Query) (source.Timeline, error)
}

// Options are where the explorer starts. Empty fields are picked
// interactively.
type Options struct {
	// Context is the gcx context name, shown in the header.
	Context     string
	Datasource  string
	Expr        string
	ProfileType string
	Since       string
	// OpenURL opens a link in the user's browser.
	OpenURL func(url string) error
}

type screen int

const (
	screenDatasources screen = iota
	screenServices
	screenFlame
)

type modal int

const (
	modalNone modal = iota
	modalTypes
	modalSelector
	modalSearch
	modalHelp
)

// Model is the explorer's Bubble Tea model.
type Model struct {
	ctx  context.Context
	src  Source
	opts Options
	st   styles

	width, height int
	screen        screen
	modal         modal

	datasources picker
	services    picker
	types       picker
	ds          source.Datasource
	typeList    []source.ProfileType
	profileType source.ProfileType
	expr        string
	rangeIdx    int
	// startQuery is set when the start options name a query to load as
	// soon as the datasource's profile types are known.
	startQuery bool

	flame    *profile.Flame
	nav      profile.Nav
	scroll   int
	link     string
	took     time.Duration
	timeline source.Timeline
	colour   colourMode
	search   profile.Search
	match    []bool
	table    bool
	sortBy   profile.SortKey
	tableCur int
	tableOff int
	// top caches the top-functions table, which costs a walk of every
	// node, for the zoom root and sort order it was built for.
	top    []profile.Func
	topFor topKey

	input   textinput.Model
	spin    spinner.Model
	loading map[string]bool
	reqID   int
	err     error
	status  string
	statusN int
}

// New returns the explorer model.
func New(ctx context.Context, src Source, opts Options) *Model {
	in := textinput.New()
	in.Prompt = ""
	in.ShowSuggestions = true
	m := &Model{
		ctx:         ctx,
		src:         src,
		opts:        opts,
		st:          newStyles(true),
		width:       100,
		height:      30,
		datasources: newPicker("datasources"),
		services:    newPicker("services"),
		types:       newPicker("profile types"),
		expr:        opts.Expr,
		rangeIdx:    rangeIndex(opts.Since),
		input:       in,
		spin:        spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		loading:     map[string]bool{},
	}
	m.applyInputStyles()
	if opts.ProfileType != "" {
		m.profileType = source.ProfileType{ID: opts.ProfileType}
	}
	if opts.Datasource != "" {
		m.ds = source.Datasource{UID: opts.Datasource, Name: opts.Datasource}
		m.screen = screenServices
		m.startQuery = opts.Expr != ""
	}
	return m
}

func rangeIndex(since string) int {
	if i := slices.Index(source.Ranges, since); i >= 0 {
		return i
	}
	return slices.Index(source.Ranges, "1h")
}

func (m *Model) since() string { return source.Ranges[m.rangeIdx] }

// ── messages ────────────────────────────────────────────────────────────────

type datasourcesMsg struct {
	items []source.Datasource
	err   error
}

type typesMsg struct {
	ds    string
	items []source.ProfileType
	err   error
}

type servicesMsg struct {
	ds, since string
	names     []string
	err       error
}

type flameMsg struct {
	id    int
	flame *profile.Flame
	link  string
	took  time.Duration
	err   error
}

type timelineMsg struct {
	id       int
	timeline source.Timeline
	err      error
}

type statusMsg struct {
	text string
	err  error
}

type clearStatusMsg struct{ n int }

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spin.Tick, tea.RequestBackgroundColor}
	if m.ds.UID == "" {
		m.loading["datasources"] = true
		cmds = append(cmds, m.loadDatasources())
	} else {
		cmds = append(cmds, m.loadDatasource()...)
	}
	return tea.Batch(cmds...)
}

func (m *Model) loadDatasources() tea.Cmd {
	return func() tea.Msg {
		items, err := m.src.Datasources(m.ctx)
		return datasourcesMsg{items: items, err: err}
	}
}

// loadDatasource fetches what the services screen needs for m.ds.
func (m *Model) loadDatasource() []tea.Cmd {
	m.loading["services"], m.loading["types"] = true, true
	m.services.loading = true
	return []tea.Cmd{m.loadTypes(), m.loadServices()}
}

func (m *Model) loadTypes() tea.Cmd {
	ds, since := m.ds.UID, m.since()
	return func() tea.Msg {
		items, err := m.src.ProfileTypes(m.ctx, ds, since)
		return typesMsg{ds: ds, items: items, err: err}
	}
}

func (m *Model) loadServices() tea.Cmd {
	ds, since := m.ds.UID, m.since()
	return func() tea.Msg {
		names, err := m.src.Services(m.ctx, ds, since)
		return servicesMsg{ds: ds, since: since, names: names, err: err}
	}
}

// query fetches the flamegraph and its timeline for the current selection.
// reqID rises on every request, so a slow response cannot replace a newer
// one.
func (m *Model) query() tea.Cmd {
	if m.expr == "" || m.profileType.ID == "" {
		return nil
	}
	m.reqID++
	id := m.reqID
	q := source.Query{Datasource: m.ds.UID, Expr: m.expr, ProfileType: m.profileType, Since: m.since()}
	m.loading["profile"] = true
	m.err = nil
	m.screen = screenFlame
	return tea.Batch(
		func() tea.Msg {
			started := time.Now()
			f, link, err := m.src.Flamegraph(m.ctx, q)
			return flameMsg{id: id, flame: f, link: link, took: time.Since(started), err: err}
		},
		func() tea.Msg {
			t, err := m.src.Timeline(m.ctx, q)
			return timelineMsg{id: id, timeline: t, err: err}
		},
	)
}

func (m *Model) setStatus(text string) tea.Cmd {
	m.status = text
	m.statusN++
	n := m.statusN
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return clearStatusMsg{n} })
}

// ── update ──────────────────────────────────────────────────────────────────

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.nav.Width = msg.Width
		m.input.SetWidth(max(10, msg.Width-48))
		m.keepSelectionVisible()
		return m, nil

	case tea.BackgroundColorMsg:
		m.st = newStyles(msg.IsDark())
		m.applyInputStyles()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case datasourcesMsg:
		delete(m.loading, "datasources")
		if msg.err != nil {
			m.err = msg.err
			m.datasources.setItems(nil)
			return m, nil
		}
		items := make([]item, 0, len(msg.items))
		for _, d := range msg.items {
			it := item{Title: d.Name, Key: d.UID}
			if d.UID != d.Name {
				it.Detail = d.UID
			}
			items = append(items, it)
		}
		m.datasources.setItems(items)
		// One datasource is not a choice.
		if len(msg.items) == 1 {
			return m, m.chooseDatasource(msg.items[0])
		}
		return m, nil

	case typesMsg:
		if msg.ds != m.ds.UID {
			return m, nil
		}
		delete(m.loading, "types")
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		if err := m.setTypes(msg.items); err != nil {
			m.err = err
			m.startQuery = false
			return m, nil
		}
		if m.startQuery {
			m.startQuery = false
			return m, m.query()
		}
		return m, nil

	case servicesMsg:
		if msg.ds != m.ds.UID || msg.since != m.since() {
			return m, nil
		}
		delete(m.loading, "services")
		if msg.err != nil {
			m.err = msg.err
			m.services.setItems(nil)
			return m, nil
		}
		selected, _ := m.services.selected()
		items := make([]item, 0, len(msg.names))
		for _, n := range msg.names {
			items = append(items, item{Title: n})
		}
		m.services.setItems(items)
		m.services.selectKey(selected.key())
		m.input.SetSuggestions(selectorSuggestions(msg.names))
		return m, nil

	case flameMsg:
		if msg.id != m.reqID {
			return m, nil
		}
		delete(m.loading, "profile")
		m.took = msg.took
		if msg.err != nil {
			m.err = msg.err
			if errors.Is(msg.err, profile.ErrNoData) {
				m.flame = nil
			}
			return m, nil
		}
		m.setFlame(msg.flame)
		m.link = msg.link
		return m, nil

	case timelineMsg:
		if msg.id != m.reqID {
			return m, nil
		}
		// The timeline is decoration: a failure leaves it blank rather than
		// covering the flamegraph with an error.
		m.timeline = msg.timeline
		if msg.err != nil {
			m.timeline = source.Timeline{}
		}
		return m, nil

	case statusMsg:
		if msg.err != nil {
			return m, m.setStatus("✗ " + msg.err.Error())
		}
		return m, m.setStatus(msg.text)

	case clearStatusMsg:
		if msg.n == m.statusN {
			m.status = ""
		}
		return m, nil

	case tea.MouseClickMsg:
		m.click(msg.Mouse())
		return m, nil

	case tea.MouseWheelMsg:
		m.wheel(msg.Mouse())
		return m, nil

	case tea.PasteMsg:
		if m.modal == modalSelector || m.modal == modalSearch {
			return m.updateInput(msg)
		}
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	if m.modal == modalSelector || m.modal == modalSearch {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func selectorSuggestions(services []string) []string {
	out := make([]string, 0, len(services))
	for _, s := range services {
		out = append(out, fmt.Sprintf("{service_name=%q}", s))
	}
	return out
}

// setTypes keeps the current profile type if the datasource still has it,
// else falls back to CPU. A type named in the start options that the
// datasource lacks is an error, rather than silently showing another.
func (m *Model) setTypes(types []source.ProfileType) error {
	m.typeList = types
	pt, err := source.ResolveType(types, m.profileType.ID)
	if err != nil {
		pt, _ = source.ResolveType(types, "")
	}
	m.profileType = pt
	m.fillTypes()
	if err != nil && m.startQuery {
		return err
	}
	return nil
}

func (m *Model) fillTypes() {
	types := m.typeList
	items := make([]item, 0, len(types))
	for _, t := range types {
		items = append(items, item{Title: t.Short(), Detail: t.ID, Key: t.ID})
	}
	m.types.setItems(items)
	m.types.selectKey(m.profileType.ID)
}

func (m *Model) setFlame(f *profile.Flame) {
	// Keep the user's place across a reload of the same function.
	var keep string
	if m.flame != nil {
		if fr, ok := m.nav.Selected(m.flame); ok {
			keep = m.flame.Name(fr)
		}
	}
	m.flame = f
	m.nav = profile.NewNav(f, m.width)
	m.scroll = 0
	m.tableCur, m.tableOff = 0, 0
	if keep != "" {
		if p, ok := profile.Hottest(f, keep); ok && p.Level > 0 {
			m.nav.Select(f, p)
		}
	}
	m.refreshSearch()
	m.keepSelectionVisible()
}

func (m *Model) chooseDatasource(d source.Datasource) tea.Cmd {
	m.ds = d
	m.screen = screenServices
	m.err = nil
	m.services = newPicker("services")
	return tea.Batch(m.loadDatasource()...)
}

func (m *Model) chooseService(name string) tea.Cmd {
	m.expr = fmt.Sprintf("{service_name=%q}", name)
	m.flame = nil
	m.search = profile.Search{}
	m.match = nil
	return m.query()
}

func (m *Model) shiftRange(delta int) tea.Cmd {
	next := max(0, min(m.rangeIdx+delta, len(source.Ranges)-1))
	if next == m.rangeIdx {
		return m.setStatus("range is already " + m.since())
	}
	m.rangeIdx = next
	if m.screen == screenFlame {
		return m.query()
	}
	cmds := m.loadDatasource()
	return tea.Batch(cmds...)
}

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.modal {
	case modalHelp:
		m.modal = modalNone
		return m, nil
	case modalTypes:
		return m, m.handleTypesKey(msg)
	case modalSelector, modalSearch:
		return m.handleInputKey(msg)
	}
	switch m.screen {
	case screenDatasources:
		return m, m.handleDatasourceKey(msg)
	case screenServices:
		return m, m.handleServiceKey(msg)
	default:
		return m, m.handleFlameKey(msg)
	}
}

// pickerHelp reports whether a key asks for help in a list. ? is filter
// input once the user has started typing.
func pickerHelp(msg tea.KeyPressMsg, p *picker) bool {
	return key.Matches(msg, listKeys.Help) || (msg.String() == "?" && p.filter == "")
}

func (m *Model) handleDatasourceKey(msg tea.KeyPressMsg) tea.Cmd {
	p := &m.datasources
	switch {
	case pickerHelp(msg, p):
		m.modal = modalHelp
	case key.Matches(msg, listKeys.Choose):
		if it, ok := p.selected(); ok {
			return m.chooseDatasource(source.Datasource{UID: it.Key, Name: it.Title})
		}
	case key.Matches(msg, listKeys.Back):
		if p.filter != "" {
			p.filter = ""
			p.refilter()
			return nil
		}
		return tea.Quit
	case key.Matches(msg, listKeys.Reload):
		m.err = nil
		m.datasources = newPicker("datasources")
		return m.loadDatasources()
	default:
		p.update(msg)
	}
	return nil
}

func (m *Model) handleServiceKey(msg tea.KeyPressMsg) tea.Cmd {
	p := &m.services
	switch {
	case pickerHelp(msg, p):
		m.modal = modalHelp
	case key.Matches(msg, listKeys.Choose):
		if it, ok := p.selected(); ok {
			return m.chooseService(it.Title)
		}
	case key.Matches(msg, listKeys.Back):
		switch {
		case p.filter != "":
			p.filter = ""
			p.refilter()
		case m.flame != nil:
			m.screen = screenFlame
		case len(m.datasources.items) > 1:
			m.screen = screenDatasources
			m.err = nil
		default:
			return tea.Quit
		}
	case key.Matches(msg, listKeys.ProfileType):
		m.openTypes()
	case key.Matches(msg, listKeys.Range):
		return m.shiftRange(1)
	case key.Matches(msg, listKeys.RangeBack):
		return m.shiftRange(-1)
	case key.Matches(msg, listKeys.Selector):
		return m.openInput(modalSelector, m.selectorDraft())
	case key.Matches(msg, listKeys.Reload):
		m.err = nil
		return tea.Batch(m.loadDatasource()...)
	default:
		p.update(msg)
	}
	return nil
}

func (m *Model) selectorDraft() string {
	if m.expr != "" {
		return m.expr
	}
	if it, ok := m.services.selected(); ok {
		return fmt.Sprintf("{service_name=%q}", it.Title)
	}
	return "{}"
}

func (m *Model) openTypes() {
	if len(m.typeList) == 0 {
		return
	}
	m.modal = modalTypes
	m.types.filter = ""
	m.types.refilter()
	m.types.selectKey(m.profileType.ID)
}

func (m *Model) handleTypesKey(msg tea.KeyPressMsg) tea.Cmd {
	p := &m.types
	switch {
	case key.Matches(msg, listKeys.Back):
		if p.filter != "" {
			p.filter = ""
			p.refilter()
			return nil
		}
		m.modal = modalNone
	case key.Matches(msg, listKeys.Choose):
		m.modal = modalNone
		it, ok := p.selected()
		if !ok || it.Key == m.profileType.ID {
			return nil
		}
		for _, t := range m.typeList {
			if t.ID == it.Key {
				m.profileType = t
			}
		}
		if m.screen == screenFlame {
			return m.query()
		}
	default:
		p.update(msg)
	}
	return nil
}

func (m *Model) openInput(o modal, value string) tea.Cmd {
	m.modal = o
	m.input.SetValue(value)
	m.input.CursorEnd()
	if o == modalSearch {
		m.input.Placeholder = "function name"
	} else {
		m.input.Placeholder = `{service_name="..."}`
	}
	return m.input.Focus()
}

func (m *Model) handleInputKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.modal == modalSearch {
			m.search, m.match = profile.Search{}, nil
		}
		m.modal = modalNone
		m.input.Blur()
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.input.Value())
		o := m.modal
		m.modal = modalNone
		m.input.Blur()
		if o == modalSearch {
			m.setSearch(value)
			m.jumpToMatch(1)
			return m, nil
		}
		if value == "" {
			return m, nil
		}
		m.expr = value
		m.flame = nil
		return m, m.query()
	}
	return m.updateInput(msg)
}

func (m *Model) updateInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.modal == modalSearch {
		// Search as you type, so the graph lights up before enter.
		m.setSearch(strings.TrimSpace(m.input.Value()))
	}
	return m, cmd
}

func (m *Model) handleFlameKey(msg tea.KeyPressMsg) tea.Cmd {
	k := graphKeys
	switch {
	case key.Matches(msg, k.Quit):
		return tea.Quit
	case key.Matches(msg, k.Help):
		m.modal = modalHelp
		return nil
	case key.Matches(msg, k.Services):
		m.screen = screenServices
		return nil
	case key.Matches(msg, k.ProfileType):
		m.openTypes()
		return nil
	case key.Matches(msg, k.Range):
		return m.shiftRange(1)
	case key.Matches(msg, k.RangeBack):
		return m.shiftRange(-1)
	case key.Matches(msg, k.Selector):
		return m.openInput(modalSelector, m.expr)
	case key.Matches(msg, k.Reload):
		return m.query()
	}

	if m.flame == nil {
		if key.Matches(msg, k.ZoomOut) {
			m.screen = screenServices
		}
		return nil
	}
	f := m.flame
	if m.table {
		if m.handleTableKey(msg) {
			return nil
		}
	}
	switch {
	case key.Matches(msg, k.Left):
		m.nav.Left(f)
	case key.Matches(msg, k.Right):
		m.nav.Right(f)
	case key.Matches(msg, k.Up):
		m.nav.Up(f)
	case key.Matches(msg, k.Down):
		m.nav.Down(f)
	case key.Matches(msg, k.ZoomIn):
		m.zoomIn()
	case key.Matches(msg, k.ZoomOut):
		if m.search.Term != "" && m.modal == modalNone && !m.nav.Zoomed() {
			m.search, m.match = profile.Search{}, nil
			return nil
		}
		if !m.nav.ZoomOut(f) {
			m.screen = screenServices
			return nil
		}
		m.scroll = 0
		m.refreshSearch()
	case key.Matches(msg, k.Reset):
		m.nav.Reset(f)
		m.scroll = 0
		m.refreshSearch()
	case key.Matches(msg, k.ScrollUp):
		m.scroll = max(0, m.scroll-m.flameHeight()/2)
		return nil
	case key.Matches(msg, k.ScrollDown):
		m.scroll = min(m.maxScroll(), m.scroll+m.flameHeight()/2)
		return nil
	case key.Matches(msg, k.Search):
		return m.openInput(modalSearch, m.search.Term)
	case key.Matches(msg, k.Next):
		m.jumpToMatch(1)
	case key.Matches(msg, k.Prev):
		m.jumpToMatch(-1)
	case key.Matches(msg, k.Table):
		m.table = !m.table
		m.tableCur, m.tableOff = 0, 0
		return nil
	case key.Matches(msg, k.Colour):
		m.colour = 1 - m.colour
		return m.setStatus("colour by " + m.colour.String())
	case key.Matches(msg, k.Copy):
		if fr, ok := m.nav.Selected(f); ok {
			name := f.Name(fr)
			return tea.Batch(tea.SetClipboard(name), m.setStatus("copied "+name))
		}
	case key.Matches(msg, k.Open):
		return m.openLink()
	}
	m.keepSelectionVisible()
	return nil
}

// handleTableKey reports whether the top-functions table used the key.
func (m *Model) handleTableKey(msg tea.KeyPressMsg) bool {
	k := graphKeys
	rows := m.topRows()
	switch {
	case key.Matches(msg, k.Up):
		m.tableCur = max(0, m.tableCur-1)
	case key.Matches(msg, k.Down):
		m.tableCur = max(0, min(m.tableCur+1, len(rows)-1))
	case key.Matches(msg, k.ScrollUp):
		m.tableCur = max(0, m.tableCur-m.flameHeight())
	case key.Matches(msg, k.ScrollDown):
		m.tableCur = max(0, min(m.tableCur+m.flameHeight(), len(rows)-1))
	case key.Matches(msg, k.Sort):
		m.sortBy = 1 - m.sortBy
		m.tableCur, m.tableOff = 0, 0
	case key.Matches(msg, k.ZoomIn):
		if m.tableCur < len(rows) {
			if p, ok := profile.Hottest(m.flame, rows[m.tableCur].Name); ok {
				m.nav.Select(m.flame, p)
				m.table = false
				m.refreshSearch()
				m.keepSelectionVisible()
			}
		}
	case key.Matches(msg, k.ZoomOut), key.Matches(msg, k.Left), key.Matches(msg, k.Right):
		m.table = false
	default:
		return false
	}
	return true
}

func (m *Model) openLink() tea.Cmd {
	if m.link == "" {
		return m.setStatus("no Grafana link for this query")
	}
	link, open := m.link, m.opts.OpenURL
	if open == nil {
		return m.setStatus(link)
	}
	return func() tea.Msg {
		if err := open(link); err != nil {
			return statusMsg{err: fmt.Errorf("open browser: %w", err)}
		}
		return statusMsg{text: "opened in Profiles Drilldown"}
	}
}

func (m *Model) setSearch(term string) {
	if term == m.search.Term && (term == "" || m.match != nil) {
		return
	}
	m.search = profile.Search{Term: term}
	m.refreshSearch()
}

// refreshSearch recomputes matches, which depend on the zoom root.
func (m *Model) refreshSearch() {
	if m.flame == nil || m.search.Term == "" {
		m.match = nil
		return
	}
	m.search = profile.Find(m.flame, &m.nav, m.search.Term)
	term := strings.ToLower(m.search.Term)
	m.match = make([]bool, len(m.flame.Names))
	for i, n := range m.flame.Names {
		m.match[i] = strings.Contains(strings.ToLower(n), term)
	}
}

// jumpToMatch moves the selection to the next visible match in reading
// order: root first, then left to right.
func (m *Model) jumpToMatch(dir int) {
	if m.flame == nil {
		return
	}
	var visible []profile.Pos
	for _, p := range m.search.Matches {
		if fr, _ := m.flame.Frame(p); m.nav.Visible(m.flame, fr) {
			visible = append(visible, p)
		}
	}
	if len(visible) == 0 {
		return
	}
	cur := slices.Index(visible, m.nav.Sel)
	next := 0
	switch {
	case cur >= 0:
		next = (cur + dir + len(visible)) % len(visible)
	case dir < 0:
		next = len(visible) - 1
	}
	m.nav.Sel = visible[next]
	m.keepSelectionVisible()
}

func (m *Model) matchIndex() int {
	return slices.Index(m.search.Matches, m.nav.Sel)
}

type topKey struct {
	flame *profile.Flame
	root  profile.Pos
	sort  profile.SortKey
}

func (m *Model) topRows() []profile.Func {
	if m.flame == nil {
		return nil
	}
	k := topKey{m.flame, m.nav.Root, m.sortBy}
	if m.top == nil || m.topFor != k {
		m.top, m.topFor = profile.TopFuncs(m.flame, &m.nav, m.sortBy, 500), k
	}
	return m.top
}

func (m *Model) maxScroll() int {
	if m.flame == nil {
		return 0
	}
	return max(0, len(m.flame.Levels)-m.nav.Root.Level-m.flameHeight())
}

func (m *Model) keepSelectionVisible() {
	if m.flame == nil {
		return
	}
	row := m.nav.Sel.Level - m.nav.Root.Level
	h := m.flameHeight()
	if row < m.scroll {
		m.scroll = row
	}
	if row >= m.scroll+h {
		m.scroll = row - h + 1
	}
	m.scroll = max(0, min(m.scroll, m.maxScroll()))
}

func (m *Model) click(mouse tea.Mouse) {
	if m.screen != screenFlame || m.modal != modalNone || m.flame == nil || m.table {
		return
	}
	row := mouse.Y - flameTop
	if row < 0 || row >= m.flameHeight() {
		return
	}
	prev := m.nav.Sel
	if !m.nav.Click(m.flame, mouse.X, row+m.scroll) {
		return
	}
	// Clicking the selected frame again zooms into it.
	if m.nav.Sel == prev {
		m.zoomIn()
	}
}

// zoomIn fills the view with the selected frame and selects its hottest
// callee, so enter repeatedly walks down the hot path.
func (m *Model) zoomIn() {
	m.nav.ZoomIn(m.flame)
	m.nav.Down(m.flame)
	m.scroll = 0
	m.refreshSearch()
	m.keepSelectionVisible()
}

func (m *Model) wheel(mouse tea.Mouse) {
	switch {
	case m.screen != screenFlame || m.flame == nil || m.modal != modalNone:
	case m.table && mouse.Button == tea.MouseWheelUp:
		m.tableCur = max(0, m.tableCur-3)
	case m.table && mouse.Button == tea.MouseWheelDown:
		m.tableCur = max(0, min(m.tableCur+3, len(m.topRows())-1))
	case mouse.Button == tea.MouseWheelUp:
		m.scroll = max(0, m.scroll-3)
	case mouse.Button == tea.MouseWheelDown:
		m.scroll = min(m.maxScroll(), m.scroll+3)
	}
}
