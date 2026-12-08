package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caelyreth/untie/display"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/shepardxia/shepr/third_party/untie"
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
	c.math = paneMath{graphics: true, cellW: 12, cellH: 27}
	if err := c.receive(message{author: "fen", text: "Rules:\n\n" + rules + "\n\nEnd."}); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{40, 80, 208} {
		got := c.layout(c.transcript[0]).render(width)
		visible := ansi.Strip(got)
		_, body, found := strings.Cut(visible, "Rules:\n")
		grid, ok := strings.CutSuffix(body, "\nEnd.")
		if !found || !ok {
			t.Fatalf("unexpected formula layout at %d: %q", width, visible)
		}
		rows := strings.Split(grid, "\n")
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
		img := formulaPNG(t, got)
		// Review the equation at its actual size in the room. The Kitty
		// payload is supersampled for high-density screens.
		size := image.Rect(0, 0, strings.Count(rows[0], string(kitty.Placeholder))*c.math.cellW, len(rows)*c.math.cellH)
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
		if a.Rect != b.Rect || !bytes.Equal(a.Pix, b.Pix) {
			t.Fatal("the typeset rules differ from the reviewed rendering")
		}
	}
}

func TestSuccessiveAlignmentPairs(t *testing.T) {
	engine, err := mathEngine()
	if err != nil {
		t.Fatal(err)
	}
	const em = 20
	for _, tc := range []struct {
		env, args string
		pairGap   float32
	}{
		{"aligned", "", em},
		{"align*", "", em},
		{"alignedat", "{3}", 0},
	} {
		tex := `\begin{` + tc.env + `}` + tc.args + `1&1&1&1&1&1\end{` + tc.env + `}`
		res, err := engine.Render(context.Background(), tex, untie.RenderRequest{Mode: untie.Display, Style: untie.Style{Size: em}})
		if err != nil {
			t.Fatal(err)
		}
		var right float32
		cells := 0
		for _, hit := range res.Box.Hits {
			if hit.Kind != display.HitAtom {
				continue
			}
			want := float32(0)
			if cells > 0 && cells%2 == 0 {
				want = tc.pairGap
			}
			if gap := hit.Area.X - right; gap < want-0.01 || gap > want+0.01 {
				t.Errorf("%s column %d gap = %.2f, want %.2f", tc.env, cells+1, gap, want)
			}
			right = hit.Area.X + hit.Area.Width
			cells++
		}
		if cells != 6 {
			t.Errorf("%s placed %d of 6 cells", tc.env, cells)
		}
	}
}

func TestNativeInlineMath(t *testing.T) {
	c := newRoom()
	c.math = paneMath{graphics: true, cellW: 12, cellH: 27}
	if err := c.receive(message{author: "fen", text: `At $x^2$ the neighbors are $N(x)$ in $T$.`}); err != nil {
		t.Fatal(err)
	}
	got := c.layout(c.transcript[0]).render(80)
	if strings.Contains(got, "\x1b_G") || !strings.HasSuffix(ansi.Strip(got), "At x² the neighbors are N(x) in T.") {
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
			var uploads strings.Builder
			r := terminalMarkdown{math: paneMath{graphics: true, cellW: cell.X, cellH: cell.Y}, uploads: &uploads}
			line := r.typeset(tc.expr, 80, true)
			if line == "" || strings.Contains(line, "\n") || (uploads.Len() > 0) != tc.drawing {
				t.Errorf("%s at %v: unexpected inline layout %q", tc.expr, cell, line)
			} else if tc.drawing {
				if formulaPNG(t, uploads.String()).Bounds().Dy() != 2*cell.Y {
					t.Errorf("%s uses more than one text row at %v", tc.expr, cell)
				}
				if tc.expr == `y\in Y` && cell == (image.Point{X: 12, Y: 27}) && ansi.StringWidth(line) != 4 {
					t.Errorf("inline relation reserves extra space before punctuation")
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
		c.math.graphics = graphics
		if err := c.receive(message{author: "fen", text: "$$" + matrix + "$$"}); err != nil {
			t.Fatal(err)
		}
		got := c.layout(c.transcript[0]).render(6)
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
	c.math = paneMath{graphics: true, cellW: 12, cellH: 27}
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
		got := c.layout(c.transcript[len(c.transcript)-1]).render(15)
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
