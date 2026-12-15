package source_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/grafana/gcx/extsdk"

	"github.com/dafydd-t/profile-explorer/internal/source"
)

// fakeGCX answers gcx commands by their first three arguments.
type fakeGCX struct {
	results map[string]*extsdk.Result
	calls   [][]string
}

func (f *fakeGCX) Execute(_ context.Context, req extsdk.Request) (*extsdk.Result, error) {
	f.calls = append(f.calls, req.Args)
	key := strings.Join(req.Args[:min(3, len(req.Args))], " ")
	if r, ok := f.results[key]; ok {
		return r, nil
	}
	return &extsdk.Result{ExitCode: 1, Stderr: []byte("Error: unknown command " + key)}, nil
}

func ok(stdout string) *extsdk.Result { return &extsdk.Result{Stdout: []byte(stdout)} }

func TestDatasourcesKeepsProfilingOnly(t *testing.T) {
	fake := &fakeGCX{results: map[string]*extsdk.Result{
		"datasources list --output": ok(`{"datasources":[
			{"uid":"prom","name":"Prometheus","type":"prometheus"},
			{"uid":"pyro","name":"Profiles","type":"grafana-pyroscope-datasource"},
			{"uid":"old","name":"Phlare","type":"phlare"}]}`),
	}}
	got, err := (&source.GCX{Runner: fake}).Datasources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].UID != "pyro" || got[1].UID != "old" {
		t.Errorf("got %+v", got)
	}
}

func TestFlamegraphReadsTheDrilldownLink(t *testing.T) {
	fake := &fakeGCX{results: map[string]*extsdk.Result{
		"datasources pyroscope query": {
			Stdout: []byte(`{"flamegraph":{"names":["total","main"],"levels":[{"values":["0","10","0","0"]},{"values":["0","10","10","1"]}],"total":"10"}}`),
			Stderr: []byte("ℹ Profiles Drilldown link: https://stack.example/a/grafana-pyroscope-app/explore?x=1\n"),
		},
	}}
	q := source.Query{Datasource: "pyro", Expr: `{service_name="api"}`, ProfileType: source.ProfileType{ID: "cpu", SampleUnit: "nanoseconds"}, Since: "1h"}
	f, link, err := (&source.GCX{Runner: fake}).Flamegraph(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if f.Total != 10 || f.Unit != "nanoseconds" {
		t.Errorf("flame: total %d unit %q", f.Total, f.Unit)
	}
	if link != "https://stack.example/a/grafana-pyroscope-app/explore?x=1" {
		t.Errorf("link: %q", link)
	}
	args := fake.calls[0]
	for _, want := range []string{"--max-nodes", "--drilldown-link", "--output"} {
		if !slices.Contains(args, want) {
			t.Errorf("query args %v lack %s", args, want)
		}
	}
}

func TestErrorsKeepTheDetailLine(t *testing.T) {
	fake := &fakeGCX{results: map[string]*extsdk.Result{
		"datasources pyroscope labels": {ExitCode: 1, Stderr: []byte(
			"Error: Resource not found\n│\n│ Datasource \"nope\" not found\n│\n├─ Suggestions:\n│ • List available datasources\n")},
	}}
	_, err := (&source.GCX{Runner: fake}).Services(context.Background(), "nope", "1h")
	if err == nil || err.Error() != `Resource not found: Datasource "nope" not found` {
		t.Errorf("got %v", err)
	}
}

func TestTimelineSumsSeriesAndAveragesGauges(t *testing.T) {
	fake := &fakeGCX{results: map[string]*extsdk.Result{
		"datasources pyroscope metrics": ok(`{"stepSeconds":15,"series":[
			{"points":[{"value":1,"timestamp":2000},{"value":2,"timestamp":1000}]},
			{"points":[{"value":10,"timestamp":1000}]}]}`),
	}}
	g := &source.GCX{Runner: fake}
	q := source.Query{Expr: "{}", ProfileType: source.ProfileType{Name: "memory", SampleType: "inuse_space"}, Since: "1h"}
	tl, err := g.Timeline(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tl.Values, []float64{12, 1}) || !tl.Gauge || tl.Step.Seconds() != 15 {
		t.Errorf("got %+v", tl)
	}
	if !slices.Contains(fake.calls[0], "average") {
		t.Errorf("gauge timeline should average: %v", fake.calls[0])
	}
}

func TestResolveType(t *testing.T) {
	types := []source.ProfileType{
		{ID: "memory:alloc_space:bytes:space:bytes"},
		{ID: "memory:inuse_space:bytes:space:bytes"},
		{ID: "process_cpu:cpu:nanoseconds:cpu:nanoseconds"},
	}
	for want, id := range map[string]string{
		"":                                     "process_cpu:cpu:nanoseconds:cpu:nanoseconds",
		"inuse_space":                          "memory:inuse_space:bytes:space:bytes",
		"memory:alloc_space:bytes:space:bytes": "memory:alloc_space:bytes:space:bytes",
	} {
		got, err := source.ResolveType(types, want)
		if err != nil || got.ID != id {
			t.Errorf("ResolveType(%q): got %q, %v", want, got.ID, err)
		}
	}
	if _, err := source.ResolveType(types, "space"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("ambiguous: %v", err)
	}
	if _, err := source.ResolveType(types, "wall"); err == nil {
		t.Error("no match should be an error")
	}
}

func TestParseRange(t *testing.T) {
	for _, r := range source.Ranges {
		if _, err := source.ParseRange(r); err != nil {
			t.Errorf("ParseRange(%q): %v", r, err)
		}
	}
	if _, err := source.ParseRange("soon"); err == nil {
		t.Error("ParseRange accepted nonsense")
	}
}
