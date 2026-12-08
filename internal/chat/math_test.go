package chat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	xdraw "golang.org/x/image/draw"
)

func TestRoomMath(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   []string
	}{
		{"Before $x^2$ after.", []string{"Before x² after."}},
		{"before\n$$\\frac{1}{2}$$\nafter", []string{"before", `\frac{1}{2}`, "after"}},
		{"$$\n\\frac{1}{2}\n$$\nafter", []string{`\frac{1}{2}`, "after"}},
		{"A `$x^2$` costs $2 or $3.", []string{"$x^2$", "$2 or $3."}},
		{"```tex\n$x^2$\n```", []string{"$x^2$"}},
		{"```math\nx^2\n```", []string{"x^2"}},
	} {
		got := rendered(t, tc.source, 40)
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("rendering %q: missing %q in %q", tc.source, want, got)
			}
		}
	}
}

func TestAlignedGrammar(t *testing.T) {
	const tree = `$$\begin{aligned}
S &\to A_c[c,\,N(c)]\\
A_e[x,Y] &\to e\,C_e[x,Y]\\
C_e[x,\varnothing] &\to \varepsilon\\
C_e[x,Y] &\to \texttt{(}\,r\,A_{e'}[y,\,N(y)\setminus\{x\}]\,\texttt{)}\,C_e[x,\,Y\setminus\{y\}]
\end{aligned}$$`
	const query = `$$\begin{aligned}
S &\to c\,A_c && c\in E,\\
A_\alpha &\to \texttt{(}\,\rho\,\alpha'\,A_{\alpha'}\,\texttt{)}\,A_\alpha && \rho\in W,\ \alpha'\in E\cup X,\\
A_\alpha &\to \varepsilon && \alpha\in E\cup X.
\end{aligned}$$`
	t.Run("single pair", func(t *testing.T) { checkGrammar(t, tree, 4, "aligned-grammar.png") })
	t.Run("conditions", func(t *testing.T) { checkGrammar(t, query, 3, "query-grammar.png") })
}

func checkGrammar(t *testing.T, rules string, lines int, golden string) {
	t.Helper()
	c := newRoom()
	metrics := paneMath{graphics: true, cellW: 12, cellH: 27}
	if err := c.receive(message{author: "fen", text: "Rules:\n\n" + rules + "\n\nEnd."}); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{40, 80, 208} {
		block := renderRecord(c, 0, width, metrics)
		got := strings.Join(block.lines, "\n")
		visible := ansi.Strip(got)
		_, body, found := strings.Cut(visible, "Rules:\n")
		grid, ok := strings.CutSuffix(body, "\nEnd.")
		if !found || !ok {
			t.Fatalf("unexpected formula layout at %d: %q", width, visible)
		}
		rows := strings.Split(strings.Trim(grid, "\n"), "\n")
		if len(rows) < lines || len(rows) > lines+1 {
			t.Fatalf("%d rules occupy %d terminal rows at width %d", lines, len(rows), width)
		}
		for _, row := range rows {
			if !strings.ContainsRune(row, kitty.Placeholder) {
				t.Fatalf("empty row around the rules at width %d", width)
			}
		}
		for line := range strings.SplitSeq(visible, "\n") {
			if ansi.StringWidth(line) > width {
				t.Fatalf("equation exceeds %d columns", width)
			}
		}
		// Inspect the actual pixel payload that the pane receives.
		img := formulaPNG(t, block.pictures[0].upload)
		// Review the equation at its actual size in the room. The Kitty
		// payload is supersampled for high-density screens.
		size := image.Rect(0, 0, strings.Count(rows[0], string(kitty.Placeholder))*metrics.cellW, len(rows)*metrics.cellH)
		a := image.NewRGBA(size)
		draw.Draw(a, a.Rect, image.NewUniform(color.RGBA{21, 26, 32, 255}), image.Point{}, draw.Src)
		xdraw.CatmullRom.Scale(a, a.Rect, img, img.Bounds(), draw.Over, nil)
		f, err := os.Open(filepath.Join("testdata", golden))
		if err != nil {
			t.Fatal(err)
		}
		want, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		b := image.NewRGBA(want.Bounds())
		draw.Draw(b, b.Rect, want, image.Point{}, draw.Src)
		if a.Rect != b.Rect {
			t.Fatalf("drawing dimensions %v, want %v", a.Rect, b.Rect)
		}
		// SVG parsers may round the same vector coordinate to slightly
		// different subpixels. Compare the ink at the reviewed room size.
		for i, v := range a.Pix {
			if math.Abs(float64(v)-float64(b.Pix[i])) > 5 {
				t.Fatalf("typeset rules differ at pixel %d", i/4)
			}
		}
	}
}

