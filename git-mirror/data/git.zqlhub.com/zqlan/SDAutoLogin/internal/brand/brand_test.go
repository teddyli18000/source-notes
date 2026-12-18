package brand

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// drawnSizes are the sizes the program actually asks for: the Windows tray
// follows the system small icon metric, which is 16 px on a classic display and
// larger when it is scaled, the Linux and macOS tray puts up 22 px, and the
// build time icon generator draws the larger ones for the executables.
var drawnSizes = []int{16, 22, 24, 32, 48, 64}

// accents are every tint the mark is drawn with, the fixed identity plus one per
// session state.
var accents = []color.RGBA{AccentBrand, AccentOnline, AccentOffline, AccentUnknown, AccentBusy, AccentError}

// carrotPalette is the fixed half of the mark: the colours that do not follow
// the accent, so the vegetable is the same carrot in every session state.
var carrotPalette = []color.RGBA{carrotBody, carrotShoulder, leafDark, leafLight}

// TestTheMarkIsDrawnAtTheSizeThatWasAsked covers the contract of the whole
// package: a caller that asks for 22 px gets a 22 px square at the origin, in a
// buffer the tray toolkits can read straight through.
func TestTheMarkIsDrawnAtTheSizeThatWasAsked(t *testing.T) {
	for _, size := range drawnSizes {
		img := Icon(size, AccentBrand)
		if got, want := img.Bounds(), image.Rect(0, 0, size, size); got != want {
			t.Errorf("Icon(%d) has bounds %v, want %v", size, got, want)
			continue
		}
		// A toolkit converts the buffer to its own surface without asking how
		// long it is, so it has to be the tight size*size*4 bytes of an RGBA
		// square, not a padded image.
		if got, want := len(img.Pix), 4*size*size; got != want {
			t.Errorf("Icon(%d) has %d bytes of pixels, want %d", size, got, want)
		}
		if got, want := img.Stride, 4*size; got != want {
			t.Errorf("Icon(%d) has a stride of %d bytes, want %d", size, got, want)
		}
	}
}

// TestTheSealIsRoundAndFillsItsBox covers the two things a reader sees first:
// the mark is a disc, so its corners are empty and it sits on any panel colour,
// and it fills the box, so it does not look shrunken next to the other icons in
// the tray.
func TestTheSealIsRoundAndFillsItsBox(t *testing.T) {
	for _, size := range drawnSizes {
		img := Icon(size, AccentBrand)
		corners := [][2]int{{0, 0}, {size - 1, 0}, {0, size - 1}, {size - 1, size - 1}}
		for _, c := range corners {
			if got := img.RGBAAt(c[0], c[1]); got.A != 0 {
				t.Errorf("Icon(%d): the corner at (%d,%d) is %v, want it transparent so the seal reads as a circle", size, c[0], c[1], got)
			}
		}
		if img.RGBAAt(size/2, 0).A == 0 {
			t.Errorf("Icon(%d): nothing is drawn where the seal meets the middle of the top edge", size)
		}
		if img.RGBAAt(size/2, size-1).A == 0 {
			t.Errorf("Icon(%d): nothing is drawn where the seal meets the middle of the bottom edge", size)
		}
	}
}

// TestNoColourIsLeftUnderAFullyTransparentPixel covers how the mark composites:
// a pixel nothing was drawn in must be empty, all four channels, or its colour
// would show as a fringe around the seal on a panel of a different colour. The
// downscale only keeps this true because it averages in premultiplied space.
func TestNoColourIsLeftUnderAFullyTransparentPixel(t *testing.T) {
	for _, size := range drawnSizes {
		img := Icon(size, AccentBrand)
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				c := img.RGBAAt(x, y)
				if c.A != 0 || c == (color.RGBA{}) {
					continue
				}
				t.Fatalf("Icon(%d): the transparent pixel (%d,%d) still carries colour %v", size, x, y, c)
			}
		}
	}
}

