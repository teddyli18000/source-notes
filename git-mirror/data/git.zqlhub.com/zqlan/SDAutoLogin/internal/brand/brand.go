// Package brand draws the application mark. It only uses the standard image
// packages, so both the running program and the build time icon generator can
// produce the same artwork.
package brand

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sort"
)

// Accent colors. AccentBrand is the fixed application identity, the deep crimson
// a Chinese university keeps its seal in; the others tint the mark by session
// state, so the tray icon reads at a glance.
var (
	AccentBrand   = color.RGBA{R: 0x8C, G: 0x1D, B: 0x2C, A: 0xFF}
	AccentOnline  = color.RGBA{R: 0x2E, G: 0xA0, B: 0x43, A: 0xFF}
	AccentOffline = color.RGBA{R: 0x7A, G: 0x86, B: 0x94, A: 0xFF}
	AccentUnknown = color.RGBA{R: 0x9A, G: 0xA3, B: 0xAD, A: 0xFF}
	AccentBusy    = color.RGBA{R: 0xE0, G: 0x8B, B: 0x1E, A: 0xFF}
	AccentError   = color.RGBA{R: 0xD1, G: 0x3A, B: 0x2E, A: 0xFF}
)

// The mark is a round seal holding a carrot, with two signal arcs beside it: a
// carrot is what the campus portal asks for, and the arcs are the mark saying
// the session signed in by itself.
//
// Every shape below is written in the design grid the artwork was drawn on, a
// 128 unit square with the seal's centre at (64,64), and mapped onto the canvas
// by drawer. The geometry is then stated once, at the size a reader can hold
// against the drawing, and stays proportional at every size asked for.
const (
	designGrid = 128.0

	// sealRadius is the centre line of the ring around the mark, sealWidth its
	// stroke, both in design units.
	sealRadius = 55.0
	sealWidth  = 5.0

	// carrotScale and carrotDrop place the carrot in the same grid: the
	// vegetable is shrunk to 0.78 of it and moved down, so the seal has room
	// above the leaves and the point ends on the seal's own axis.
	carrotScale = 0.78
	carrotDrop  = 72.0
)

// The carrot's colours are fixed: only the ring and the signal arcs take the
// accent, so the vegetable is the same carrot in every session state and the
// tray still tells the states apart by the colour around it.
var (
	carrotBody     = color.RGBA{R: 0xE8, G: 0x62, B: 0x2A, A: 0xFF} // the root itself
	carrotShoulder = color.RGBA{R: 0xC7, G: 0x4A, B: 0x1B, A: 0xFF} // its darker top, and the marks down it
	leafDark       = color.RGBA{R: 0x3F, G: 0x7D, B: 0x3A, A: 0xFF} // the left and the middle leaf
	leafLight      = color.RGBA{R: 0x57, G: 0x96, B: 0x4F, A: 0xFF} // the right leaf
)

// detailSize is the smallest mark that gets the fine half of the drawing: the
// three marks down the carrot and the faint outer signal arc. They are 2.5
// design units of a 128 unit drawing, so a 16 px mark would spend a quarter of
// a pixel on each of them and the box filter would only smear them into the
// orange beside them. The silhouette, the shoulder and the two greens carry the
// mark on their own below that size, which is the trade the tray asks for.
const detailSize = 32

// smallRingGrow is how much thicker the ring is drawn below detailSize, as a
// multiple of its width in the drawing. At 16 px that 5 unit stroke is 0.7 of a
// pixel, and a ring thinner than a pixel is a pale halo rather than a seal, so
// it is drawn wider - inwards, so the mark keeps the edge of its box and cannot
// come out clipped. The amount is what the seal weighed before the carrot: one
// tenth of the width of the mark, which is the weight a tray icon survives.
const smallRingGrow = 2.3

// echoAlpha is the opacity the outer signal arc is drawn at: the accent at
// about 0.4, the echo of the signal rather than a second stroke of it.
const echoAlpha uint8 = 0x66

