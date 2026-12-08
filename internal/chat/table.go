package chat

import (
	"bytes"
	glam "charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/x/ansi"
	ext "github.com/yuin/goldmark/extension/ast"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// Inspect physical paragraph lines before math splits them into inline nodes.
// Goldmark already excludes code, block quotes and standard tables from this pass.
var tableParser = goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()

func addTableDelimiters(src []byte) []byte {
	if !bytes.ContainsRune(src, '|') {
		return src
	}
	root := tableParser.Parse(text.NewReader(src))
	var out bytes.Buffer
	pos := 0
	for p := root.FirstChild(); p != nil; p = p.NextSibling() {
		if p.Kind() != ast.KindParagraph || p.Lines().Len() < 2 {
			continue
		}
		lines := p.Lines()
		first, last := lines.At(0), lines.At(lines.Len()-1)
		if body := src[first.Start:last.Stop]; bytes.Contains(body, []byte("$$")) || bytes.Contains(body, []byte(`\[`)) {
			continue
		}
		for i := 0; i+1 < lines.Len(); {
			header := lines.At(i)
			cols := pipeColumns(header.Value(src))
			i++
			if cols < 2 {
				continue
			}
			end := i
			for ; end < lines.Len(); end++ {
				line := lines.At(end)
				if pipeColumns(line.Value(src)) != cols {
					break
				}
			}
			if end == i {
				continue
			}
			out.Write(src[pos:header.Stop])
			out.WriteString(strings.Repeat("|---", cols) + "|\n")
			pos = lines.At(end - 1).Stop
			out.Write(src[header.Stop:pos])
			if end < lines.Len() {
				out.WriteByte('\n')
			}
			i = end
		}
	}
	if pos == 0 {
		return src
	}
	out.Write(src[pos:])
	return out.Bytes()
}

func pipeColumns(line []byte) int {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte("|")) && !bytes.Contains(line, []byte(" | ")) {
		return 0
	}
	line = bytes.TrimSuffix(bytes.TrimPrefix(line, []byte("|")), []byte("|"))
	n := 1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '|':
			n++
		}
	}
	return n
}

// Use the content's natural column widths. If the grid cannot fit, show each
// record vertically so neither a heading nor a value is truncated.
func (r *formatter) table(t *ext.Table, width int) string {
	options := glam.Options{Styles: chatStyle, InlineTableLinks: true}
	g, ctx := glam.NewRenderer(options), glam.NewRenderContext(options)
	widths := make([]int, len(t.Alignments))
	var rows [][]string
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		fields := make([]string, 0, len(widths))
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			var b strings.Builder
			for child := cell.FirstChild(); child != nil; child = child.NextSibling() {
				e := g.NewElement(child, r.source).Renderer
				if e == nil || e.Render(&b, ctx) != nil {
					b.Write(child.Text(r.source))
				}
			}
			value := b.String()
			i := len(fields)
			widths[i] = max(widths[i], ansi.StringWidth(value))
			fields = append(fields, value)
		}
		rows = append(rows, fields)
	}
	total := len(widths) - 1
	for _, w := range widths {
		total += w + 1
	}
	if total <= width || len(rows) == 1 {
		return table.New().Headers(rows[0]...).Rows(rows[1:]...).BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
			StyleFunc(func(row, col int) lipgloss.Style {
				s := lipgloss.NewStyle().PaddingRight(1).Bold(row == table.HeaderRow)
				switch t.Alignments[col] {
				case ext.AlignRight:
					return s.Align(lipgloss.Right)
				case ext.AlignCenter:
					return s.Align(lipgloss.Center)
				}
				return s
			}).String()
	}
	var records []string
	for _, row := range rows[1:] {
		var fields []string
		for i, v := range row {
			fields = append(fields, bold.Render(rows[0][i])+": "+v)
		}
		records = append(records, strings.Join(fields, "\n"))
	}
	return strings.Join(records, "\n\n")
}