// TestTheEdgeIsSoftenedOnlyInSupersampledSteps covers the granularity of the
// anti-aliased rim. The mark is drawn at four times the asked size and box
// filtered down, so an edge pixel is a whole number of sixteenths of coverage
// and nothing in between: an alpha of any other value means the edge is being
// averaged by something other than that filter, and the rim would be blurred or
// stepped where it used to be neither.
//
// Two opacities are drawn: everything but the echo of the signal arc is at full
// strength, and the echo is the accent at echoAlpha. The echo sits less than a
// pixel from the solid arc, so one pixel can hold subpixels of both, and what
// the test allows is therefore every sum of sixteen subpixel tones - and nothing
// else. A softened edge is a whole number of subpixels of ink, never a value
// that came out of a filter which averaged further than that.
func TestTheEdgeIsSoftenedOnlyInSupersampledSteps(t *testing.T) {
	const subpixels = 4 * 4
	allowed := make(map[uint8]bool, (subpixels+1)*(subpixels+2)/2)
	for solid := 0; solid <= subpixels; solid++ {
		for echo := 0; solid+echo <= subpixels; echo++ {
			sum := uint32(solid)*0xFF + uint32(echo)*uint32(echoAlpha)
			allowed[uint8(sum/subpixels)] = true
		}
	}

	for _, size := range drawnSizes {
		img := Icon(size, AccentBrand)
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if a := img.RGBAAt(x, y).A; !allowed[a] {
					t.Fatalf("Icon(%d): the pixel (%d,%d) has alpha %d, which no whole number of the 16 subpixels per pixel can produce", size, x, y, a)
				}
			}
		}
	}
}

// TestTheSealTakesTheAccentAndTheCarrotKeepsItsColours covers what the two
// halves of the mark are for: the accent is the session state, so the state has
// to reach the drawing exactly, and the carrot keeps its own orange and greens,
// so it is the same vegetable in every state and the tray tells them apart by
// the seal alone.
func TestTheSealTakesTheAccentAndTheCarrotKeepsItsColours(t *testing.T) {
	for _, size := range []int{16, 22, 32, 64} {
		if !carrotInk(Icon(size, AccentBrand)) {
			t.Errorf("Icon(%d) draws no pixel of the carrot's own colours", size)
		}
	}

	// The vegetable is drawn over empty canvas and never over the seal, so its
	// pixels do not change with the accent at all. Counting them is therefore an
	// exact check that the fixed half of the mark is fixed.
	want := countCarrot(Icon(22, AccentBrand))
	if want == 0 {
		t.Fatalf("Icon(22) draws nothing of the carrot")
	}
	for _, accent := range accents {
		if got := countCarrot(Icon(22, accent)); got != want {
			t.Errorf("Icon(22, %v) draws %d pixels of carrot, want the %d of every other state: the vegetable is following the accent", accent, got, want)
		}
		img := Icon(22, accent)
		tinted := false
		for i := 0; i+3 < len(img.Pix) && !tinted; i += 4 {
			tinted = (color.RGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]}) == accent
		}
		if !tinted {
			t.Errorf("Icon(22, %v) has no pixel of the accent itself, so the mark is not tinted by the state", accent)
		}
	}

	// Every colour of that palette has to be used, or one of the leaves, the
	// shoulder or the body has been lost. 32 px is the size the drawing is
	// complete at, so it is where all four are asked for by name.
	img := Icon(32, AccentBrand)
	seen := make(map[color.RGBA]bool)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		seen[color.RGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]}] = true
	}
	for _, want := range carrotPalette {
		if !seen[want] {
			t.Errorf("Icon(32) draws no pixel of %v, so part of the carrot is missing", want)
		}
	}
}

// TestTheRingIsADarkerToneOfTheAccent covers the depth of the seal. The upper
// half of the ring is the same identity as the disc, so it may only be a darker
// version of the same colour: a ring of the accent itself would flatten the
// mark, and one of another hue would read as a different icon.
func TestTheRingIsADarkerToneOfTheAccent(t *testing.T) {
	for _, size := range []int{16, 22, 32, 64} {
		img := Icon(size, AccentBrand)

		// Only the ring is drawn on the middle column above the centre, so the
		// first pixel down that column that has any coverage at all carries the
		// ring's colour.
		var ring color.RGBA
		found := false
		for y := 0; y < size/2 && !found; y++ {
			if c := img.RGBAAt(size/2, y); c.A != 0 {
				ring, found = c, true
			}
		}
		if !found {
			t.Fatalf("Icon(%d): the middle column is transparent above the centre, so the seal has no ring", size)
		}
		// That first pixel is only partly covered, being where the circle cuts
		// the rim, and the buffer holds premultiplied pixels, so the colour is
		// read back the way the PNG encoder reads it. What must not happen is
		// that the averaging darkens or shifts it: the transparent neighbours
		// around the rim may lower its coverage, not touch its colour, which is
		// what a rim mixed in straight RGB comes out blackened from. What is left
		// of the check is the rounding of the premultiplied value, so a couple of
		// levels of slack are allowed.
		got := color.NRGBAModel.Convert(ring).(color.NRGBA)
		want := darken(AccentBrand, 0.38)
		if off := spread(got.R, got.G, got.B, want); off > 2 {
			t.Errorf("Icon(%d): the partly covered rim is %v, want the ring's own colour %v (off by %d)", size, got, want, off)
		}
		if got.R > AccentBrand.R || got.G > AccentBrand.G || got.B > AccentBrand.B {
			t.Errorf("Icon(%d): the ring %v is not darker than the accent %v", size, got, AccentBrand)
		}
		if got.R == AccentBrand.R && got.G == AccentBrand.G && got.B == AccentBrand.B {
			t.Errorf("Icon(%d): the ring is the accent itself, so the seal has no depth", size)
		}
	}
}

