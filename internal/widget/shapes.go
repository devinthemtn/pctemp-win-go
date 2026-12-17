package widget

import (
	"fmt"
	"strings"
)

// Single-row layout, in 96-DPI pixels (Wails' DIPs): one column per reading.
const (
	RowColW = 70
	RowPad  = 8
	RowGap  = 8
	RowH    = 26
	// RoundRowR is the corner radius of the Rounded style. Windows' own small
	// rounding is about 4.
	RoundRowR = 11
	// ShapeGap is the space between two outlines.
	ShapeGap = 4
)

// Style is how the readings are shown: the plain row, or one outline per reading.
type Style int

// Saved in pos.txt by number, so new shapes go at the end; 1 = Cat keeps the
// earlier on/off cat flag working.
const (
	Row Style = iota
	Cat
	Oval
	Flame
	Heart
	Skunk
	// Rounded is the single row with much rounder corners.
	Rounded
	// The single row with shaped ends: pointed out at both ends (< >),
	// pointing right (> >), slanted alike (/ /), and narrower at the
	// bottom, like a tab hanging from the top of the screen (\ /).
	Arrows
	Chevron
	Slants
	Tab
	styleCount
)

// AllStyles lists every style in menu order: the single-row looks, then the
// fancy shapes (one outline per reading).
var AllStyles = []Style{Row, Rounded, Arrows, Chevron, Slants, Tab, Cat, Oval, Flame, Heart, Skunk}

// Fancy is set for the shapes with one outline per reading, which the menu
// keeps in a submenu of their own.
func (s Style) Fancy() bool { return s.Outline() != nil }

// Edge names a single-row style's shaped ends for the page ("" for the
// square or rounded row).
func (s Style) Edge() string {
	switch s {
	case Arrows:
		return "arrows"
	case Chevron:
		return "chevron"
	case Slants:
		return "slants"
	case Tab:
		return "tab"
	}
	return ""
}

// RowCap is how far each shaped end reaches past the row's square ends,
// in 96-DPI pixels: the arrows' points stick out half the row's height.
func (s Style) RowCap() int {
	switch s {
	case Arrows, Chevron:
		return RowH / 2
	case Slants, Tab:
		return 10
	}
	return 0
}

// ID is the style's number in pos.txt.
func (s Style) ID() int { return int(s) }

// StyleFromID reads a saved style; unknown numbers give Row.
func StyleFromID(id int) Style {
	if id < 0 || id >= int(styleCount) {
		return Row
	}
	return Style(id)
}

// MenuName is the Shape menu's text for the style.
func (s Style) MenuName() string {
	return [...]string{"Single row", "Cat", "Oval", "Flame", "Heart", "Skunk", "Rounded rectangle",
		"Arrows", "Chevron", "Slants", "Tab"}[s]
}

// Outline is nil for the row styles.
func (s Style) Outline() *Outline {
	switch s {
	case Cat:
		return &CatOutline
	case Oval:
		return &OvalOutline
	case Flame:
		return &FlameOutline
	case Heart:
		return &HeartOutline
	case Skunk:
		return &SkunkOutline
	}
	return nil
}

// Pt is a point in an outline's own units.
type Pt struct{ X, Y int }

// Seg is a line to To, or (when Bez is set) a cubic Bézier through C1, C2 to To.
type Seg struct {
	Bez    bool
	C1, C2 Pt
	To     Pt
}

func line(x, y int) Seg { return Seg{To: Pt{x, y}} }

func bez(x1, y1, x2, y2, x, y int) Seg {
	return Seg{Bez: true, C1: Pt{x1, y1}, C2: Pt{x2, y2}, To: Pt{x, y}}
}

// Box is left, top, right, bottom in percent of the cell.
type Box struct{ L, T, R, B int }

// Outline is a closed shape drawn once per reading, with the text bands inside it.
type Outline struct {
	Start Pt
	Segs  []Seg
	// BBox is the path's bounding box in its own units: x0, y0, width, height.
	BBox [4]int
	// Size of one outline in 96-DPI pixels (same aspect ratio as BBox).
	W, H int
	// Where the label and value go.
	Label, Value Box
}

// Path is the outline as an SVG path, in its own units (use BBox as the viewBox).
func (o *Outline) Path() string {
	var b strings.Builder
	fmt.Fprintf(&b, "M%d %d", o.Start.X, o.Start.Y)
	for _, s := range o.Segs {
		if s.Bez {
			fmt.Fprintf(&b, "C%d %d %d %d %d %d", s.C1.X, s.C1.Y, s.C2.X, s.C2.Y, s.To.X, s.To.Y)
		} else {
			fmt.Fprintf(&b, "L%d %d", s.To.X, s.To.Y)
		}
	}
	b.WriteString("Z")
	return b.String()
}

// points is every point of the path, start and control points included.
func (o *Outline) points() []Pt {
	pts := []Pt{o.Start}
	for _, s := range o.Segs {
		if s.Bez {
			pts = append(pts, s.C1, s.C2)
		}
		pts = append(pts, s.To)
	}
	return pts
}

// CatOutline is the cat head from the kat* app icons (appicon.svg, 1024 viewBox).
var CatOutline = Outline{
	Start: Pt{512, 846},
	Segs: []Seg{
		bez(330, 846, 208, 756, 208, 606),
		bez(208, 520, 230, 452, 262, 404),
		line(248, 196), // left ear tip
		line(420, 312),
		bez(450, 304, 480, 300, 512, 300),
		bez(544, 300, 574, 304, 604, 312),
		line(776, 196), // right ear tip
		line(762, 404),
		bez(794, 452, 816, 520, 816, 606),
		bez(816, 756, 694, 846, 512, 846),
	},
	BBox: [4]int{208, 196, 608, 650},
	W:    40, H: 43,
	// Label at the top of the head, just under the dip between the ears (y 300).
	Label: Box{0, 16, 100, 38},
	Value: Box{0, 42, 100, 84},
}

