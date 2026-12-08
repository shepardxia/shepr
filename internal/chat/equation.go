package chat

import (
	"crypto/sha256"
	"fmt"
	"image/color"
	"math"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/xo/okage"
	"github.com/xo/okage/svg"
)

// An actual reply lets text-only terminals and panes with graphics disabled
// choose the same fallback without guessing from TERM.
const mathQueryID = 31

var mathGraphicsQuery = ansi.KittyGraphics([]byte("AAAA"), "a=q", fmt.Sprintf("i=%d", mathQueryID), "f=24", "s=1", "v=1")

// Choose image IDs independently of other programs that have used the pane.
var firstImageID = rand.Uint32()
var imageSerial atomic.Uint32

type paneMath struct {
	graphics     bool
	cellW, cellH int
	ink          color.NRGBA
}

// Variables, function references and integer powers can share the terminal's
// text baseline exactly. Anything with TeX layout goes to MathJax as a whole.
var mathWord = regexp.MustCompile(`^[\pL\pN]+(?:\([\pL\pN,]+\)|\[[\pL\pN,]+\])?$`)
var integerPower = regexp.MustCompile(`^([\pL\pN]+)\^(?:([0-9])|\{(-?[0-9]+)\})$`)

func nativeMath(s string) string {
	if mathWord.MatchString(s) {
		return s
	}
	if m := integerPower.FindStringSubmatch(s); m != nil {
		digits := [...]rune{'⁰', '¹', '²', '³', '⁴', '⁵', '⁶', '⁷', '⁸', '⁹'}
		return m[1] + strings.Map(func(r rune) rune {
			if r == '-' {
				return '⁻'
			}
			return digits[r-'0']
		}, m[2]+m[3])
	}
	return ""
}

func (r *formatter) typeset(formula string, width int, inline bool) string {
	if len(formula) > 16<<10 {
		return ""
	}
	if inline {
		if word := nativeMath(formula); word != "" {
			return word
		}
	}
	if (!r.math.graphics || width <= 0) && (inline || r.dir == "") {
		return ""
	}
	cw, ch := r.math.cellW, r.math.cellH
	if cw <= 0 || ch <= 0 {
		cw, ch = 10, 20
	}
	em := min(float64(cw)/0.6, float64(ch)*0.75)
	eq, ok := layoutEquation(formula, em, inline)
	if !ok {
		return ""
	}
	if r.math.graphics && width > 0 {
		ink := r.math.ink
		if ink.A == 0 {
			ink = color.NRGBA{R: 220, G: 220, B: 220, A: 255}
		}
		if tree := eq.drawing(ink); tree != nil {
			if cells := r.place(eq, tree, width, cw, ch, inline); cells != "" {
				return cells
			}
		}
	}
	if !inline && r.dir != "" {
		if link := eq.link(r.dir, width); link != "" {
			return lipgloss.Wrap(formula, width, "") + "\n" + link
		}
	}
	return ""
}

// Draw in terminal pixels directly from the vector geometry. Ink and advance
// can differ (for example an italic overhang). Keep both inside the placement.
func (r *formatter) place(eq equation, tree *svg.Tree, width, cw, ch int, inline bool) string {
	w, h := float64(tree.Size().Width()), float64(tree.Size().Height())
	ink, ok := tree.Root().AbsStrokeBoundingBox()
	if !ok {
		return ""
	}
	left, right := float64(ink.Left()), float64(ink.Right())
	top, bottom := float64(ink.Top()), float64(ink.Bottom())
	scale := 1.0
	cols, rows := 0, 1
	var x, y float64
	if inline {
		rowHeight := float64(ch)
		if bottom-top > rowHeight {
			return ""
		}
		// Prefer the prose baseline. A deep subscript or a high accent
		// can use the row's remaining leading without clipping or scaling.
		y = min(max(math.Round(0.78*rowHeight)-(h-eq.descent), -top), rowHeight-bottom)
		cols = int(max(math.Round(w/float64(cw)), math.Ceil((right-left)/float64(cw))))
		advance := float64(cols * cw)
		x = min(max((advance-w)/2, -left), advance-right)
	} else {
		left, right = min(left, 0), max(right, w)
		top, bottom = min(top, 0), max(bottom, h)
		const pad = 1
		scale = min(1, (float64(width)*float64(cw)-2*pad)/(right-left))
		if scale < 0.75 {
			return ""
		}
		cols = min(width, int(math.Ceil(((right-left)*scale+2*pad)/float64(cw))))
		rows = int(math.Ceil(((bottom-top)*scale + 2*pad) / float64(ch)))
		x = pad - left*scale
		y = (float64(rows*ch)-(bottom-top)*scale)/2 - top*scale
	}
	if cols < 1 || cols > min(width, 255) || rows < 1 || rows > 255 || float64(cols)*float64(cw)*float64(rows)*float64(ch) > 2_000_000 {
		return ""
	}
	canvas, ok := okage.NewPixmap(uint32(2*cols*cw), uint32(2*rows*ch))
	if !ok {
		return ""
	}
	pm := canvas.AsMut()
	svg.Render(tree, okage.TransformFromRow(float32(2*scale), 0, 0, float32(2*scale), float32(2*x), float32(2*y)), &pm)
	id := int((firstImageID+imageSerial.Add(1))%0xffffff) + 1
	placement := kitty.Options{
		Action: kitty.TransmitAndPut, Format: kitty.PNG, Transmission: kitty.Direct,
		ID: id, Columns: cols, Rows: rows, VirtualPlacement: true, Chunk: true, Quiet: 2,
	}
	var upload strings.Builder
	if err := kitty.EncodeGraphics(&upload, canvas.AsRGBA(), &placement); err != nil {
		return ""
	}
	r.pictures = append(r.pictures, picture{id, upload.String()})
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

func (eq equation) link(dir string, width int) string {
	// Export the parsed paths, also used for drawing in the pane.
	tree := eq.drawing(color.NRGBA{A: 255})
	if tree == nil {
		return ""
	}
	data := tree.ToString()
	path := filepath.Join(dir, fmt.Sprintf("equation-%x.svg", sha256.Sum256([]byte(data))))
	if _, err := os.Stat(path); err != nil {
		if !os.IsNotExist(err) || os.WriteFile(path, []byte(data), 0600) != nil {
			return ""
		}
	}
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	return lipgloss.Wrap(ansi.SetHyperlink(uri)+"Open typeset equation"+ansi.ResetHyperlink(), width, "")
}
