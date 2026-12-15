// Package source fetches profiles through the gcx that started the
// extension. It holds no credentials and speaks no Pyroscope API: every call
// is a `gcx datasources pyroscope ...` command, so gcx owns auth, context
// resolution and the wire format.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/grafana/gcx/extsdk"

	"github.com/dafydd-t/profile-explorer/internal/profile"
)

// MaxNodes caps the flamegraph the server builds. Below the cap the server
// merges the smallest nodes into one "other" frame; at 8192 that frame was
// 14% of a busy Go service, at 32768 it was gone, for the same latency.
const MaxNodes = 32768

// Runner runs gcx commands. *extsdk.GCX implements it.
type Runner interface {
	Execute(ctx context.Context, req extsdk.Request) (*extsdk.Result, error)
}

// GCX is a Source backed by gcx commands.
type GCX struct {
	Runner Runner
}

// Datasource is a Grafana datasource.
type Datasource struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// isProfiling matches on the plugin family, because Pyroscope's plugin ID
// has changed over time.
func (d Datasource) isProfiling() bool {
	t := strings.ToLower(d.Type)
	return strings.Contains(t, "pyroscope") || strings.Contains(t, "phlare")
}

// ProfileType is one profile type a datasource serves.
type ProfileType struct {
	ID         string `json:"ID"`
	Name       string `json:"name"`
	SampleType string `json:"sampleType"`
	SampleUnit string `json:"sampleUnit"`
}

// Short is the type's name and sample type, such as "memory:inuse_space".
func (p ProfileType) Short() string {
	if p.Name == "" || p.SampleType == "" {
		return p.ID
	}
	return p.Name + ":" + p.SampleType
}

// Gauge reports whether samples are a level at a point in time, such as
// in-use memory or goroutines, rather than a count that adds up over time,
// such as CPU time or allocations.
func (p ProfileType) Gauge() bool {
	return strings.Contains(p.SampleType, "inuse") || strings.Contains(p.Name, "goroutine")
}

// Query is one profile request.
type Query struct {
	Datasource  string
	Expr        string
	ProfileType ProfileType
	Since       string
}

// Timeline is a profile metric over time: a level per step for gauges,
// else the total per step.
type Timeline struct {
	Step   time.Duration
	Values []float64
	Gauge  bool
}

// Datasources lists the context's Pyroscope datasources.
func (g *GCX) Datasources(ctx context.Context) ([]Datasource, error) {
	var payload struct {
		Datasources []Datasource `json:"datasources"`
	}
	if err := g.decode(ctx, &payload, "datasources", "list"); err != nil {
		return nil, err
	}
	var out []Datasource
	for _, d := range payload.Datasources {
		if d.isProfiling() {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("this context has no Pyroscope datasource")
	}
	return out, nil
}

// ProfileTypes lists the profile types with data in the time range.
func (g *GCX) ProfileTypes(ctx context.Context, ds, since string) ([]ProfileType, error) {
	var payload struct {
		ProfileTypes []ProfileType `json:"profileTypes"`
	}
	err := g.decode(ctx, &payload, "datasources", "pyroscope", "list-profile-types", "-d", ds, "--since", since)
	if err != nil {
		return nil, err
	}
	if len(payload.ProfileTypes) == 0 {
		return nil, fmt.Errorf("no profile types have data in the last %s", since)
	}
	return payload.ProfileTypes, nil
}

// Services lists service_name values with data in the time range.
func (g *GCX) Services(ctx context.Context, ds, since string) ([]string, error) {
	var payload struct {
		Names []string `json:"names"`
	}
	err := g.decode(ctx, &payload, "datasources", "pyroscope", "labels", "-d", ds, "--label", "service_name", "--since", since)
	if err != nil {
		return nil, err
	}
	return payload.Names, nil
}

// Flamegraph fetches a merged flamegraph and the Profiles Drilldown link for
// the same query.
func (g *GCX) Flamegraph(ctx context.Context, q Query) (*profile.Flame, string, error) {
	res, err := g.run(ctx, "datasources", "pyroscope", "query", q.Expr,
		"-d", q.Datasource,
		"--profile-type", q.ProfileType.ID,
		"--since", q.Since,
		"--max-nodes", strconv.Itoa(MaxNodes),
		"--drilldown-link")
	if err != nil {
		return nil, "", err
	}
	f, err := profile.Parse(res.Stdout, q.ProfileType.SampleUnit)
	return f, drilldownLink(res.Stderr), err
}

func drilldownLink(stderr []byte) string {
	for line := range strings.SplitSeq(string(stderr), "\n") {
		if _, link, ok := strings.Cut(line, "Drilldown link: "); ok {
			return strings.TrimSpace(link)
		}
	}
	return ""
}

// Timeline fetches the profile metric over the time range, summed across
// series.
func (g *GCX) Timeline(ctx context.Context, q Query) (Timeline, error) {
	var payload struct {
		StepSeconds float64 `json:"stepSeconds"`
		Series      []struct {
			Points []struct {
				Value     float64 `json:"value"`
				Timestamp int64   `json:"timestamp"`
			} `json:"points"`
		} `json:"series"`
	}
	args := []string{"datasources", "pyroscope", "metrics", q.Expr,
		"-d", q.Datasource,
		"--profile-type", q.ProfileType.ID,
		"--since", q.Since,
		"--step", timelineStep(q.Since)}
	if q.ProfileType.Gauge() {
		// Summing a level over a step counts it once per sample.
		args = append(args, "--aggregation", "average")
	}
	err := g.decode(ctx, &payload, args...)
	if err != nil {
		return Timeline{}, err
	}
	// Points are keyed by timestamp because series may not share every step.
	sums := map[int64]float64{}
	var stamps []int64
	for _, s := range payload.Series {
		for _, p := range s.Points {
			if _, ok := sums[p.Timestamp]; !ok {
				stamps = append(stamps, p.Timestamp)
			}
			sums[p.Timestamp] += p.Value
		}
	}
	slices.Sort(stamps)
	t := Timeline{Step: time.Duration(payload.StepSeconds * float64(time.Second)), Gauge: q.ProfileType.Gauge()}
	for _, ts := range stamps {
		t.Values = append(t.Values, sums[ts])
	}
	return t, nil
}

// timelineStep aims for about 120 points, enough for a sparkline at any
// terminal width without asking for minute-level detail over a week.
func timelineStep(since string) string {
	d, err := ParseRange(since)
	if err != nil {
		return "15s"
	}
	step := max(d/120, 15*time.Second).Round(time.Second)
	return fmt.Sprintf("%ds", int(step.Seconds()))
}

func (g *GCX) run(ctx context.Context, args ...string) (*extsdk.Result, error) {
	args = append(args, "--output", "json")
	res, err := g.Runner.Execute(ctx, extsdk.Request{Args: args})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return res, commandError(res)
	}
	return res, nil
}