// ringWidth is the stroke the ring is drawn with, in design units.
func ringWidth(size int) float64 {
	if size >= detailSize {
		return sealWidth
	}
	return sealWidth * smallRingGrow
}

// Icon renders the mark: a round seal holding a carrot, tinted by session state.
// It is drawn from primitives at 4x and box filtered down, so no font or
// rasteriser is needed. The ring and the point of the carrot are what keep it
// legible at 16 px, and they are drawn at every size.
func Icon(size int, accent color.RGBA) *image.RGBA {
	if size < 1 {
		// Nothing is drawn at no pixels, and the arithmetic below divides by the
		// size: a caller that worked one out and got zero is given the smallest mark
		// every desktop reads rather than a panic.
		size = defaultSize
	}
	const ss = 4
	n := size * ss
	canvas := image.NewRGBA(image.Rect(0, 0, n, n))

	// The seal's outer edge is put on the edge of the box, not at the margin the
	// drawing leaves around it: a mark that does not fill its square reads as
	// smaller than the icons beside it in the tray, and at 16 px the ring has no
	// pixel to spare.
	d := drawer{img: canvas, mid: n / 2, unit: float64(n) / (2 * (sealRadius + sealWidth/2))}

	d.seal(accent, ringWidth(size))
	d.carrot(size >= detailSize)
	d.signal(accent, size >= detailSize)

	return downscale(canvas, size)
}

// defaultSize is the mark's size when the caller asks for one that cannot be
// drawn: 16 px, the smallest a tray and a window title bar both show.
const defaultSize = 16

// px rounds a coordinate, so the shape is not skewed to one side by truncation
// towards zero for positive and negative values.
func px(v float64) int { return int(math.Round(v)) }

// PNG returns the mark encoded as PNG, the format the Linux and macOS tray
// backends want.
func PNG(size int, accent color.RGBA) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, Icon(size, accent)); err != nil {
		return nil
	}
	return buf.Bytes()
}

// darken mixes a colour towards black. The top half of the ring of the seal
// takes a darker tone of the accent, so the mark stays one identity, tinted by
// the session state.
func darken(c color.RGBA, amount float64) color.RGBA {
	mix := func(v uint8) uint8 {
		out := float64(v) * (1 - amount)
		return uint8(math.Max(0, out))
	}
	return color.RGBA{R: mix(c.R), G: mix(c.G), B: mix(c.B), A: c.A}
}

// drawer maps the design grid onto the supersampled canvas.
type drawer struct {
	img  *image.RGBA
	mid  int     // the pixel the seal's centre sits on
	unit float64 // canvas pixels per design unit
}

// at maps one coordinate of the design grid, so a shape written in design units
// needs no arithmetic of its own.
func (d drawer) at(v float64) int { return px(float64(d.mid) + (v-designGrid/2)*d.unit) }

// length maps a length in design units to whole canvas pixels.
func (d drawer) length(v float64) int { return px(v * d.unit) }

// canvas maps a point of the design grid onto the canvas in real numbers, which
// is what the outline filler needs: it interpolates between the points it is
// given, and a row that is rounded to a pixel before it is filled lands on the
// wrong side of the outline's edge.
func (d drawer) canvas(x, y float64) point {
	return point{
		x: float64(d.mid) + (x-designGrid/2)*d.unit,
		y: float64(d.mid) + (y-designGrid/2)*d.unit,
	}
}

// carrot maps a point of the carrot's own grid onto the canvas, through the
// shrink and the drop the vegetable is placed with.
func (d drawer) carrotAt(x, y float64) point {
	return d.canvas(designGrid/2+carrotScale*(x-designGrid/2), carrotDrop+carrotScale*(y-designGrid/2))
}