// TestTheRingIsDrawnAllTheWayRound covers the one line of the mark that has to
// survive every size: the seal. A ring with a gap in it stops reading as a seal
// and starts reading as two arcs, and at 16 px there is no room to trade a pixel
// of it away, so the ring is walked rather than sampled in a few places.
func TestTheRingIsDrawnAllTheWayRound(t *testing.T) {
	for _, size := range []int{16, 20, 22, 24, 32, 48, 64, 128} {
		img := Icon(size, AccentBrand)
		// The stroke in pixels: the outer edge is the edge of the box and the
		// stroke is ringWidth of the 115 design units the box spans. A pixel
		// cannot be asked about the middle of the stroke alone - at 16 px the
		// stroke is a pixel and a quarter, and a pixel centre can miss it by
		// more than that - so each angle is credited with the best covered pixel
		// it has on its own radial line, and a hole is a line with none.
		mid := float64(size) / 2
		outer := mid
		inner := mid - ringWidth(size)*float64(size)/115

		const steps = 720
		for i := 0; i < steps; i++ {
			a := 2 * math.Pi * float64(i) / steps
			best := uint8(0)
			for r := inner + 0.1; r <= outer-0.1; r += 0.1 {
				x := int(math.Round(mid + math.Cos(a)*r))
				y := int(math.Round(mid + math.Sin(a)*r))
				if c := img.RGBAAt(x, y); c.A > best {
					best = c.A
				}
			}
			if best < 128 {
				t.Fatalf("Icon(%d): the ring has a hole at %d degrees, where its best covered pixel is %d/255", size, i*360/steps, best)
			}
		}
	}
}

// TestTheCarrotHangsPointDownInsideTheRing covers the shape of the vegetable as
// a reader sees it: the leaves are above the seal's centre, the point of the
// body is below it and on the axis, and the whole of it stays inside the ring,
// so a mark that was placed wrong or scaled too far is caught rather than merely
// drawn differently.
func TestTheCarrotHangsPointDownInsideTheRing(t *testing.T) {
	for _, size := range []int{16, 22, 32, 48, 64, 128} {
		img := Icon(size, AccentBrand)
		mid := float64(size) / 2
		inner := mid - ringWidth(size)*float64(size)/115

		leafTop, bodyBottom, pointX := size, -1, -1
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if !isCarrot(img.RGBAAt(x, y)) {
					continue
				}
				if d := math.Hypot(float64(x)+0.5-mid, float64(y)+0.5-mid); d > inner+0.5 {
					t.Fatalf("Icon(%d): the carrot pixel (%d,%d) is outside the ring, so the vegetable runs into the seal", size, x, y)
				}
				if y < leafTop {
					leafTop = y
				}
				if y > bodyBottom {
					bodyBottom, pointX = y, x
				}
			}
		}
		if bodyBottom < 0 {
			t.Fatalf("Icon(%d): nothing of the carrot was drawn", size)
		}
		if float64(leafTop)+0.5 >= mid {
			t.Errorf("Icon(%d): the carrot starts at row %d, at or below the centre %v: the leaves are not above it", size, leafTop, mid)
		}
		if float64(bodyBottom)+0.5 <= mid+float64(size)/8 {
			t.Errorf("Icon(%d): the carrot ends at row %d, not far enough below the centre %v to hang", size, bodyBottom, mid)
		}
		if d := math.Abs(float64(pointX) + 0.5 - mid); d > 1.5 {
			t.Errorf("Icon(%d): the point of the carrot is %v px off the seal's axis, want it on it", size, d)
		}
	}
}