func TestNativeInlineMath(t *testing.T) {
	c := newRoom()
	metrics := paneMath{graphics: true, cellW: 12, cellH: 27}
	if err := c.receive(message{author: "fen", text: `At $x^2$ the neighbors are $N(x)$ in $T$.`}); err != nil {
		t.Fatal(err)
	}
	block := renderRecord(c, 0, 80, metrics)
	got := strings.Join(block.lines, "\n")
	if len(block.pictures) > 0 || !strings.HasSuffix(ansi.Strip(got), "At x² the neighbors are N(x) in T.") {
		t.Fatalf("simple inline math should use terminal text: %q", ansi.Strip(got))
	}
}

func TestInlineMathAtTextSize(t *testing.T) {
	for _, cell := range []image.Point{{X: 8, Y: 16}, {X: 12, Y: 27}, {X: 16, Y: 36}} {
		for _, tc := range []struct {
			expr    string
			drawing bool
		}{
			{`A_{e'}`, true},
			{`y\in Y`, true},
			{`\dfrac{a^2}{\sqrt{x}}`, false},
		} {
			r := formatter{paneLayout: paneLayout{math: paneMath{graphics: true, cellW: cell.X, cellH: cell.Y}}}
			line := r.typeset(tc.expr, 80, true)
			if (line != "") != tc.drawing || strings.Contains(line, "\n") || (len(r.pictures) > 0) != tc.drawing {
				t.Errorf("%s at %v: unexpected inline layout %q", tc.expr, cell, line)
			} else if tc.drawing {
				img := formulaPNG(t, r.pictures[0].upload)
				if img.Bounds().Dy() != 2*cell.Y {
					t.Errorf("%s uses more than one text row at %v", tc.expr, cell)
				}
				// A glyph wider than four cells may legitimately use five.
				// Punctuation must still be within one cell of the last ink.
				bounds := img.Bounds()
				lastInk := -1
				for x := bounds.Min.X; x < bounds.Max.X; x++ {
					for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
						if _, _, _, a := img.At(x, y).RGBA(); a > 0x1000 {
							lastInk = x
							break
						}
					}
				}
				if lastInk < 0 || bounds.Max.X-1-lastInk >= 2*cell.X || bounds.Dx() != 2*cell.X*ansi.StringWidth(line) {
					t.Errorf("%s at %v: placement width %d, rightmost ink %d", tc.expr, cell, bounds.Dx(), lastInk)
				}
			}
		}
	}
}

func formulaPNG(t *testing.T, msg string) image.Image {
	t.Helper()
	var data strings.Builder
	for chunk := range strings.SplitSeq(msg, "\x1b\\") {
		if params, payload, ok := strings.Cut(chunk, ";"); ok && strings.HasPrefix(params, "\x1b_G") {
			data.WriteString(payload)
		}
	}
	img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data.String())))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestMathWithoutGraphicsOrRoomToFit(t *testing.T) {
	const matrix = `\begin{bmatrix}12345&67890\\11111&22222\end{bmatrix}`
	for _, graphics := range []bool{true, false} {
		c := newRoom()
		c.dir = t.TempDir()
		metrics := paneMath{graphics: graphics}
		if err := c.receive(message{author: "fen", text: "$$" + matrix + "$$"}); err != nil {
			t.Fatal(err)
		}
		got := strings.Join(renderRecord(c, 0, 6, metrics).lines, "\n")
		files, err := filepath.Glob(filepath.Join(c.dir, "*.svg"))
		if err != nil || len(files) != 1 || !strings.Contains(got, "file://") || strings.ContainsRune(got, kitty.Placeholder) {
			t.Fatalf("expected a full-size equation link, got %q, %v", got, files)
		}
		svg, err := os.ReadFile(files[0])
		if err != nil || !bytes.Contains(svg, []byte("<path")) {
			t.Fatal("missing equation glyphs in SVG")
		}
	}
}

