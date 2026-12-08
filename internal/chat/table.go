package chat

import (
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/yuin/goldmark/ast"
	ext "github.com/yuin/goldmark/extension/ast"
)

// Plain pasted rows are a chat convenience. Only infer their columns from
// prose. A pipe inside code, an equation or a link belongs to that span.
func (r *formatter) paragraph(n ast.Node, width int) string {
	var body strings.Builder
	literalPipe := false
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		s := r.node(child, width)
		if strings.Contains(s, "|") {
			t, ok := child.(*ast.Text)
			literalPipe = literalPipe || !ok || strings.Contains(string(t.Value(r.source)), `\|`)
		}
		body.WriteString(s)
	}
	s := body.String()
	if literalPipe || !strings.Contains(s, "|") || !strings.Contains(s, "\n") {
		return wrapProse(s, width)
	}
	lines := strings.Split(s, "\n")
	fields := func(line string) []string {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") && !strings.Contains(line, " | ") {
			return nil
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i, cell := range cells {
			cells[i] = strings.TrimSpace(cell)
		}
		return cells
	}
	var blocks []string
	for len(lines) > 0 {
		rows := [][]string{fields(lines[0])}
		for len(rows[0]) > 1 && len(rows) < len(lines) {
			row := fields(lines[len(rows)])
			if len(row) != len(rows[0]) {
				break
			}
			rows = append(rows, row)
		}
		if len(rows) > 1 {
			blocks = append(blocks, drawTable(rows, nil, width))
		} else {
			blocks = append(blocks, wrapProse(lines[0], width))
		}
		lines = lines[len(rows):]
	}
	return strings.Join(blocks, "\n")
}

func (r *formatter) table(t *ext.Table, width int) string {
	var rows [][]string
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		var fields []string
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			fields = append(fields, r.children(cell, width, ""))
		}
		rows = append(rows, fields)
	}
	return drawTable(rows, t.Alignments, width)
}

func drawTable(rows [][]string, align []ext.Alignment, width int) string {
	naturalWidth := len(rows[0]) - 1
	for col := range rows[0] {
		widest := 0
		for _, row := range rows {
			widest = max(widest, lipgloss.Width(row[col]))
		}
		naturalWidth += widest + 1
	}
	if naturalWidth <= width {
		grid := table.New().Headers(rows[0]...).Rows(rows[1:]...).BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
			StyleFunc(func(row, col int) lipgloss.Style {
				s := lipgloss.NewStyle().PaddingRight(1).Bold(row == table.HeaderRow)
				if len(align) == 0 {
					return s
				}
				switch align[col] {
				case ext.AlignRight:
					return s.Align(lipgloss.Right)
				case ext.AlignCenter:
					return s.Align(lipgloss.Center)
				}
				return s
			}).String()
		return strings.ReplaceAll(grid, "\u200b", "")
	}
	if len(rows) == 1 {
		return wrapProse(strings.Join(rows[0], " | "), width)
	}
	var records []string
	for _, row := range rows[1:] {
		var fields []string
		for i, v := range row {
			fields = append(fields, wrapProse(bold.Render(rows[0][i])+": "+v, width))
		}
		records = append(records, strings.Join(fields, "\n"))
	}
	return strings.Join(records, "\n\n")
}
