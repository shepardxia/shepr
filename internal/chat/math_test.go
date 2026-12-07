package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRoomMath(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   []string
	}{
		{"Before $x^2$ after.", []string{"Before x² after."}},
		{"before\n$$\\frac{1}{2}$$\nafter", []string{"before", "─", "after"}},
		{"$$\n\\frac{1}{2}\n$$\nafter", []string{"1", "─", "2", "after"}},
		{"A `$x^2$` costs $2 or $3.", []string{"$x^2$", "$2 or $3."}},
		{"```tex\n$x^2$\n```", []string{"$x^2$"}},
		{"```math\nx^2\n```", []string{"x²"}},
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
	for _, width := range []int{40, 80, 208} {
		got := rendered(t, "Rules:\n\n"+rules+"\n\nFor each $c$.\n\nEnd.", width)
		blocks := strings.Split(got, "\n\n")
		if len(blocks) != 4 || blocks[0] != "Rules:" || blocks[2] != "For each c." || blocks[3] != "End." {
			t.Fatalf("unexpected paragraph layout at %d:\n%s", width, got)
		}
		equations := strings.Split(blocks[1], "\n")
		if !strings.Contains(blocks[1], "A_c[") || !strings.Contains(blocks[1], "A_{e'}[") {
			t.Fatalf("detached script at %d:\n%s", width, got)
		}
		for _, line := range equations {
			if ansi.StringWidth(line) > width {
				t.Fatalf("equation overflows %d cells: %q", width, line)
			}
		}
		if width == 40 {
			if len(equations) < 5 || !strings.HasPrefix(equations[4], "    ") {
				t.Fatalf("missing equation continuation:\n%s", got)
			}
			continue
		}
		if len(equations) != 4 {
			t.Fatalf("expected four rules at %d:\n%s", width, got)
		}
		column := -1
		for _, line := range equations {
			left, _, ok := strings.Cut(line, "→")
			pos := ansi.StringWidth(left)
			if !ok || (column >= 0 && pos != column) {
				t.Fatalf("misaligned rules at %d:\n%s", width, got)
			}
			column = pos
		}
	}
}

func TestMatrixThatExceedsPane(t *testing.T) {
	const matrix = `\begin{bmatrix}12345&67890\\11111&22222\end{bmatrix}`
	wide := rendered(t, "$$"+matrix+"$$", 40)
	if strings.Contains(wide, "bmatrix") || !strings.Contains(wide, "67890") {
		t.Fatalf("matrix failed to typeset:\n%s", wide)
	}
	narrow := rendered(t, "$$"+matrix+"$$", 16)
	if strings.Join(strings.Fields(narrow), "") != matrix {
		t.Fatalf("oversized matrix lost its notation:\n%s", narrow)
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