// seal draws the ring the mark sits in. Its upper half is a darker tone of the
// accent and its lower half the accent itself, so the seal has some depth: a
// ring of one flat colour reads as a drawn circle, and a ring of another hue
// reads as another mark. The band is filled from the distance to the centre
// rather than as a disc with a hole punched in it, so the two halves meet
// without a seam and the ring cannot come out broken.
func (d drawer) seal(accent color.RGBA, width float64) {
	// The outer edge is the box edge at every size and the stroke grows inwards,
	// so a mark drawn at a small size is no larger than one drawn at a large one.
	outer := d.length(sealRadius + sealWidth/2)
	inner := d.length(sealRadius + sealWidth/2 - width)
	dark := darken(accent, 0.38)
	for y := d.mid - outer; y <= d.mid+outer; y++ {
		for x := d.mid - outer; x <= d.mid+outer; x++ {
			if dd := dist2(x, y, d.mid, d.mid); dd > outer*outer || dd < inner*inner {
				continue
			}
			c := accent
			if y < d.mid {
				c = dark
			}
			d.img.SetRGBA(x, y, c)
		}
	}
}

// carrot draws the vegetable: three leaves over an orange body whose flat top
// carries a darker shoulder, the sides running together to a point on the
// seal's axis. The point is what makes it a carrot rather than a lozenge at the
// sizes the tray asks for, so it is drawn at every size; the three marks down
// the body need detailSize pixels to be anything but a smudge, so they are not.
func (d drawer) carrot(detail bool) {
	var p carrotPath
	p.d = d

	// The two side leaves: the left one in the dark green, the right one in the
	// light one, so the pair reads as two leaves and not as one broad one.
	p.start(64, 34)
	p.curve(56, 22, 44, 16, 30, 16)
	p.curve(40, 30, 50, 34, 64, 34)
	p.fill(leafDark)

	p.start(64, 34)
	p.curve(74, 20, 86, 13, 100, 12)
	p.curve(94, 28, 84, 33, 64, 34)
	p.fill(leafLight)

	// The middle leaf is drawn last, the way the drawing stacks it, so its base
	// covers the two side leaves where all three meet.
	p.start(64, 34)
	p.curve(63, 22, 65, 14, 67, 6)
	p.curve(74, 17, 72, 28, 64, 34)
	p.fill(leafDark)

	// The body: a flat top with the least curve in it, then two sides that meet
	// at the point. The sides are one curve mirrored about x=64, so the mark is
	// symmetric about the seal's axis.
	p.start(50, 46)
	p.curve(58, 41, 70, 41, 78, 46)
	p.curve(77, 66, 71, 86, 64, 100)
	p.curve(57, 86, 51, 66, 50, 46)
	p.fill(carrotBody)

	// The shoulder: the darker cap on the body's flat top, which is what makes
	// the orange read as a root with a top rather than a blob.
	p.start(50, 46)
	p.curve(58, 41, 70, 41, 78, 46)
	p.lineTo(77.5, 53)
	p.curve(70, 49, 58, 49, 50.5, 53)
	p.fill(carrotShoulder)

	if !detail {
		return
	}
	d.stroke(56, 63, 70, 60, 3.2, carrotShoulder)
	d.stroke(55, 74, 68, 71, 3.2, carrotShoulder)
	d.stroke(57, 85, 66, 83, 3.2, carrotShoulder)
}

// signal draws the two arcs beside the carrot: the mark has connected itself,
// which is what the program does for the session. They are one arc echoed at
// two radii about the same centre, the inner one in the accent and the outer
// one faint, so the pair reads as one signal rather than two strokes of equal
// weight. The faint arc is detail for the same reason the marks are.
func (d drawer) signal(accent color.RGBA, echo bool) {
	const (
		arcWidth  = 3.6   // the stroke the arcs are drawn with
		arcX      = 86.25 // their common centre, in design units
		arcY      = 57.0
		innerR    = 12.0 // the solid arc
		innerHalf = 35.7 // half of the span it covers, in degrees
		outerR    = 19.0 // the faint arc, which sweeps a little further
		outerHalf = 39.2
	)
	cx, cy := d.at(arcX), d.at(arcY)
	// The arcs are strokes, so each band runs half its width either side of the
	// radius it is drawn at.
	fillArc(d.img, cx, cy, d.length(innerR+arcWidth/2), d.length(innerR-arcWidth/2), -innerHalf, innerHalf, accent)
	if !echo {
		return
	}
	faint := accent
	faint.A = echoAlpha
	fillArc(d.img, cx, cy, d.length(outerR+arcWidth/2), d.length(outerR-arcWidth/2), -outerHalf, outerHalf, faint)
}

