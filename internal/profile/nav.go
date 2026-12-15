package profile

// Nav is the zoom and selection state over a Flame. Root is the frame that
// fills the viewport; Sel is the highlighted frame.
//
// The model follows https://github.com/simonswine/lptm: zoom is just a choice
// of root, and frames too narrow to occupy a cell are skipped while moving, so
// the selection never lands somewhere the user cannot see.
type Nav struct {
	Root Pos
	Sel  Pos
	// Width is the render width in cells.
	Width int
	// came remembers which callee the selection left when it moved to a
	// caller, so moving back down returns to it instead of the widest callee.
	came map[Pos]Pos
}

// NewNav returns a Nav at the root with the hottest callee of the root
// selected.
func NewNav(f *Flame, width int) Nav {
	n := Nav{Width: width}
	n.Down(f)
	return n
}

// Reset zooms all the way out.
func (n *Nav) Reset(f *Flame) {
	n.Root, n.Sel = Pos{}, Pos{}
	n.Down(f)
}

// RootSpan returns the X offset and width of the zoom root.
func (n *Nav) RootSpan(f *Flame) (int64, int64) {
	if fr, ok := f.Frame(n.Root); ok && fr.Total > 0 {
		return fr.X, fr.Total
	}
	return 0, f.Total
}

// Selected returns the selected frame.
func (n *Nav) Selected(f *Flame) (Frame, bool) { return f.Frame(n.Sel) }

// Zoomed reports whether the viewport is narrower than the whole profile.
func (n *Nav) Zoomed() bool { return n.Root != (Pos{}) }

// Visible reports whether a frame is wide enough to occupy a cell inside the
// zoomed viewport.
func (n *Nav) Visible(f *Flame, fr Frame) bool {
	x, w := n.RootSpan(f)
	if !fr.overlaps(x, w) {
		return false
	}
	if n.Width <= 0 {
		return true
	}
	return fr.Total*int64(n.Width) >= w
}

// Right selects the next visible frame on the same level.
func (n *Nav) Right(f *Flame) { n.step(f, 1) }

// Left selects the previous visible frame on the same level.
func (n *Nav) Left(f *Flame) { n.step(f, -1) }

func (n *Nav) step(f *Flame, dir int) {
	if n.Sel.Level >= len(f.Levels) {
		return
	}
	level := f.Levels[n.Sel.Level]
	for i := n.Sel.Index + dir; i >= 0 && i < len(level); i += dir {
		if n.Visible(f, level[i]) {
			n.Sel.Index = i
			return
		}
	}
}

// Down selects a callee: the one the selection last came up from, else the
// widest, so holding the key walks down the hot path.
func (n *Nav) Down(f *Flame) {
	if back, ok := n.came[n.Sel]; ok {
		if fr, ok := f.Frame(back); ok && n.Visible(f, fr) {
			n.Sel = back
			return
		}
	}
	best, bestTotal := Pos{}, int64(-1)
	for _, c := range f.Children(n.Sel) {
		fr := f.Levels[c.Level][c.Index]
		if n.Visible(f, fr) && fr.Total > bestTotal {
			best, bestTotal = c, fr.Total
		}
	}
	if bestTotal >= 0 {
		n.Sel = best
	}
}

// Up selects the caller, stopping at the zoom root.
func (n *Nav) Up(f *Flame) {
	if n.Sel.Level <= n.Root.Level {
		return
	}
	parent, ok := f.Parent(n.Sel)
	if !ok {
		return
	}
	if n.came == nil {
		n.came = map[Pos]Pos{}
	}
	n.came[parent] = n.Sel
	n.Sel = parent
}

// ZoomIn makes the selected frame fill the viewport.
func (n *Nav) ZoomIn(f *Flame) {
	if _, ok := n.Selected(f); !ok || n.Sel == n.Root {
		return
	}
	n.Root = n.Sel
}

// ZoomOut widens the viewport to the root's caller. It reports false when
// already fully zoomed out.
func (n *Nav) ZoomOut(f *Flame) bool {
	if !n.Zoomed() {
		return false
	}
	parent, ok := f.Parent(n.Root)
	if !ok {
		parent = Pos{}
	}
	n.Root = parent
	return true
}

// Select moves the selection to p, zooming out if p is outside the viewport.
func (n *Nav) Select(f *Flame, p Pos) {
	fr, ok := f.Frame(p)
	if !ok {
		return
	}
	for p.Level < n.Root.Level || !n.Visible(f, fr) {
		if !n.ZoomOut(f) {
			break
		}
	}
	n.Sel = p
}

// Click selects the frame drawn at cell x on row, where row 0 is the zoom root.
func (n *Nav) Click(f *Flame, x, row int) bool {
	lvl := n.Root.Level + row
	if lvl < 0 || lvl >= len(f.Levels) || n.Width <= 0 || x < 0 || x >= n.Width {
		return false
	}
	rootX, rootW := n.RootSpan(f)
	for i, fr := range f.Levels[lvl] {
		if !n.Visible(f, fr) {
			continue
		}
		start, end := Cells(fr, rootX, rootW, n.Width)
		if x >= start && x < end {
			n.Sel = Pos{lvl, i}
			return true
		}
	}
	return false
}

// Cells projects a frame onto [start, end) cells of a row width cells wide.
func Cells(fr Frame, rootX, rootW int64, width int) (int, int) {
	start := int((fr.X - rootX) * int64(width) / rootW)
	end := int((fr.End() - rootX) * int64(width) / rootW)
	return max(0, min(start, width)), max(0, min(end, width))
}
