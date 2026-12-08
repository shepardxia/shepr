package chat

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const resultsTable = "Run | hit | log-score | solved in 16 | AUROC with Other | named only\nv35_mech | .362 | −4.75 | .796 | .504 | .697\nv35 | .371 | −4.77 | .821 | .516 | .708\nv35_jev | .381 | −4.66 | .818 | .668 | .706"

func rendered(t *testing.T, s string, width int) string {
	t.Helper()
	return ansi.Strip(new(formatter).body(plainText(s), width))
}

func TestTableLayout(t *testing.T) {
	for _, s := range []string{
		resultsTable,
		strings.Replace(resultsTable, "\nv35_mech", "\n:---|---:|---:|---:|---:|---:\nv35_mech", 1),
	} {
		for _, width := range []int{140, 74, 54, 35, 17} {
			got := rendered(t, "At steps 46–74, same cases per step:\n\n"+s, width)
			lines := strings.Split(got, "\n")
			for _, line := range lines {
				if ansi.StringWidth(line) > width {
					t.Fatalf("overflows at %d: %q", width, line)
				}
			}
			for _, value := range []string{".362", "−4.77", ".818", ".668", ".706"} {
				if !strings.Contains(got, value) {
					t.Fatalf("lost %q at %d:\n%s", value, width, got)
				}
			}
			if width >= 74 && !strings.Contains(got, "─") {
				t.Fatalf("missing table header at %d: %s", width, got)
			}
			if width == 35 && !strings.Contains(got, "AUROC with Other: .668") {
				t.Fatalf("expected stacked fields:\n%s", got)
			}
		}
	}
}

func TestStructuredBodies(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"Before\nCol | Other\na | b\nAfter", "After"},
		{"```sh\na | b\nc | d\n  echo hi\n```", "a | b\nc | d\n  echo hi"},
		{"`&#27;`", "&#27;"},
		{"```text\n&#27;[2J\n```", "&#27;[2J"},
		{"&#27;[2Jkeep", "&#27;[2Jkeep"},
		{"    indent\n        more", "indent\n    more"},
		{"{\"n\":9007199254740993,\"x\":[1,2]}", "  \"n\": 9007199254740993,"},
		{"```json\n{\"name\":\"@example\"}\n```", "  \"name\": \"@example\""},
		{"```json\n{broken\n```", "{broken"},
		{"| item | value |\n|---|---:|\n| 猫 | a\\|b |", "a|b"},
		{"# Review\n\n- **first**\n- second", "• first\n• second"},
		{"something\nsomething else", "something\nsomething else"},
		{"source\nwrapped  \nhard break\n\nnext paragraph", "source\nwrapped\nhard break\n\nnext paragraph"},
		{"1. something\n2. something else\n3. something else else", "1. something\n2. something else\n3. something else else"},
		{"- first\n\n- second", "• first\n• second"},
		{"\x1b[2Jsafe\x1b[31m color\x1b[0m", "safe color"},
	} {
		if got := rendered(t, tc.input, 60); !strings.Contains(got, tc.want) {
			t.Errorf("%q missing %q in %q", tc.input, tc.want, got)
		}
	}
}

func TestProseUsesPaneWidth(t *testing.T) {
	prose := strings.TrimSpace(strings.Repeat("a sentence with $x$ in it. ", 8))
	for _, width := range []int{40, 120, 240} {
		lines := strings.Split(rendered(t, prose, width), "\n")
		if w := ansi.StringWidth(lines[0]); w > width || w < min(width-12, len(prose)-20) {
			t.Errorf("first line takes %d of %d columns", w, width)
		}
	}
}

func TestMathInLooseTable(t *testing.T) {
	source := "Model | Score\nA | $x^2$\nB | \\(y^3\\)\nAfter"
	got := rendered(t, source, 40)
	if strings.Contains(got, "|") || !strings.Contains(got, "─") || !strings.Contains(got, "$x^2$") || !strings.Contains(got, `\(y^3\)`) || !strings.HasSuffix(got, "After") {
		t.Fatalf("lost table, math or following prose:\n%s", got)
	}
}

func TestNarrowPaneResize(t *testing.T) {
	c := newRoom()
	s := "**測試** 👩🏽‍💻\n\n| run | Δ |\n|---|---|\n| v35 | 界 |\n\n```\n  長い longwordlongwordlongword\n```"
	if err := c.receive(message{author: "猫", text: s}); err != nil {
		t.Fatal(err)
	}
	m := newModel(c)
	m.input.SetValue(strings.Repeat("長い👩🏽‍💻 hello\n", 12))
	for _, width := range []int{74, 35, 9, 4, 3, 2, 1, 60} {
		for _, height := range []int{7, 2, 1} {
			m.Update(tea.WindowSizeMsg{Width: width, Height: height})
			if h := strings.Count(m.View().Content, "\n") + 1; h > height {
				t.Errorf("input height %d at %dx%d", h, width, height)
			}
			for _, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
				if w := ansi.StringWidth(line); w > width {
					t.Fatalf("frame exceeds %dx%d: %q", width, height, line)
				}
			}
		}
	}
}

func TestLiteralPipesAndNarrowGlyphs(t *testing.T) {
	for _, s := range []string{"`a | b`\n`c | d`", "value \\| type\na \\| b", "$$\na | b \\\\\nc | d\n$$"} {
		if got := rendered(t, s, 40); strings.Contains(got, "┼") {
			t.Fatalf("treated literal pipes as column boundaries: %q", got)
		}
	}
	m := newModel(newChat("room", "chat"))
	m.c.record(message{author: "猫", text: "世界👩🏽‍💻\n\n- 漢"})
	m.Update(tea.WindowSizeMsg{Width: 1, Height: 30})
	for line := range strings.SplitSeq(ansi.Strip(m.View().Content), "\n") {
		if ansi.StringWidth(line) > 1 {
			t.Fatalf("one-column frame contains %q", line)
		}
	}
}

func TestNarrowNestedMargins(t *testing.T) {
	const text = "> - abcdef"
	for _, tc := range []struct {
		width int
		want  string
	}{
		{2, "ab\ncd\nef"},
		{4, "│ ab\n│ cd\n│ ef"},
		{7, "│ • abc\n│   def"},
	} {
		if got := rendered(t, text, tc.width); got != tc.want {
			t.Errorf("nested list at %d columns: %q, want %q", tc.width, got, tc.want)
		}
	}
}