// OvalOutline is an ellipse from four Béziers (control points at 0.55 of the radii).
var OvalOutline = Outline{
	Start: Pt{50, 64},
	Segs: []Seg{
		bez(22, 64, 0, 50, 0, 32),
		bez(0, 14, 22, 0, 50, 0),
		bez(78, 0, 100, 14, 100, 32),
		bez(100, 50, 78, 64, 50, 64),
	},
	BBox: [4]int{0, 0, 100, 64},
	W:    52, H: 33,
	Label: Box{0, 12, 100, 42},
	Value: Box{0, 40, 100, 86},
}

// FlameOutline is a flame: round base, a flicker on the left, the tip leaning right.
var FlameOutline = Outline{
	Start: Pt{50, 130},
	Segs: []Seg{
		bez(20, 130, 0, 110, 0, 82),
		bez(0, 55, 18, 40, 28, 20), // left flicker
		bez(30, 35, 36, 42, 42, 44),
		bez(40, 28, 46, 12, 58, 0), // tip
		bez(60, 22, 72, 34, 84, 48),
		bez(95, 60, 100, 72, 100, 84),
		bez(100, 110, 80, 130, 50, 130),
	},
	BBox: [4]int{0, 0, 100, 130},
	W:    40, H: 52,
	Label: Box{0, 44, 100, 62},
	Value: Box{0, 62, 100, 90},
}

// HeartOutline is a heart: two lobes on top, point at the bottom.
var HeartOutline = Outline{
	Start: Pt{50, 90},
	Segs: []Seg{
		bez(20, 68, 0, 50, 0, 28),
		bez(0, 12, 12, 0, 27, 0),
		bez(38, 0, 46, 6, 50, 16), // dip between the lobes
		bez(54, 6, 62, 0, 73, 0),
		bez(88, 0, 100, 12, 100, 28),
		bez(100, 50, 80, 68, 50, 90),
	},
	BBox: [4]int{0, 0, 100, 90},
	W:    46, H: 41,
	Label: Box{0, 18, 100, 40},
	Value: Box{0, 37, 100, 64},
}

// SkunkOutline is a skunk walking left, traced from a line drawing: pointed
// snout, small round ear, long arched back, four legs, and a short, fluffy tail
// that curls over to the right. The label sits in the tail plume, the value in
// the body.
var SkunkOutline = Outline{
	Start: Pt{55, 428}, // nose
	Segs: []Seg{
		bez(60, 400, 90, 360, 130, 335),
		bez(128, 318, 145, 310, 158, 318),
		bez(170, 324, 172, 334, 168, 342),
		bez(230, 318, 320, 300, 420, 288),
		bez(480, 282, 540, 288, 580, 305),
		bez(552, 296, 536, 282, 538, 266),
		bez(522, 256, 518, 238, 526, 224),
		bez(514, 210, 518, 190, 534, 182),
		bez(542, 164, 570, 152, 598, 152),
		bez(612, 138, 636, 132, 652, 138),
		bez(664, 126, 690, 122, 708, 130),
		bez(724, 122, 752, 124, 766, 136),
		bez(782, 132, 796, 140, 800, 152),
		bez(818, 150, 834, 162, 834, 178),
		bez(850, 186, 858, 206, 848, 222),
		bez(858, 236, 856, 256, 848, 271),
		bez(824, 268, 794, 258, 768, 250),
		bez(748, 244, 726, 244, 714, 254),
		bez(704, 264, 710, 288, 721, 302),
		bez(716, 335, 690, 360, 645, 395),
		bez(655, 440, 655, 500, 650, 540),
		bez(648, 570, 640, 590, 630, 600),
		bez(640, 610, 640, 625, 625, 628),
		line(580, 628),
		bez(575, 620, 585, 610, 598, 605),
		bez(600, 580, 600, 560, 590, 545),
		bez(560, 560, 520, 575, 505, 590),
		bez(495, 600, 485, 605, 470, 610),
		line(435, 612),
		bez(432, 600, 445, 595, 455, 592),
		bez(470, 575, 480, 560, 470, 530),
		bez(420, 535, 330, 535, 300, 530),
		bez(305, 565, 320, 600, 330, 618),
		line(285, 620),
		bez(282, 610, 288, 604, 295, 602),
		bez(290, 580, 270, 560, 255, 545),
		bez(240, 565, 220, 590, 215, 600),
		line(175, 602),
		bez(172, 595, 180, 588, 190, 585),
		bez(200, 560, 210, 520, 205, 495),
		bez(170, 470, 130, 455, 95, 450),
		bez(75, 448, 58, 440, 55, 428),
	},
	BBox: [4]int{55, 122, 803, 506},
	W:    80, H: 50,
	Label: Box{62, 6, 96, 30},
	Value: Box{20, 42, 70, 76},
}

// RowSpan is how many row columns a cell takes: "LHM: no data" takes two.
func RowSpan(c Cell) int {
	if c.Label == LHMLabel {
		return 2
	}
	return 1
}

// CellCount is how many columns (row) or outlines (shapes) the cells need.
func CellCount(s Style, cells []Cell) int {
	if s.Outline() != nil {
		return len(cells)
	}
	n := 0
	for _, c := range cells {
		n += RowSpan(c)
	}
	return n
}

// WindowSize is the window size in 96-DPI pixels for the style and n cells.
func WindowSize(s Style, n int) (w, h int) {
	if o := s.Outline(); o != nil {
		return n*o.W + (n-1)*ShapeGap, o.H
	}
	return 2*RowPad + 2*s.RowCap() + n*RowColW + (n-1)*RowGap, RowH
}
