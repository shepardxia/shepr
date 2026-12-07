package chat

import (
	"context"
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
	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/encode/raster"
	"github.com/caelyreth/untie/encode/svg"
	"github.com/caelyreth/untie/source"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/go-fonts/latin-modern/lmmath"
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

var mathEngine = sync.OnceValues(func() (*untie.Renderer, error) {
	fonts, err := untie.LoadMathFont(lmmath.TTF)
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
	req := untie.RenderRequest{Mode: mode, Style: untie.Style{Size: float32(ch), GenerateAlt: inline}}
	layout := func() *display.Box {
		res, err := engine.Render(context.Background(), formula, req)
		if err != nil {
			return nil
		}
		for _, diag := range res.Diagnostics {
			if diag.Severity == source.SeverityError {
				return nil
			}
		}
		return res.Box
	}
	box := layout()
	if box == nil {
		return ""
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
		return mathItalic.Render(box.Alt.Text)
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

func (p *paneMath) place(box *display.Box, width, cw, ch int, inline bool, uploads *strings.Builder) string {
	b := box.Bounds()
	if b.Width <= 0 || b.Height <= 0 {
		return ""
	}
	// Leave one pixel for antialiasing at the edges of a display equation.
	pad := 1
	if inline {
		pad = 0
	}
	scale := min(1.0, float64(width*cw-2*pad)/float64(b.Width))
	if inline {
		scale = min(scale, float64(ch)/float64(b.Height))
	}
	// Below this size subscripts become hard to read. Keep a full-size drawing.
	cols := min(width, int(math.Ceil((float64(b.Width)*scale+float64(2*pad))/float64(cw))))
	rows := int(math.Ceil((float64(b.Height)*scale + float64(2*pad)) / float64(ch)))
	if inline {
		// Round to the nearest advance so punctuation can follow a one-cell variable.
		cols = max(1, int(math.Round(float64(b.Width)*scale/float64(cw))))
		scale = min(scale, float64(cols*cw)/float64(b.Width))
		rows = 1
	}
	if scale < 0.75 || cols < 1 || cols > min(width, 255) || rows < 1 || rows > 255 || cols*cw*rows*ch > 2_000_000 {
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
	room := max(0, canvas.Rect.Dy()-ink.Rect.Dy())
	top := room / 2
	if inline {
		top = min(room, max(0, int(math.Round(2*(0.78*float64(ch)+float64(b.Y)*scale)))))
	}
	draw.Draw(canvas, ink.Rect.Add(image.Pt(0, top)), ink, image.Point{}, draw.Src)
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
