package chat

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/encode/raster"
	"github.com/caelyreth/untie/encode/svg"
	"github.com/caelyreth/untie/source"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/shepardxia/shepr/third_party/untie"
)

// An actual reply lets text-only terminals and panes with graphics disabled
// choose the same fallback without guessing from TERM.
const mathQueryID = 31

var mathGraphicsQuery = ansi.KittyGraphics([]byte("AAAA"), "a=q", fmt.Sprintf("i=%d", mathQueryID), "f=24", "s=1", "v=1")

// A new room can start in a terminal with drawings still in its scrollback.
var firstImageID = rand.Uint32()
var imageSerial atomic.Uint32

type paneMath struct {
	graphics     bool
	cellW, cellH int
	ink          color.NRGBA
}

// Lete Sans Math 0.63, from CTAN. See fonts/LICENSE.txt.
//
//go:embed fonts/LeteSansMath.otf
var mathFont []byte

var mathEngine = sync.OnceValues(func() (*untie.Renderer, error) {
	fonts, err := untie.LoadMathFont(mathFont)
	if err != nil {
		return nil, err
	}
	return untie.NewRenderer(fonts, untie.RendererOptions{CacheEntries: 64})
})

func (r terminalMarkdown) displayMath(expr []byte, width int) string {
	indent := strings.Repeat(" ", min(2, max(0, width-2)))
	width -= len(indent)
	source := strings.TrimSpace(string(expr))
	block := r.typeset(source, width, false)
	if block == "" {
		block = lipgloss.Wrap(source, width, "")
	}
	return indent + strings.ReplaceAll(block, "\n", "\n"+indent)
}

// Use the font's own math metrics and keep the finished formula together.
// Only the typesetter gets to choose where an equation can break.
func (r terminalMarkdown) typeset(formula string, width int, inline bool) string {
	if len(formula) > 16<<10 {
		return ""
	}
	engine, err := mathEngine()
	if err != nil {
		return ""
	}
	cw, ch := r.math.cellW, r.math.cellH
	if cw == 0 || ch == 0 {
		cw, ch = 10, 20
	}
	mode := untie.Display
	if inline {
		mode = untie.Inline
	}
	// Cell height includes line leading. Infer a body em from the monospace
	// advance, capped by the row height for tightly spaced terminals.
	em := min(float32(cw)/0.6, 0.75*float32(ch))
	req := untie.RenderRequest{Mode: mode, Style: untie.Style{Size: em, GenerateAlt: inline}}
	layout := func() *display.Box {
		res, err := engine.Render(context.Background(), formula, req)
		if err != nil {
			return nil
		}
		for _, diag := range res.Diagnostics {
			if diag.Severity == source.SeverityError || diag.Code == source.CodeMissingGlyph {
				return nil
			}
		}
		return res.Box
	}
	box := layout()
	if box == nil {
		return ""
	}
	if inline && isMathWord(box) {
		return box.Alt.Text
	}
	if r.math.graphics && width > 0 {
		if px := float32(width * cw); !inline && box.Bounds().Width > px {
			req.Style.MaxWidth = px
			if wrapped := layout(); wrapped != nil && wrapped.Bounds().Width < box.Bounds().Width {
				box = wrapped
			}
		}
		if cells := r.math.place(box, width, cw, ch, inline, r.uploads); cells != "" {
			return cells
		}
	}
	if inline {
		// A linear transcription such as A_e^′ loses the grouping of A_{e'}.
		if strings.ContainsAny(box.Alt.Text, "^_") {
			return formula
		}
		return box.Alt.Text
	}
	if r.dir == "" {
		return ""
	}
	link := equationLink(r.dir, formula, box, width)
	if link == "" {
		return ""
	}
	return lipgloss.Wrap(formula, width, "") + "\n" + link
}

// A variable, function reference like N(x), or Unicode power can be a text
// run. Leave math alphabets, named operators and shaped constructs to TeX.
func isMathWord(box *display.Box) bool {
	// The typesetter marks infix operators as break opportunities. Their
	// surrounding TeX spacing is lost in the alternative text.
	return len(box.Breaks) == 0 && box.Alt.Description != nil &&
		!strings.ContainsAny(box.Alt.Text, "^_") && nativeInline(box.Alt.Description.Root)
}

func nativeInline(n display.AltNode) bool {
	switch n.Kind {
	case display.AltKindRow, display.AltKindGlyph, display.AltKindText, display.AltKindSpace, display.AltKindScripts:
		if n.Variant != "" && n.Variant != display.AltVariantNormal {
			return false
		}
		for _, part := range n.Parts {
			if !nativeInline(part.Node) {
				return false
			}
		}
		return true
	}
	return false
}

