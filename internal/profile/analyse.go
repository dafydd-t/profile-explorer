package profile

import (
	"cmp"
	"slices"
	"strings"
)

// Func is one function's cost, aggregated over every place it appears.
type Func struct {
	Name  string
	Self  int64
	Total int64
}

// TopFuncs aggregates cost by function within the zoomed viewport. Total
// counts a function once per stack, so recursion does not inflate it.
func TopFuncs(f *Flame, n *Nav, sortBy SortKey, limit int) []Func {
	rootX, rootW := n.RootSpan(f)
	self := map[int]int64{}
	total := map[int]int64{}
	// open holds each function's occurrences on shallower levels: one that
	// contains a frame makes that frame a recursive call.
	open := map[int][]Frame{}
	for lvl := n.Root.Level; lvl < len(f.Levels); lvl++ {
		for _, fr := range f.Levels[lvl] {
			if !fr.overlaps(rootX, rootW) {
				continue
			}
			self[fr.Name] += fr.Self
			if !coveredBy(open[fr.Name], fr) {
				total[fr.Name] += fr.Total
				open[fr.Name] = append(open[fr.Name], fr)
			}
		}
	}
	rows := make([]Func, 0, len(total))
	for name, t := range total {
		rows = append(rows, Func{Name: f.Names[name], Self: self[name], Total: t})
	}
	slices.SortFunc(rows, func(a, b Func) int {
		if c := cmp.Compare(sortBy.Value(b), sortBy.Value(a)); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

// SortKey orders TopFuncs.
type SortKey int

const (
	BySelf SortKey = iota
	ByTotal
)

// Value is the cost the key sorts by.
func (k SortKey) Value(fn Func) int64 {
	if k == ByTotal {
		return fn.Total
	}
	return fn.Self
}

func (k SortKey) String() string {
	if k == ByTotal {
		return "total"
	}
	return "self"
}

// coveredBy reports whether fr sits inside one of the spans. Spans come from
// shallower levels, so containment means fr is a recursive call.
func coveredBy(spans []Frame, fr Frame) bool {
	for _, s := range spans {
		if s.contains(fr) {
			return true
		}
	}
	return false
}

// Search is the result of matching function names against a term.
type Search struct {
	Term    string
	Matches []Pos
	// Total is the cost under matching frames, counting nested matches once.
	Total int64
}

// Find returns the frames in the zoomed viewport whose names contain term,
// case-insensitively, ordered root first and left to right.
func Find(f *Flame, n *Nav, term string) Search {
	s := Search{Term: term}
	if term == "" {
		return s
	}
	term = strings.ToLower(term)
	hit := make([]bool, len(f.Names))
	for i, name := range f.Names {
		hit[i] = strings.Contains(strings.ToLower(name), term)
	}
	rootX, rootW := n.RootSpan(f)
	var outer []Frame
	for lvl := n.Root.Level; lvl < len(f.Levels); lvl++ {
		for i, fr := range f.Levels[lvl] {
			if !hit[fr.Name] || !fr.overlaps(rootX, rootW) {
				continue
			}
			s.Matches = append(s.Matches, Pos{lvl, i})
			if !coveredBy(outer, fr) {
				outer = append(outer, fr)
				s.Total += fr.Total
			}
		}
	}
	return s
}

// Hottest returns the widest frame of the named function.
func Hottest(f *Flame, name string) (Pos, bool) {
	best, bestTotal := Pos{}, int64(-1)
	for lvl, level := range f.Levels {
		for i, fr := range level {
			if fr.Total > bestTotal && f.Name(fr) == name {
				best, bestTotal = Pos{lvl, i}, fr.Total
			}
		}
	}
	return best, bestTotal >= 0
}
