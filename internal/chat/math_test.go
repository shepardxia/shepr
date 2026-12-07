package chat

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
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
	const rules = `$$\begin{aligned}
S &\to A_c[c,\,N(c)]\\
A_e[x,Y] &\to e\,C_e[x,Y]\\
C_e[x,\varnothing] &\to \varepsilon\\
C_e[x,Y] &\to \texttt{(}\,r\,A_{e'}[y,\,N(y)\setminus\{x\}]\,\texttt{)}\,C_e[x,\,Y\setminus\{y\}]
\end{aligned}$$`
	c := newRoom()
	c.math = paneMath{graphics: true, cellW: 12, cellH: 27}
	if err := c.receive(message{author: "fen", text: "Rules:\n\n" + rules + "\n\nEnd."}); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{40, 80, 208} {
		got := c.layout(c.transcript[0]).render(width)
		visible := ansi.Strip(got)
		if !strings.ContainsRune(visible, kitty.Placeholder) || !strings.Contains(visible, "Rules:\n\n") || !strings.HasSuffix(visible, "\n\nEnd.") {
			t.Fatalf("unexpected formula layout at %d: %q", width, visible)
		}
		for line := range strings.SplitSeq(visible, "\n") {
			if ansi.StringWidth(line) > width {
				t.Fatalf("equation exceeds %d columns", width)
			}
		}
		// Inspect the actual pixel payload that the pane receives.
		img := formulaPNG(t, got)
		if width < 80 {
			continue
		}
		f, err := os.Open("testdata/aligned-grammar.png")
		if err != nil {
			t.Fatal(err)
		}
		want, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		a, b := image.NewRGBA(img.Bounds()), image.NewRGBA(want.Bounds())
		draw.Draw(a, a.Rect, image.NewUniform(color.RGBA{21, 26, 32, 255}), image.Point{}, draw.Src)
		draw.Draw(a, a.Rect, img, image.Point{}, draw.Over)
		draw.Draw(b, b.Rect, want, image.Point{}, draw.Src)
		if a.Rect != b.Rect || !bytes.Equal(a.Pix, b.Pix) {
			t.Fatal("the typeset rules differ from the reviewed rendering")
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
