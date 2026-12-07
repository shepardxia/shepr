package chat

import (
	"bytes"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/doug/termtex"
	pass "github.com/gohugoio/hugo-goldmark-extensions/passthrough"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Passthrough handles multiline display math and TeX delimiters in Markdown containers.
// Single-dollar inline math also needs currency-aware opening and closing rules.
type roomMath struct{}

func (roomMath) Extend(md goldmark.Markdown) {
	pass.New(pass.Config{
		InlineDelimiters: []pass.Delimiters{{Open: `\(`, Close: `\)`}},
		BlockDelimiters:  []pass.Delimiters{{Open: "$$", Close: "$$"}, {Open: `\[`, Close: `\]`}},
	}).Extend(md)
	md.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(dollarParser{}, 500)))
}

type dollarParser struct{}

func (dollarParser) Trigger() []byte { return []byte{'$'} }
func (dollarParser) Parse(_ ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	if len(line) < 3 || line[1] == '$' || util.IsSpace(line[1]) {
		return nil
	}
	for i := 2; i < len(line); i++ {
		if line[i] == '\\' {
			i++
			continue
		}
		if line[i] != '$' {
			continue
		}
		if util.IsSpace(line[i-1]) || (i+1 < len(line) && line[i+1] >= '0' && line[i+1] <= '9') {
			return nil
		}
		reader.Advance(i + 1)
		return &pass.PassthroughInline{
			Segment:    segment.WithStop(segment.Start + i + 1),
			Delimiters: &pass.Delimiters{Open: "$", Close: "$"},
		}
	}
	return nil
}

func withoutDelimiters(source []byte, delimiters *pass.Delimiters) []byte {
	source = bytes.TrimSpace(source)
	return bytes.TrimSuffix(bytes.TrimPrefix(source, []byte(delimiters.Open)), []byte(delimiters.Close))
}

func inlineMath(expression []byte) string {
	source := string(expression)
	line, err := termtex.Render(source, termtex.Style{Inline: true})
	if err != nil || strings.ContainsRune(line, '\n') {
		return "$" + source + "$"
	}
	return line
}

var equationGroup = regexp.MustCompile(`^\\begin\{((?:align|aligned|alignat|alignedat|flalign|eqnarray|split|gather|gathered|multline)\*?)\}`)

func displayMath(expression []byte, width int) string {
	source := strings.TrimSpace(string(expression))
	indent := strings.Repeat(" ", min(2, max(0, width-2)))
	grid := fitMath(source, width-len(indent))
	return indent + strings.ReplaceAll(grid, "\n", "\n"+indent)
}

func fitMath(source string, width int) string {
	// Text style keeps scripts on the baseline of each equation in a system.
	// Standalone display expressions retain stacked fractions and limits.
	group := equationGroup.FindStringSubmatch(source)
	grid, err := termtex.Render(source, termtex.Style{Inline: group != nil, Width: width})
	if err == nil {
		switch {
		case lipgloss.Width(grid) <= width:
			return grid
		case !strings.ContainsRune(grid, '\n'):
			return lipgloss.Wrap(grid, width, "")
		case group != nil:
			if rows, ok := wrapEquationRows(source, group, width); ok {
				return rows
			}
		}
	}
	// Preserve the notation when a fraction or matrix cannot fit intact.
	return literal([]byte(source), width)
}

// An equation group that cannot fit side by side can still flow one rule at
// a time. Only reflow independent, single-line rows.
func wrapEquationRows(source string, group []string, width int) (string, bool) {
	body, ok := strings.CutSuffix(source[len(group[0]):], `\end{`+group[1]+"}")
	if !ok || strings.Contains(body, `\begin`) {
		return "", false
	}
	var lines []string
	for _, row := range strings.Split(body, `\\`) {
		if strings.TrimSpace(row) == "" {
			continue
		}
		line, err := termtex.Render(row, termtex.Style{Inline: true})
		if err != nil || strings.ContainsRune(line, '\n') {
			return "", false
		}
		if lipgloss.Width(line) > width {
			indent := strings.Repeat(" ", min(2, max(0, width-2)))
			line = strings.ReplaceAll(lipgloss.Wrap(line, width-len(indent), ""), "\n", "\n"+indent)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), len(lines) > 0
}
