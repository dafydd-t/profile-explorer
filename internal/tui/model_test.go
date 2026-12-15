package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dafydd-t/profile-explorer/internal/profile"
	"github.com/dafydd-t/profile-explorer/internal/source"
)

const flameJSON = `{"flamegraph":{"names":["total","main.main","main.work","runtime.mallocgc","main.idle"],"levels":[
	{"values":["0","100","0","0"]},
	{"values":["0","100","0","1"]},
	{"values":["0","70","40","2","0","30","30","4"]},
	{"values":["0","30","30","3"]}],"total":"100","maxSelf":"40"}}`

type fakeSource struct {
	datasources []source.Datasource
	flameErr    error
	queries     []source.Query
}

func (f *fakeSource) Datasources(context.Context) ([]source.Datasource, error) {
	return f.datasources, nil
}

func (f *fakeSource) ProfileTypes(context.Context, string, string) ([]source.ProfileType, error) {
	return []source.ProfileType{
		{ID: "memory:inuse_space:bytes:space:bytes", Name: "memory", SampleType: "inuse_space", SampleUnit: "bytes"},
		{ID: "process_cpu:cpu:nanoseconds:cpu:nanoseconds", Name: "process_cpu", SampleType: "cpu", SampleUnit: "nanoseconds"},
	}, nil
}

func (f *fakeSource) Services(context.Context, string, string) ([]string, error) {
	return []string{"ns/api", "ns/checkout", "ns/worker"}, nil
}

func (f *fakeSource) Flamegraph(_ context.Context, q source.Query) (*profile.Flame, string, error) {
	f.queries = append(f.queries, q)
	if f.flameErr != nil {
		return nil, "", f.flameErr
	}
	fl, err := profile.Parse([]byte(flameJSON), q.ProfileType.SampleUnit)
	return fl, "https://stack.example/drilldown", err
}

func (f *fakeSource) Timeline(context.Context, source.Query) (source.Timeline, error) {
	return source.Timeline{Step: 15 * time.Second, Values: []float64{15e9, 30e9}}, nil
}

// run executes a command and feeds its messages back into the model, the
// way the Bubble Tea runtime would. Commands that block, such as timers,
// are dropped.
func run(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(50 * time.Millisecond):
		return
	}
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(t, m, c)
		}
	case nil:
	default:
		_, next := m.Update(msg)
		run(t, m, next)
	}
}

func press(t *testing.T, m *Model, keys ...string) {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		default:
			msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
		}
		_, cmd := m.Update(msg)
		run(t, m, cmd)
	}
}

func start(t *testing.T, src *fakeSource, opts Options) *Model {
	t.Helper()
	m := New(context.Background(), src, opts)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	run(t, m, m.Init())
	return m
}

func rendered(m *Model) string { return ansi.Strip(m.View().Content) }

func TestPickDatasourceThenService(t *testing.T) {
	src := &fakeSource{datasources: []source.Datasource{{UID: "a", Name: "profiles-a"}, {UID: "b", Name: "profiles-b"}}}
	m := start(t, src, Options{Context: "dev"})
	if m.screen != screenDatasources || !strings.Contains(rendered(m), "profiles-b") {
		t.Fatalf("want the datasource list:\n%s", rendered(m))
	}
	press(t, m, "down", "enter")
	if m.ds.UID != "b" || m.screen != screenServices {
		t.Fatalf("got datasource %q on screen %d", m.ds.UID, m.screen)
	}
	press(t, m, "c", "h", "k", "enter")
	if len(src.queries) != 1 || src.queries[0].Expr != `{service_name="ns/checkout"}` {
		t.Fatalf("queries: %+v", src.queries)
	}
	if got := src.queries[0].ProfileType.ID; got != "process_cpu:cpu:nanoseconds:cpu:nanoseconds" {
		t.Errorf("default type: %q", got)
	}
	out := rendered(m)
	for _, want := range []string{"ns/checkout", "main.work", "avg 1.50 cores", "process_cpu:cpu"} {
		if !strings.Contains(out, want) {
			t.Errorf("flame screen lacks %q:\n%s", want, out)
		}
	}
}

func TestSingleDatasourceIsSkipped(t *testing.T) {
	src := &fakeSource{datasources: []source.Datasource{{UID: "only", Name: "only"}}}
	m := start(t, src, Options{})
	if m.screen != screenServices || m.ds.UID != "only" {
		t.Errorf("screen %d datasource %q", m.screen, m.ds.UID)
	}
}

func TestStartOptionsLoadStraightAway(t *testing.T) {
	src := &fakeSource{}
	m := start(t, src, Options{Datasource: "pyro", Expr: `{service_name="ns/api"}`, ProfileType: "inuse_space"})
	if m.screen != screenFlame || m.flame == nil {
		t.Fatalf("screen %d, flame %v", m.screen, m.flame)
	}
	if got := src.queries[0].ProfileType.ID; got != "memory:inuse_space:bytes:space:bytes" {
		t.Errorf("type: %q", got)
	}
}

func TestUnknownStartTypeIsAnError(t *testing.T) {
	m := start(t, &fakeSource{}, Options{Datasource: "pyro", Expr: "{}", ProfileType: "wall"})
	if m.err == nil || !strings.Contains(rendered(m), "no profile type matches") {
		t.Errorf("want an error:\n%s", rendered(m))
	}
}