func TestInlineEquationWrapping(t *testing.T) {
	c := newRoom()
	metrics := paneMath{graphics: true, cellW: 12, cellH: 27}
	for _, tc := range []struct {
		text    string
		graphic bool
	}{
		{"Near the edge $A_{e'}$ here.", true},
		{"oneverylongidentifier$A_{e'}$tail", false},
	} {
		if err := c.receive(message{author: "fen", text: tc.text}); err != nil {
			t.Fatal(err)
		}
		got := strings.Join(renderRecord(c, len(c.transcript)-1, 15, metrics).lines, "\n")
		body := ansi.Strip(got)
		if strings.ContainsRune(body, kitty.Placeholder) != tc.graphic {
			t.Fatalf("wrong inline layout: %q", body)
		}
		rows := 0
		for line := range strings.SplitSeq(body, "\n") {
			if strings.ContainsRune(line, kitty.Placeholder) {
				rows++
			}
		}
		if rows > 1 {
			t.Fatalf("inline image was split between rows: %q", body)
		}
	}
}

func TestRoomMathWithNestedSubscripts(t *testing.T) {
	const source = `Keep $\rho_i\in X$ and $\beta_i\in E\cup X$. Put the entity domain on **$B_\beta$**.
For a variable, \(D(B_\beta)\) is its allowed set.
The query branch stays $\texttt{(}\,\rho_i\,\beta_i\,B_{\beta_i}\,\texttt{)}$. Only its $B_{\beta_i}$ has an entity domain.`
	for _, cell := range []image.Point{{X: 8, Y: 16}, {X: 10, Y: 20}, {X: 12, Y: 27}} {
		c := newRoom()
		metrics := paneMath{graphics: true, cellW: cell.X, cellH: cell.Y}
		if err := c.receive(message{author: "atlas", text: source}); err != nil {
			t.Fatal(err)
		}
		for _, width := range []int{40, 92} {
			block := renderRecord(c, 0, width, metrics)
			got := strings.Join(block.lines, "\n")
			if len(block.pictures) != 6 || strings.ContainsAny(ansi.Strip(got), `\$`) {
				t.Errorf("cell %v, width %d: one or more inline expressions fell back to source", cell, width)
			}
		}
	}
}

func TestMathDelivery(t *testing.T) {
	const source = `@rook check $x^2 + \text{@pauley}$`
	c := newRoom()
	if err := c.receive(message{author: "lee", text: source}); err != nil {
		t.Fatal(err)
	}
	got := c.agents["w1:p2"].pending
	if len(got) != 1 || got[0] != "lee: "+source || len(c.agents["w1:p3"].pending) != 0 {
		t.Fatalf("wrong math delivery: %v", got)
	}
	if !strings.Contains(welcomeFor("agent", "room", nil), "Markdown and LaTeX math") {
		t.Fatal("missing room formatting hint")
	}
}