// Fit the glyphs to one terminal baseline without resizing them. The returned
// origin positions the supersampled raster, including its antialiasing pad.
func inlinePlacement(box *display.Box, cw, ch, pad int) (int, image.Point) {
	if len(box.Items) == 0 {
		return 0, image.Point{}
	}
	baseline := float32(math.Round(0.78 * float64(ch)))
	left, right := box.Items[0].Bound.X, box.Items[0].Bound.X
	for _, item := range box.Items {
		ink := item.Bound
		if baseline+ink.Y < 0 || baseline+ink.Y+ink.Height > float32(ch) {
			return 0, image.Point{}
		}
		left, right = min(left, ink.X), max(right, ink.X+ink.Width)
	}
	// Round the advance to the nearest cell that still fits the ink. Rounding
	// up unconditionally can leave an entire blank cell before punctuation.
	cols := max(math.Round(float64(box.Width)/float64(cw)), math.Ceil(float64(right-left)/float64(cw)))
	advance := float32(cols) * float32(cw)
	start := min(max((advance-box.Width)/2, -left), advance-right)
	b := box.Bounds()
	origin := image.Pt(int(math.Round(2*float64(b.X+start)))-2*pad, int(math.Round(2*float64(b.Y+baseline)))-2*pad)
	return int(cols), origin
}

func (p *paneMath) place(box *display.Box, width, cw, ch int, inline bool, uploads *strings.Builder) string {
	b := box.Bounds()
	if b.Width <= 0 || b.Height <= 0 {
		return ""
	}
	const pad = 1 // antialiasing at the image boundary
	const maxPixels = 2_000_000
	cols, rows, scale := 0, 1, 1.0
	var origin image.Point
	if inline {
		if b.Width*b.Height > maxPixels {
			return ""
		}
		cols, origin = inlinePlacement(box, cw, ch, pad)
	} else {
		scale = min(1, float64(width*cw-2*pad)/float64(b.Width))
		cols = min(width, int(math.Ceil((float64(b.Width)*scale+2*pad)/float64(cw))))
		rows = int(math.Ceil((float64(b.Height)*scale + 2*pad) / float64(ch)))
	}
	// Below this size subscripts become hard to read. Keep a full-size drawing.
	if scale < 0.75 || cols < 1 || cols > min(width, 255) || rows < 1 || rows > 255 || cols*cw*rows*ch > maxPixels {
		return ""
	}
	opts := raster.DefaultOptions()
	opts.Padding, opts.Scale = float32(2*pad), float32(2*scale)
	opts.Palette.Ink = p.ink
	if opts.Palette.Ink.A == 0 {
		opts.Palette.Ink = color.NRGBA{R: 220, G: 220, B: 220, A: 255}
	}
	ink, err := raster.Encode(box, &opts)
	if err != nil {
		return ""
	}
	// Pad to whole cells so the terminal never stretches one axis. Inline
	// boxes share a text baseline, even for a lone comma or a descender.
	canvas := image.NewRGBA(image.Rect(0, 0, 2*cols*cw, 2*rows*ch))
	if !inline {
		origin.Y = (canvas.Rect.Dy() - ink.Rect.Dy()) / 2
	}
	draw.Draw(canvas, ink.Rect.Add(origin), ink, image.Point{}, draw.Src)
	id := int((firstImageID+imageSerial.Add(1))%0xffffff) + 1
	placement := kitty.Options{
		Action: kitty.TransmitAndPut, Format: kitty.PNG, Transmission: kitty.Direct,
		ID: id, Columns: cols, Rows: rows, VirtualPlacement: true, Chunk: true, Quiet: 2,
	}
	if err := kitty.EncodeGraphics(uploads, canvas, &placement); err != nil {
		return ""
	}
	// Unicode placements follow their cells through native terminal scrollback.
	var grid strings.Builder
	for y := 0; y < rows; y++ {
		if y > 0 {
			grid.WriteByte('\n')
		}
		fmt.Fprintf(&grid, "\x1b[38;2;%d;%d;%dm", id>>16, (id>>8)&255, id&255)
		for x := 0; x < cols; x++ {
			grid.WriteRune(kitty.Placeholder)
			grid.WriteRune(kitty.Diacritic(y))
			grid.WriteRune(kitty.Diacritic(x))
		}
		grid.WriteString("\x1b[39m")
	}
	return grid.String()
}

func equationLink(dir, formula string, box *display.Box, width int) string {
	f, err := os.CreateTemp(dir, "equation-*.svg")
	if err != nil {
		return ""
	}
	opts := svg.DefaultOptions()
	opts.Title, opts.Padding = formula, 8
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	opts.Background = &white
	if err = errors.Join(svg.Write(f, box, &opts), f.Close()); err != nil {
		os.Remove(f.Name())
		return ""
	}
	url := (&url.URL{Scheme: "file", Path: f.Name()}).String()
	return lipgloss.Wrap(ansi.SetHyperlink(url)+"Open typeset equation"+ansi.ResetHyperlink(), width, "")
}
