package profile_test

import (
	"errors"
	"testing"

	"github.com/dafydd-t/profile-explorer/internal/profile"
)

// payload is a profile shaped like this (widths in samples):
//
//	total 100
//	├─ a 60 (self 10)
//	│  ├─ c 30 (self 30)
//	│  └─ a 30 (self 20)      recursive call of a
//	│     └─ e 10 (self 10)
//	└─ b 40 (self 40)
//
// Offsets are gaps from the previous frame's right edge, as Pyroscope sends
// them, and numbers are quoted, as gcx prints them.
const payload = `{
  "flamegraph": {
    "names": ["total", "a", "b", "c", "e"],
    "levels": [
      {"values": ["0", "100", "0", "0"]},
      {"values": ["0", "60", "10", "1", "0", "40", "40", "2"]},
      {"values": ["0", "30", "30", "3", "0", "30", "20", "1"]},
      {"values": ["30", "10", "10", "4"]}
    ],
    "total": "100",
    "maxSelf": "40"
  }
}`

func parse(t *testing.T) *profile.Flame {
	t.Helper()
	f, err := profile.Parse([]byte(payload), "nanoseconds")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return f
}

func TestParseResolvesGapsToOffsets(t *testing.T) {
	f := parse(t)
	want := [][]profile.Frame{
		{{X: 0, Total: 100, Self: 0, Name: 0}},
		{{X: 0, Total: 60, Self: 10, Name: 1}, {X: 60, Total: 40, Self: 40, Name: 2}},
		{{X: 0, Total: 30, Self: 30, Name: 3}, {X: 30, Total: 30, Self: 20, Name: 1}},
		{{X: 30, Total: 10, Self: 10, Name: 4}},
	}
	if len(f.Levels) != len(want) {
		t.Fatalf("got %d levels, want %d", len(f.Levels), len(want))
	}
	for l := range want {
		if len(f.Levels[l]) != len(want[l]) {
			t.Fatalf("level %d: got %d frames, want %d", l, len(f.Levels[l]), len(want[l]))
		}
		for i := range want[l] {
			if f.Levels[l][i] != want[l][i] {
				t.Errorf("level %d frame %d: got %+v, want %+v", l, i, f.Levels[l][i], want[l][i])
			}
		}
	}
	if f.Total != 100 || f.Unit != "nanoseconds" {
		t.Errorf("got total %d unit %q", f.Total, f.Unit)
	}
}

func TestParseEmptyProfileIsNoData(t *testing.T) {
	// What gcx prints for a selector with no samples.
	empty := `{"flamegraph":{"names":["total"],"levels":[{"values":["0","0","0","0"]}],"total":"0","maxSelf":"0"}}`
	for _, in := range []string{empty, `{"flamegraph":{"names":[],"levels":[]}}`} {
		if _, err := profile.Parse([]byte(in), ""); !errors.Is(err, profile.ErrNoData) {
			t.Errorf("Parse(%s): got %v, want ErrNoData", in, err)
		}
	}
}