// Centers of four colored x's, relative to the red x, from LuaLaTeX with
// amsmath at 10 pt and pdftoppm at 144 dpi (approximately 20 px/em).
// The tag-column reference uses a 66 pt minipage for a compact label margin.
// Compare positions, allowing the reference font and MathJax different metrics.
func TestLaTeXLayout(t *testing.T) {
	var fixtures []struct {
		Name, Tex string
		Offsets   [4][2]float64
	}
	data, err := os.ReadFile("testdata/latex-layout.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixtures {
		t.Run(tc.Name, func(t *testing.T) {
			c := newRoom()
			metrics := paneMath{graphics: true, cellW: 12, cellH: 27}
			if err := c.receive(message{author: "fen", text: "$$" + tc.Tex + "$$"}); err != nil {
				t.Fatal(err)
			}
			img := formulaPNG(t, renderRecord(c, 0, 80, metrics).pictures[0].upload)
			var landmarks [4]image.Rectangle
			for y := 0; y < img.Bounds().Dy(); y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					r, g, b, a := img.At(x, y).RGBA()
					if a < 0x6000 {
						continue
					}
					idx := -1
					switch {
					case r > g+0x2000 && r > b+0x2000:
						idx = 0
					case g > r+0x2000 && g > b+0x2000:
						idx = 1
					case b > r+0x2000 && b > g+0x2000:
						idx = 2
					case r > g+0x2000 && b > g+0x2000:
						idx = 3
					}
					if idx >= 0 {
						landmarks[idx] = landmarks[idx].Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			var centers [4][2]float64
			for i, mark := range landmarks {
				if mark.Empty() {
					t.Fatalf("missing landmark %d", i)
				}
				centers[i] = [2]float64{float64(mark.Min.X+mark.Max.X) / 4, float64(mark.Min.Y+mark.Max.Y) / 4}
				for j := 0; j < i; j++ {
					for axis := 0; axis < 2; axis++ {
						want := tc.Offsets[i][axis] - tc.Offsets[j][axis]
						got := centers[i][axis] - centers[j][axis]
						// TeX implementations choose different inter-column glue. Test
						// column order, alignment and separation without prescribing that glue.
						if axis == 0 && math.Abs(want) > 5 {
							if got/want < 0.65 || got/want > 2 {
								t.Errorf("horizontal gap %d to %d: %.1f px, TeX %.1f px", j, i, got, want)
							}
						} else if math.Abs(got-want) > 2.5+0.18*math.Abs(want) {
							t.Errorf("landmarks %d to %d on axis %d: %.1f px, TeX %.1f px", j, i, axis, got, want)
						}
					}
				}
			}
		})
	}
}

func TestInlineSourceFallback(t *testing.T) {
	for _, expr := range []string{`\notACommand{x}`, `\frac{3}{`, `\dfrac{a^2}{\sqrt{x}}`, `x+漢`} {
		for _, source := range []string{"$" + expr + "$", `\(` + expr + `\)`} {
			c := newRoom()
			metrics := paneMath{graphics: true, cellW: 12, cellH: 27}
			if err := c.receive(message{author: "fen", text: "Before " + source + " after."}); err != nil {
				t.Fatal(err)
			}
			block := renderRecord(c, 0, 80, metrics)
			got := strings.Join(block.lines, "\n")
			if strings.ContainsRune(got, kitty.Placeholder) || !strings.Contains(ansi.Strip(got), "Before "+source+" after.") {
				t.Errorf("lost source for %q: %q", source, ansi.Strip(got))
			}
		}
	}
}

func FuzzRoomEquation(f *testing.F) {
	for i, tex := range []string{`x^2`, `A_{e'}`, `\sqrt[3]{a_b}`, `\begin{aligned}A&B&&C\\D&E&&F\end{aligned}`, `\frac{x}{`, `\tag{1}`, `界+💬`} {
		f.Add(tex, []uint8{1, 2, 6, 15, 40, 80, 208}[i])
	}
	f.Fuzz(func(t *testing.T, tex string, columns uint8) {
		if len(tex) > 512 {
			t.Skip()
		}
		width := max(1, int(columns))
		c := newChat("room", "chat")
		metrics := paneMath{graphics: true, cellW: 12, cellH: 27}
		// Put the formula inside a fence so Markdown punctuation and dollars
		// exercise the typesetter as authored. Include prose and an inline script.
		source := "At $A_{e'}$.\n\n```math\n" + tex + "\n```"
		if err := c.receive(message{author: "fen", text: source}); err != nil {
			t.Fatal(err)
		}
		m := newModel(c)
		m.math = metrics
		screenEvent(m, tea.WindowSizeMsg{Width: width, Height: 24})
		block := m.history.blocks[0]
		got := strings.Join(block.lines, "\n")
		if (len(block.pictures) > 0) != strings.ContainsRune(got, kitty.Placeholder) {
			t.Fatal("missing image payload or placement")
		}
		for line := range strings.SplitSeq(ansi.Strip(m.View().Content), "\n") {
			if ansi.StringWidth(line) > width {
				t.Fatalf("line exceeds %d columns: %q", width, line)
			}
		}
	})
}