func (g *GCX) decode(ctx context.Context, out any, args ...string) error {
	res, err := g.run(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(res.Stdout, out); err != nil {
		return fmt.Errorf("decode output of gcx %s: %w", strings.Join(args[:min(3, len(args))], " "), err)
	}
	return nil
}

// commandError keeps gcx's summary and its first detail line. gcx draws its
// errors as a box for terminals, and the summary alone ("Resource not found")
// rarely says which resource.
func commandError(res *extsdk.Result) error {
	if err := res.Err(); err != nil {
		var summary, detail string
		for line := range strings.SplitSeq(string(res.Stderr), "\n") {
			line = strings.TrimSpace(strings.TrimLeft(line, "│├└─ "))
			switch {
			case line == "":
			case summary == "":
				summary = strings.TrimPrefix(line, "Error: ")
			case detail == "" && !strings.HasSuffix(line, ":"):
				detail = line
			}
		}
		if summary != "" && detail != "" && !strings.Contains(err.Error(), detail) {
			return fmt.Errorf("%s: %s", summary, detail)
		}
		return err
	}
	return nil
}

// ResolveType picks a profile type by its full ID, or by a part of one that
// matches exactly one type, such as "inuse_space". Empty picks CPU, which is
// what most people open a profiler for, else the first type.
func ResolveType(types []ProfileType, want string) (ProfileType, error) {
	if len(types) == 0 {
		return ProfileType{}, errors.New("no profile types")
	}
	if want == "" {
		for _, prefix := range []string{"process_cpu:cpu:", "cpu:", "process_cpu:", "wall:"} {
			for _, t := range types {
				if strings.HasPrefix(t.ID, prefix) {
					return t, nil
				}
			}
		}
		return types[0], nil
	}
	var matches []string
	var match ProfileType
	for _, t := range types {
		if t.ID == want {
			return t, nil
		}
		if strings.Contains(t.ID, want) {
			matches = append(matches, t.ID)
			match = t
		}
	}
	switch len(matches) {
	case 1:
		return match, nil
	case 0:
		ids := make([]string, 0, len(types))
		for _, t := range types {
			ids = append(ids, t.ID)
		}
		return ProfileType{}, fmt.Errorf("no profile type matches %q: use one of %s", want, strings.Join(ids, ", "))
	default:
		return ProfileType{}, fmt.Errorf("profile type %q is ambiguous: it matches %s", want, strings.Join(matches, ", "))
	}
}