// point is a place on the canvas in real numbers.
type point struct{ x, y float64 }

// span is the distance between two canvas points.
func span(a, b point) float64 { return math.Hypot(b.x-a.x, b.y-a.y) }

// cubicPoint is the point at t along the cubic Bézier through the four points.
func cubicPoint(p0, c0, c1, p1 point, t float64) point {
	u := 1 - t
	b0, b1, b2, b3 := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
	return point{
		x: b0*p0.x + b1*c0.x + b2*c1.x + b3*p1.x,
		y: b0*p0.y + b1*c0.y + b2*c1.y + b3*p1.y,
	}
}

// carrotPath collects one closed outline of the carrot. It is written in the
// carrot's own design grid, because that is the grid the drawing is in, and
// every point it is given is mapped onto the canvas as it is added.
type carrotPath struct {
	d    drawer
	pts  []point
	last point // in carrot design units, where the next segment starts
}

// start begins an outline at (x,y), keeping the buffer the last one used.
func (p *carrotPath) start(x, y float64) {
	p.last = point{x, y}
	p.pts = append(p.pts[:0], p.d.carrotAt(x, y))
}

// curve adds the cubic Bézier from the last point to (x,y) through the two
// control points, sampled about once per canvas pixel of its control polygon.
// A curve has no rows of its own: the scanline filler below needs a vertex in
// every row the outline crosses, or the row between two samples is left
// unfilled and the carrot comes out ruled like lined paper.
func (p *carrotPath) curve(cx0, cy0, cx1, cy1, x, y float64) {
	from, c0, c1, to := p.last, point{cx0, cy0}, point{cx1, cy1}, point{x, y}
	length := (span(from, c0) + span(c0, c1) + span(c1, to)) * carrotScale * p.d.unit
	steps := int(math.Ceil(length))
	if steps < 8 {
		steps = 8
	}
	for i := 1; i <= steps; i++ {
		q := cubicPoint(from, c0, c1, to, float64(i)/float64(steps))
		p.pts = append(p.pts, p.d.carrotAt(q.x, q.y))
	}
	p.last = to
}

// lineTo adds the straight segment to (x,y).
func (p *carrotPath) lineTo(x, y float64) {
	p.last = point{x, y}
	p.pts = append(p.pts, p.d.carrotAt(x, y))
}

// fill fills the outline collected so far. It closes the outline itself, so a
// shape is stated as the drawing states it and needs no redundant last point.
func (p *carrotPath) fill(c color.RGBA) { fillPath(p.d.img, p.pts, c) }

// stroke draws a round capped line between two points of the carrot's grid.
// The marks down the body are strokes in the drawing, and a stroke a pixel wide
// would be lost in the box filter: each step along the line stamps a filled
// disc, so the width holds and the ends come out round without a cap of their
// own.
func (d drawer) stroke(x0, y0, x1, y1, width float64, c color.RGBA) {
	a, b := d.carrotAt(x0, y0), d.carrotAt(x1, y1)
	steps := int(math.Ceil(span(a, b)))
	if steps < 1 {
		steps = 1
	}
	r := int(math.Ceil(width / 2 * carrotScale * d.unit))
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		fillCircle(d.img, px(a.x+t*(b.x-a.x)), px(a.y+t*(b.y-a.y)), r, c)
	}
}