func TestFlameNavigationZoomAndSearch(t *testing.T) {
	m := start(t, &fakeSource{}, Options{Datasource: "pyro", Expr: "{}"})
	f := m.flame
	sel := func() string { fr, _ := m.nav.Selected(f); return f.Name(fr) }
	if sel() != "main.main" {
		t.Fatalf("start selection: %s", sel())
	}
	press(t, m, "j")
	if sel() != "main.work" {
		t.Fatalf("j: %s", sel())
	}
	press(t, m, "enter")
	if !m.nav.Zoomed() || sel() != "runtime.mallocgc" {
		t.Fatalf("enter should zoom and select the hottest callee, got %s", sel())
	}
	if !strings.Contains(rendered(m), "zoom") {
		t.Errorf("header should show the zoom")
	}
	press(t, m, "esc", "esc")
	if m.nav.Zoomed() {
		t.Fatal("esc should zoom out")
	}

	press(t, m, "/", "i", "d", "l", "e", "enter")
	if sel() != "main.idle" || len(m.search.Matches) != 1 {
		t.Fatalf("search: selected %s, %d matches", sel(), len(m.search.Matches))
	}
	if !strings.Contains(rendered(m), "1/1 matches · 30%") {
		t.Errorf("search summary:\n%s", rendered(m))
	}
	press(t, m, "esc")
	if m.search.Term != "" {
		t.Error("esc should clear the search")
	}
}

func TestTopTableJumpsToFunction(t *testing.T) {
	m := start(t, &fakeSource{}, Options{Datasource: "pyro", Expr: "{}"})
	press(t, m, "tab")
	if !m.table || !strings.Contains(rendered(m), "self ↓") {
		t.Fatalf("want the table:\n%s", rendered(m))
	}
	press(t, m, "j", "enter") // second heaviest by self: main.idle (30) after main.work (40)
	fr, _ := m.nav.Selected(m.flame)
	if m.table || m.flame.Name(fr) != "main.idle" {
		t.Errorf("table: %v, selected %s", m.table, m.flame.Name(fr))
	}
}

func TestEmptyProfileExplainsItself(t *testing.T) {
	src := &fakeSource{flameErr: profile.ErrNoData}
	m := start(t, src, Options{Datasource: "pyro", Expr: `{service_name="ns/api"}`})
	out := rendered(m)
	if !strings.Contains(out, "No profile data") || !strings.Contains(out, "t longer range") {
		t.Errorf("empty state:\n%s", out)
	}
	press(t, m, "t")
	if len(src.queries) != 2 || src.queries[1].Since != "3h" {
		t.Errorf("t should rerun over a longer range: %+v", src.queries)
	}
}

func TestQueryErrorsShowInline(t *testing.T) {
	m := start(t, &fakeSource{flameErr: errors.New("permission denied")}, Options{Datasource: "pyro", Expr: "{}"})
	if !strings.Contains(rendered(m), "permission denied") {
		t.Errorf("error:\n%s", rendered(m))
	}
}

func TestViewFitsTheTerminal(t *testing.T) {
	m := start(t, &fakeSource{}, Options{Datasource: "pyro", Expr: "{}"})
	for _, size := range [][2]int{{60, 15}, {100, 30}, {200, 60}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, view := range []string{"", "tab", "?"} {
			if view != "" {
				press(t, m, view)
			}
			lines := strings.Split(m.View().Content, "\n")
			if len(lines) != size[1] {
				t.Errorf("%dx%d %q: %d lines", size[0], size[1], view, len(lines))
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("%dx%d %q: line %d is %d wide", size[0], size[1], view, i, w)
				}
			}
			if view == "?" {
				press(t, m, "x")
			}
		}
		press(t, m, "tab")
	}
}

func TestLabelCandidates(t *testing.T) {
	tests := []struct {
		name  string
		width int
		want  string
	}{
		{"github.com/x/y/pkg.(*T).Method", 40, " github.com/x/y/pkg.(*T).Method"},
		{"github.com/x/y/pkg.(*T).Method", 20, " pkg.(*T).Method"},
		{"github.com/x/y/pkg.(*T).Method", 8, " Method"},
		{"github.com/x/y/pkg.Serve.func1.2", 16, " Serve.func1.2"},
		{"github.com/x/y/pkg.(*T).Method", 5, " Met…"},
	}
	for _, tc := range tests {
		got := strings.TrimRight(fitLabel(tc.name, tc.width), " ")
		if got != strings.TrimRight(tc.want, " ") {
			t.Errorf("fitLabel(%q, %d): got %q, want %q", tc.name, tc.width, got, tc.want)
		}
		if w := ansi.StringWidth(fitLabel(tc.name, tc.width)); w != tc.width {
			t.Errorf("fitLabel(%q, %d) is %d wide", tc.name, tc.width, w)
		}
	}
}

// The palette must match @grafana/flamegraph, which keys it on MurmurHash3.
func TestPackageColoursMatchGrafana(t *testing.T) {
	if got := murmur3("hello"); got != 0x248bfa47 {
		t.Errorf("murmur3: got %#x", got)
	}
	for label, want := range map[string]string{
		"runtime.selectgo":                          "runtime.",
		"github.com/grafana/gcx/internal/query.Run": "github.com/grafana/gcx/internal/query.",
		"std::vec::Vec::push":                       "std",
		"total":                                     "total",
	} {
		if got := packageName(label); got != want {
			t.Errorf("packageName(%q): got %q, want %q", label, got, want)
		}
	}
}

func TestPickerFiltersFuzzily(t *testing.T) {
	p := newPicker("services")
	p.setItems([]item{{Title: "ns/api"}, {Title: "ns/checkout"}, {Title: "other/chk"}})
	for _, r := range "chk" {
		p.update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if p.len() != 2 {
		t.Fatalf("got %d matches", p.len())
	}
	p.update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if p.filter != "ch" {
		t.Errorf("backspace: %q", p.filter)
	}
}