func TestStackAndParent(t *testing.T) {
	f := parse(t)
	got := f.Stack(profile.Pos{Level: 3, Index: 0})
	want := []string{"total", "a", "a", "e"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if _, ok := f.Parent(profile.Pos{}); ok {
		t.Error("the root has no parent")
	}
}

func TestNavWalksTheHotPath(t *testing.T) {
	f := parse(t)
	n := profile.NewNav(f, 100)
	if n.Sel != (profile.Pos{Level: 1, Index: 0}) {
		t.Fatalf("start: got %+v, want the widest callee of the root", n.Sel)
	}
	n.Down(f) // c and a tie at 30; the first wins
	if n.Sel != (profile.Pos{Level: 2, Index: 0}) {
		t.Fatalf("down: got %+v", n.Sel)
	}
	n.Right(f)
	n.Down(f)
	if n.Sel != (profile.Pos{Level: 3, Index: 0}) {
		t.Fatalf("right, down: got %+v", n.Sel)
	}
	n.Up(f)
	n.Up(f)
	n.Down(f)
	if n.Sel != (profile.Pos{Level: 2, Index: 1}) {
		t.Errorf("down after up should return to where it came from, got %+v", n.Sel)
	}
}

func TestNavZoom(t *testing.T) {
	f := parse(t)
	n := profile.NewNav(f, 100)
	n.Right(f) // b
	n.ZoomIn(f)
	if x, w := n.RootSpan(f); x != 60 || w != 40 {
		t.Fatalf("zoomed span: got %d+%d, want 60+40", x, w)
	}
	n.Up(f)
	if n.Sel != (profile.Pos{Level: 1, Index: 1}) {
		t.Errorf("up stops at the zoom root, got %+v", n.Sel)
	}
	if !n.ZoomOut(f) || n.Zoomed() {
		t.Error("zoom out should return to the root")
	}
	if n.ZoomOut(f) {
		t.Error("zoom out at the root should report false")
	}
}

func TestNavSkipsFramesNarrowerThanACell(t *testing.T) {
	f := parse(t)
	// At 4 cells, one cell is 25 samples; e (10) cannot be drawn.
	n := profile.NewNav(f, 4)
	n.Select(f, profile.Pos{Level: 2, Index: 1})
	n.Down(f)
	if n.Sel.Level != 2 {
		t.Errorf("moved into an invisible frame: %+v", n.Sel)
	}
}

func TestClickSelectsTheFrameUnderTheCell(t *testing.T) {
	f := parse(t)
	n := profile.NewNav(f, 100)
	if !n.Click(f, 75, 1) || n.Sel != (profile.Pos{Level: 1, Index: 1}) {
		t.Errorf("click on b: got %+v", n.Sel)
	}
	if n.Click(f, 75, 3) {
		t.Error("click on empty space should select nothing")
	}
}

func TestTopFuncsCountsRecursionOnce(t *testing.T) {
	f := parse(t)
	n := profile.NewNav(f, 100)
	got := profile.TopFuncs(f, &n, profile.ByTotal, 0)
	if got[0].Name != "total" || got[1].Name != "a" {
		t.Fatalf("order: %+v", got)
	}
	if got[1].Total != 60 || got[1].Self != 30 {
		t.Errorf("a: got total %d self %d, want 60 and 30", got[1].Total, got[1].Self)
	}
	bySelf := profile.TopFuncs(f, &n, profile.BySelf, 2)
	if len(bySelf) != 2 || bySelf[0].Name != "b" {
		t.Errorf("by self: %+v", bySelf)
	}
}

func TestFindCountsNestedMatchesOnce(t *testing.T) {
	f := parse(t)
	n := profile.NewNav(f, 100)
	// "a" matches total and both a frames, all nested in total.
	s := profile.Find(f, &n, "A")
	if len(s.Matches) != 3 || s.Total != 100 {
		t.Errorf("got %d matches totalling %d, want 3 totalling 100", len(s.Matches), s.Total)
	}
	n.Right(f)
	n.ZoomIn(f)
	if s := profile.Find(f, &n, "a"); len(s.Matches) != 0 {
		t.Errorf("matches outside the zoom root: %+v", s.Matches)
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		v    int64
		unit string
		want string
	}{
		{500, "nanoseconds", "500ns"},
		{1_500_000, "nanoseconds", "1.5ms"},
		{2_340_000_000, "nanoseconds", "2.34s"},
		{90 * 60e9, "nanoseconds", "1.5h"},
		{512, "bytes", "512 B"},
		{3 << 20, "bytes", "3.0 MiB"},
		{12_345, "count", "12.3k"},
	}
	for _, tc := range tests {
		if got := profile.Format(tc.v, tc.unit); got != tc.want {
			t.Errorf("Format(%d, %q): got %q, want %q", tc.v, tc.unit, got, tc.want)
		}
	}
	if got := profile.FormatRate(30e9, 15, "nanoseconds"); got != "2.00 cores" {
		t.Errorf("FormatRate: got %q", got)
	}
}