// fillPath fills a closed outline given in canvas space, one pixel row at a
// time: for each row it takes the points where the outline crosses the row's
// middle, sorts them and fills the spans between them. That is what lets the
// carrot be a curve with a point in it rather than a stack of rectangles, and
// it is why the outline was sampled into points above.
func fillPath(img *image.RGBA, outline []point, c color.RGBA) {
	if len(outline) < 3 {
		return
	}
	low, high := outline[0].y, outline[0].y
	for _, q := range outline[1:] {
		low, high = math.Min(low, q.y), math.Max(high, q.y)
	}
	var cross []float64
	for y := int(math.Floor(low)); y <= int(math.Ceil(high)); y++ {
		row := float64(y) + 0.5
		cross = cross[:0]
		for i, a := range outline {
			b := outline[(i+1)%len(outline)]
			if (a.y <= row) == (b.y <= row) {
				continue
			}
			cross = append(cross, a.x+(row-a.y)*(b.x-a.x)/(b.y-a.y))
		}
		sort.Float64s(cross)
		for i := 0; i+1 < len(cross); i += 2 {
			from := int(math.Ceil(cross[i] - 0.5))
			to := int(math.Ceil(cross[i+1]-0.5)) - 1
			for x := from; x <= to; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// downscale box filters an image by an integer factor, averaging in
// premultiplied space so transparent edges do not darken.
func downscale(src *image.RGBA, size int) *image.RGBA {
	n := src.Bounds().Dx()
	factor := n / size
	if factor < 1 {
		factor = 1
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var sr, sg, sb, sa uint32
			for dy := 0; dy < factor; dy++ {
				for dx := 0; dx < factor; dx++ {
					c := src.RGBAAt(x*factor+dx, y*factor+dy)
					a := uint32(c.A)
					sr += uint32(c.R) * a
					sg += uint32(c.G) * a
					sb += uint32(c.B) * a
					sa += a
				}
			}
			if sa == 0 {
				continue
			}
			// The sums are colour times alpha, which is what a premultiplied
			// pixel holds, so they are divided by the alpha they were weighted
			// with and then by the coverage that averages them - not by the
			// alpha of the result, which would store a colour brighter than the
			// alpha it belongs to. An image.RGBA is premultiplied, and a value
			// brighter than its own alpha is what the PNG encoder reads as a
			// saturated fringe, and what a toolkit reading Pix sees as one.
			count := 255 * uint32(factor*factor)
			out.SetRGBA(x, y, color.RGBA{
				R: uint8(sr / count),
				G: uint8(sg / count),
				B: uint8(sb / count),
				A: uint8(sa / uint32(factor*factor)),
			})
		}
	}
	return out
}

func fillCircle(img *image.RGBA, cx, cy, r int, c color.RGBA) {
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if dist2(x, y, cx, cy) <= r*r {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// fillArc draws the part of a ring between two angles in degrees, measured
// clockwise from the positive x axis with y pointing down. The angle is stepped
// so that the arc moves half a pixel per step whatever the radius is: a fixed
// step that is fine on the small radii leaves the outer ones broken into dots.
func fillArc(img *image.RGBA, cx, cy, rOuter, rInner int, fromDeg, toDeg float64, c color.RGBA) {
	step := 0.5
	if rOuter > 0 {
		if finer := 28.65 / float64(rOuter); finer < step {
			step = finer
		}
	}
	for deg := fromDeg; deg <= toDeg; deg += step {
		rad := deg * math.Pi / 180
		for r := rInner; r <= rOuter; r++ {
			x := cx + px(math.Cos(rad)*float64(r))
			y := cy + px(math.Sin(rad)*float64(r))
			img.SetRGBA(x, y, c)
		}
	}
}

func dist2(x0, y0, x1, y1 int) int {
	dx, dy := x0-x1, y0-y1
	return dx*dx + dy*dy
}
