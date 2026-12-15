// Command profile-explorer is a gcx extension: an interactive flamegraph
// explorer for Pyroscope profiles, in the terminal.
//
// It holds no credentials and speaks no Pyroscope API. Every fetch is a
// `gcx datasources pyroscope ...` command run through the gcx that started
// it, so the extension works against whatever context gcx is pointed at.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/grafana/gcx/extsdk"
	"github.com/spf13/pflag"

	"github.com/dafydd-t/profile-explorer/internal/profile"
	"github.com/dafydd-t/profile-explorer/internal/source"
	"github.com/dafydd-t/profile-explorer/internal/tui"
)

// version is set at build time.
var version = "dev"

const name = "profile-explorer"

func main() {
	extsdk.Serve(run)
}

type options struct {
	datasource  string
	expr        string
	service     string
	profileType string
	since       string
	top         int
	noTUI       bool
	version     bool
}

func run(ctx context.Context, gcx *extsdk.GCX, args []string) error {
	opts, err := parseArgs(args, os.Stderr)
	if err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return nil
		}
		return &extsdk.ExitError{Code: 2, Message: err.Error()}
	}
	if opts.version {
		fmt.Println(name, version)
		return nil
	}
	src := &source.GCX{Runner: gcx}

	if opts.noTUI || !gcx.Interactive() {
		return report(ctx, src, opts, os.Stdout)
	}

	in, out, err := tea.OpenTTY()
	if err != nil {
		return &extsdk.ExitError{Code: 2, Message: fmt.Sprintf("open the terminal: %v; use --no-tui", err)}
	}
	defer func() { _ = in.Close() }()
	defer func() { _ = out.Close() }()

	m := tui.New(ctx, src, tui.Options{
		Context:     gcx.ContextName(),
		Datasource:  opts.datasource,
		Expr:        opts.expr,
		ProfileType: opts.profileType,
		Since:       opts.since,
		OpenURL:     openURL,
	})
	_, err = tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out)).Run()
	if errors.Is(err, tea.ErrProgramKilled) || errors.Is(err, context.Canceled) {
		return &extsdk.ExitError{Code: 5, Message: "cancelled"}
	}
	return err
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var o options
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVarP(&o.datasource, "datasource", "d", "", "Pyroscope datasource UID; skips the datasource list")
	fs.StringVarP(&o.service, "service", "s", "", "service_name to load on start, shorthand for --expr '{service_name=\"...\"}'")
	fs.StringVarP(&o.expr, "expr", "e", "", "label selector to load on start, such as '{service_name=\"api\", namespace=\"prod\"}'")
	fs.StringVarP(&o.profileType, "profile-type", "t", "", "profile type ID, or a unique part of one such as 'inuse_space' (default: CPU)")
	fs.StringVar(&o.since, "since", "1h", "time range to query: "+strings.Join(source.Ranges, ", "))
	fs.IntVar(&o.top, "top", 20, "functions to report with --no-tui")
	fs.BoolVar(&o.noTUI, "no-tui", false, "print the heaviest functions as JSON instead of opening the explorer")
	fs.BoolVar(&o.version, "version", false, "print the version")
	fs.SortFlags = false
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, `Explore Pyroscope profiles as an interactive flamegraph.

Usage:
  gcx ext %[1]s [flags]

Flags:
  -d, --datasource UID     Pyroscope datasource; skips the datasource list
  -s, --service NAME       service_name to load on start
  -e, --expr SELECTOR      label selector to load on start, such as
                           '{service_name="api", namespace="prod"}'
  -t, --profile-type TYPE  profile type ID, or a unique part of one such as
                           inuse_space (default: CPU)
      --since RANGE        time range: %[2]s (default 1h)
      --no-tui             print the heaviest functions as JSON instead
      --top N              functions to print with --no-tui (default 20)
      --version            print the version

Examples:
  # Pick a datasource and a service from lists
  gcx ext %[1]s

  # Open one service's CPU profile straight away
  gcx ext %[1]s -d grafanacloud-profiles -s checkout

  # In-use memory over the last 6 hours, in another gcx context
  gcx --context prod ext %[1]s -s checkout -t inuse_space --since 6h

  # Heaviest functions as JSON, for scripts and agents
  gcx ext %[1]s -d grafanacloud-profiles -s checkout --no-tui --top 10

Press ? in the explorer for key bindings.
`, name, strings.Join(source.Ranges, ", "))
	}
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q: pass a selector with --expr", fs.Arg(0))
	}
	if o.service != "" && o.expr != "" {
		return o, errors.New("--service and --expr are mutually exclusive")
	}
	if o.service != "" {
		o.expr = fmt.Sprintf("{service_name=%q}", o.service)
	}
	if !slices.Contains(source.Ranges, o.since) {
		return o, fmt.Errorf("unsupported --since %q: use one of %s", o.since, strings.Join(source.Ranges, ", "))
	}
	return o, nil
}

type reportRow struct {
	Name         string  `json:"name"`
	Self         int64   `json:"self"`
	Total        int64   `json:"total"`
	SelfPercent  float64 `json:"selfPercent"`
	TotalPercent float64 `json:"totalPercent"`
}

type reportDoc struct {
	Datasource  string      `json:"datasource"`
	ProfileType string      `json:"profileType"`
	Query       string      `json:"query"`
	Since       string      `json:"since"`
	Unit        string      `json:"unit"`
	Total       int64       `json:"total"`
	Link        string      `json:"link,omitempty"`
	Top         []reportRow `json:"top"`
}

// report is the non-interactive path: resolve what the explorer would have
// asked for, then print the heaviest functions as one JSON document.
func report(ctx context.Context, src *source.GCX, o options, w io.Writer) error {
	if o.expr == "" {
		return &extsdk.ExitError{Code: 2, Message: "--service or --expr is required without a terminal"}
	}
	ds := o.datasource
	if ds == "" {
		found, err := src.Datasources(ctx)
		if err != nil {
			return err
		}
		if len(found) > 1 {
			uids := make([]string, 0, len(found))
			for _, d := range found {
				uids = append(uids, d.UID)
			}
			return &extsdk.ExitError{Code: 2, Message: fmt.Sprintf("this context has %d Pyroscope datasources: pass -d with one of %s", len(found), strings.Join(uids, ", "))}
		}
		ds = found[0].UID
	}

	types, err := src.ProfileTypes(ctx, ds, o.since)
	if err != nil {
		return err
	}
	pt, err := source.ResolveType(types, o.profileType)
	if err != nil {
		return &extsdk.ExitError{Code: 2, Message: err.Error()}
	}

	f, link, err := src.Flamegraph(ctx, source.Query{Datasource: ds, Expr: o.expr, ProfileType: pt, Since: o.since})
	if err != nil {
		return err
	}
	nav := profile.NewNav(f, 0)
	doc := reportDoc{
		Datasource: ds, ProfileType: pt.ID, Query: o.expr, Since: o.since,
		Unit: f.Unit, Total: f.Total, Link: link, Top: []reportRow{},
	}
	for _, fn := range profile.TopFuncs(f, &nav, profile.BySelf, o.top) {
		doc.Top = append(doc.Top, reportRow{
			Name: fn.Name, Self: fn.Self, Total: fn.Total,
			SelfPercent:  round2(profile.Percent(fn.Self, f.Total)),
			TotalPercent: round2(profile.Percent(fn.Total, f.Total)),
		})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

func openURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Run()
}
