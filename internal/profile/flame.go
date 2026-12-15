// Package profile decodes Pyroscope flamegraphs and answers the questions the
// explorer asks of them: what is under a frame, what calls it, and where the
// time goes.
package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ErrNoData is returned when a query matched no samples.
var ErrNoData = errors.New("no profile data in this time range")

// Frame is one function occurrence in the flamegraph. X and Total are in
// sample units, Name indexes Flame.Names.
type Frame struct {
	X     int64
	Total int64
	Self  int64
	Name  int
}

// End is the frame's right edge.
func (f Frame) End() int64 { return f.X + f.Total }

// contains reports whether g sits within f's span.
func (f Frame) contains(g Frame) bool { return g.X >= f.X && g.End() <= f.End() }

// overlaps reports whether f intersects the span [x, x+w).
func (f Frame) overlaps(x, w int64) bool { return f.Total > 0 && f.End() > x && f.X < x+w }

// Flame is a decoded flamebearer. Levels are ordered root first; frames in a
// level are ordered left to right with absolute X offsets.
type Flame struct {
	Levels  [][]Frame
	Names   []string
	Total   int64
	MaxSelf int64
	Unit    string
}

// Pos addresses one frame.
type Pos struct{ Level, Index int }

// flexInt decodes a JSON number that may arrive quoted: gcx emits the
// flamebearer total as a string.
type flexInt int64

func (v *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*v = 0
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil {
			return fmt.Errorf("decode %q as a number: %w", s, err)
		}
		n = int64(f)
	}
	*v = flexInt(n)
	return nil
}

// Parse decodes the output of `gcx datasources pyroscope query -o json`.
//
// Pyroscope encodes each level as groups of four values, [gap, total, self,
// name], where gap is the distance from the previous frame's right edge. Parse
// resolves them into absolute offsets once, so navigation and rendering can
// compare spans directly.
func Parse(data []byte, unit string) (*Flame, error) {
	var resp struct {
		Flamegraph struct {
			Names  []string `json:"names"`
			Levels []struct {
				Values []flexInt `json:"values"`
			} `json:"levels"`
			Total   flexInt `json:"total"`
			MaxSelf flexInt `json:"maxSelf"`
		} `json:"flamegraph"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode flamegraph: %w", err)
	}
	fb := resp.Flamegraph
	if len(fb.Levels) == 0 || len(fb.Names) == 0 {
		return nil, ErrNoData
	}

	f := &Flame{
		Names:   fb.Names,
		Total:   int64(fb.Total),
		MaxSelf: int64(fb.MaxSelf),
		Unit:    unit,
		Levels:  make([][]Frame, 0, len(fb.Levels)),
	}
	for _, lv := range fb.Levels {
		frames := make([]Frame, 0, len(lv.Values)/4)
		var x int64
		for i := 0; i+3 < len(lv.Values); i += 4 {
			x += int64(lv.Values[i])
			name := int(lv.Values[i+3])
			if name < 0 || name >= len(fb.Names) {
				name = 0
			}
			fr := Frame{X: x, Total: int64(lv.Values[i+1]), Self: int64(lv.Values[i+2]), Name: name}
			frames = append(frames, fr)
			x += fr.Total
		}
		f.Levels = append(f.Levels, frames)
	}
	if f.Total == 0 && len(f.Levels[0]) > 0 {
		f.Total = f.Levels[0][0].Total
	}
	if f.Total == 0 {
		return nil, ErrNoData
	}
	return f, nil
}

// Frame returns the frame at p.
func (f *Flame) Frame(p Pos) (Frame, bool) {
	if p.Level < 0 || p.Level >= len(f.Levels) || p.Index < 0 || p.Index >= len(f.Levels[p.Level]) {
		return Frame{}, false
	}
	return f.Levels[p.Level][p.Index], true
}

// Name returns a frame's function name.
func (f *Flame) Name(fr Frame) string {
	if fr.Name >= 0 && fr.Name < len(f.Names) {
		return f.Names[fr.Name]
	}
	return "?"
}

// Parent returns the caller of the frame at p.
func (f *Flame) Parent(p Pos) (Pos, bool) {
	child, ok := f.Frame(p)
	if !ok || p.Level == 0 {
		return Pos{}, false
	}
	level := f.Levels[p.Level-1]
	// The caller is the last frame that starts at or before the child.
	i := sort.Search(len(level), func(i int) bool { return level[i].X > child.X }) - 1
	if i >= 0 && level[i].contains(child) {
		return Pos{p.Level - 1, i}, true
	}
	return Pos{}, false
}

// Stack returns the names from the root down to the frame at p.
func (f *Flame) Stack(p Pos) []string {
	var names []string
	for {
		fr, ok := f.Frame(p)
		if !ok {
			break
		}
		names = append(names, f.Name(fr))
		parent, ok := f.Parent(p)
		if !ok {
			break
		}
		p = parent
	}
	for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
		names[i], names[j] = names[j], names[i]
	}
	return names
}

// Children returns the callees of the frame at p, left to right.
func (f *Flame) Children(p Pos) []Pos {
	parent, ok := f.Frame(p)
	if !ok || p.Level+1 >= len(f.Levels) {
		return nil
	}
	level := f.Levels[p.Level+1]
	start := sort.Search(len(level), func(i int) bool { return level[i].X >= parent.X })
	var out []Pos
	for i := start; i < len(level) && level[i].X < parent.End(); i++ {
		out = append(out, Pos{p.Level + 1, i})
	}
	return out
}