// TestEachSessionStateTintsTheMarkDifferently covers the reason the accent is an
// argument at all: the tray tells the states apart by colour and nothing else,
// so two states that drew the same mark would be indistinguishable.
func TestEachSessionStateTintsTheMarkDifferently(t *testing.T) {
	seen := make(map[string]color.RGBA, len(accents))
	for _, accent := range accents {
		key := string(Icon(22, accent).Pix)
		if other, twice := seen[key]; twice {
			t.Errorf("the accents %v and %v draw the same mark, so two session states would look alike in the tray", other, accent)
			continue
		}
		seen[key] = accent
	}
}

// TestTheSameCallDrawsTheSameMark covers what the tray relies on across a
// refresh: the icon is redrawn on every state change, and a drawing that varied
// between calls would make it flicker between two shapes of the same state.
func TestTheSameCallDrawsTheSameMark(t *testing.T) {
	for _, size := range drawnSizes {
		if first, second := Icon(size, AccentOnline), Icon(size, AccentOnline); !bytes.Equal(first.Pix, second.Pix) {
			t.Errorf("Icon(%d) drew two different marks", size)
		}
		if first, second := PNG(size, AccentOnline), PNG(size, AccentOnline); !bytes.Equal(first, second) {
			t.Errorf("PNG(%d) encoded two different images", size)
		}
	}
}

// TestASizeThatCannotBeDrawnIsTheSmallestMark covers a size that came out of an
// arithmetic nobody checked: the mark is drawn at the default rather than
// dividing by zero, which is a panic in a background program with no console.
func TestASizeThatCannotBeDrawnIsTheSmallestMark(t *testing.T) {
	for _, size := range []int{0, -1, -22} {
		mark := Icon(size, AccentBrand)
		if mark == nil {
			t.Fatalf("Icon(%d) drew nothing", size)
		}
		if got := mark.Bounds().Dx(); got != defaultSize {
			t.Errorf("Icon(%d) drew a %d px mark, want the default %d", size, got, defaultSize)
		}
		if png := PNG(size, AccentBrand); len(png) == 0 {
			t.Errorf("PNG(%d) produced nothing", size)
		}
	}
}

// TestThePNGIsAnImageOfTheAskedSize covers what the Linux and macOS trays hand
// to their toolkit: the encoded mark has to decode to the same square, with the
// alpha channel intact, since a transparent corner is what keeps it round there.
func TestThePNGIsAnImageOfTheAskedSize(t *testing.T) {
	for _, size := range drawnSizes {
		data := PNG(size, AccentOnline)
		if len(data) == 0 {
			t.Fatalf("PNG(%d) is empty", size)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("PNG(%d) does not decode: %v", size, err)
		}
		if got, want := img.Bounds(), image.Rect(0, 0, size, size); got != want {
			t.Errorf("PNG(%d) decodes to %v, want %v", size, got, want)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Errorf("PNG(%d): the top left corner came back with alpha %d, want it transparent", size, a)
		}
	}
}

// countCarrot is how many pixels of the mark the carrot's own colours cover.
func countCarrot(img *image.RGBA) int {
	n := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if isCarrot(img.RGBAAt(x, y)) {
				n++
			}
		}
	}
	return n
}

// carrotInk reports whether any pixel of the mark is one of the carrot's own
// colours.
func carrotInk(img *image.RGBA) bool { return countCarrot(img) > 0 }

// isCarrot reports whether a pixel is one of the carrot's own colours, or one of
// them blended with the transparent background: the vegetable is drawn over
// empty canvas and never over the seal, so its pixels keep their hue at any
// coverage and can be told from the seal's by colour alone. The tolerance is
// what reading a premultiplied pixel back into its own colour costs.
func isCarrot(c color.RGBA) bool {
	if c.A == 0 {
		return false
	}
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	for _, want := range carrotPalette {
		if abs(int(n.R)-int(want.R)) <= 6 && abs(int(n.G)-int(want.G)) <= 6 && abs(int(n.B)-int(want.B)) <= 6 {
			return true
		}
	}
	return false
}

// spread is how far a colour read back from the buffer is from the colour it was
// drawn as, in the channel it is furthest off in.
func spread(r, g, b uint8, want color.RGBA) int {
	worst := abs(int(r) - int(want.R))
	if d := abs(int(g) - int(want.G)); d > worst {
		worst = d
	}
	if d := abs(int(b) - int(want.B)); d > worst {
		worst = d
	}
	return worst
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
