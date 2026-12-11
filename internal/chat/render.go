package chat

import (
	"fmt"
	"html"
	"image/color"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
	pass "github.com/gohugoio/hugo-goldmark-extensions/passthrough"
	"github.com/yuin/goldmark/ast"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var codeStyle = lipgloss.NewStyle().Foreground(ansi.BrightBlue)
var bold = lipgloss.NewStyle().Bold(true)

type renderedMessage struct {
	lines     []string
	equations map[int]string
}

type displayOptions struct {
	source, graphics bool
	cellW, cellH     int
	ink              color.NRGBA
}

type formatter struct {
	display   displayOptions
	source    []byte
	graphics  io.Writer
	equations map[int]string
}

func (c *chat) render(msg message, width int, display displayOptions, graphics io.Writer) renderedMessage {
	if msg.audience == noteAudience {
		return renderedMessage{lines: strings.Split(faint.Render(lipgloss.Wrap(msg.text, width, "")), "\n")}
	}
	r := formatter{display: display, graphics: graphics}
	header := c.nameStyle(msg.author, msg.pane).Render(msg.author) + "  " + faint.Render(msg.at.Format("15:04"))
	lines := strings.Split(lipgloss.Wrap(header, width, ""), "\n")
	if msg.text != "" {
		lines = append(lines, strings.Split(r.body(msg.text, width), "\n")...)
	}
	for _, img := range msg.images {
		label := fileLink(img.path)
		lines = append(lines, strings.Split(lipgloss.Wrap(label, width, ""), "\n")...)
	}
	return renderedMessage{lines, r.equations}
}

func (r *formatter) body(body string, width int) string {
	if strings.Contains(body, "\t") {
		lines := strings.Split(body, "\n")
		for i, line := range lines {
			fields := strings.Split(line, "\t")
			for j, field := range fields[:len(fields)-1] {
				fields[j] += strings.Repeat(" ", 4-ansi.StringWidth(field)%4)
			}
			lines[i] = strings.Join(fields, "")
		}
		body = strings.Join(lines, "\n")
	}
	if r.display.source {
		return ansi.Wrap(body, width, "")
	}
	r.source = []byte(body)
	if isJSON(r.source) {
		return codeBlock(string(prettyJSON(r.source)), "json", width)
	}
	root := markdown.Parser().Parse(text.NewReader(r.source))
	return r.children(root, width, "\n\n")
}

func (r *formatter) children(n ast.Node, width int, sep string) string {
	var parts []string
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		parts = append(parts, r.node(child, width))
	}
	return strings.Join(parts, sep)
}

func (r *formatter) node(n ast.Node, width int) string {
	src := r.source
	switch v := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return r.paragraph(n, width)
	case *ast.Text:
		value := string(util.UnescapePunctuations(v.Value(src)))
		if decoded := html.UnescapeString(value); !strings.ContainsFunc(decoded, unicode.IsControl) {
			value = decoded
		}
		if v.SoftLineBreak() || v.HardLineBreak() {
			value += "\n"
		}
		return value
	case *ast.Heading:
		return bold.Render(wrapProse(r.children(n, width, ""), width))
	case *ast.Emphasis:
		return lipgloss.NewStyle().Italic(v.Level == 1).Bold(v.Level == 2).Render(r.children(n, width, ""))
	case *ext.Strikethrough:
		return lipgloss.NewStyle().Strikethrough(true).Render(r.children(n, width, ""))
	case *ast.CodeSpan:
		if value := string(v.Text(src)); filepath.IsAbs(value) {
			return fileLink(value)
		}
		return codeStyle.Render(strings.ReplaceAll(string(v.Text(src)), "\n", " "))
	case *ast.Link:
		label, destination := r.children(n, width, ""), string(v.Destination)
		if filepath.IsAbs(label) && destination == "https://"+label {
			return fileLink(label)
		}
		if label != destination {
			return label + " (" + link(destination, destination) + ")"
		}
		return link(label, destination)
	case *ast.AutoLink:
		if path := string(v.Label(src)); filepath.IsAbs(path) {
			return fileLink(path)
		}
		return link(string(v.Label(src)), string(v.URL(src)))
	case *ast.Image:
		dest := string(v.Destination)
		if filepath.IsAbs(dest) {
			return link(dest, dest)
		}
		return dest
	case *ast.Blockquote:
		return r.indented(n, width, "│ ", "│ ", "\n\n")
	case *ast.List:
		var items []string
		for item := v.FirstChild(); item != nil; item = item.NextSibling() {
			mark := "• "
			if v.IsOrdered() {
				mark = fmt.Sprintf("%d. ", v.Start+len(items))
			}
			pad := strings.Repeat(" ", ansi.StringWidth(mark))
			items = append(items, r.indented(item, width, mark, pad, "\n"))
		}
		return strings.Join(items, "\n")
	case *ext.TaskCheckBox:
		if v.IsChecked {
			return "☑ "
		}
		return "☐ "
	case *ast.ThematicBreak:
		return strings.Repeat("─", min(3, width))
	case *ext.Table:
		return r.table(v, width)
	case *pass.PassthroughInline:
		tex := withoutDelimiters(v.Segment.Value(src), v.Delimiters)
		if cells := r.typeset(string(tex), width, true); cells != "" {
			return "\u200b" + cells + "\u200b"
		}
		return string(v.Segment.Value(src))
	case *pass.PassthroughBlock:
		return r.mathBlock(withoutDelimiters(v.Lines().Value(src), v.Delimiters), width)
	case *ast.FencedCodeBlock:
		body := v.Lines().Value(src)
		language := strings.ToLower(string(v.Language(src)))
		switch language {
		case "math":
			return r.mathBlock(body, width)
		case "json":
			body = prettyJSON(body)
		}
		return codeBlock(strings.TrimSuffix(string(body), "\n"), language, width)
	case *ast.CodeBlock:
		return codeBlock(strings.TrimSuffix(string(v.Lines().Value(src)), "\n"), "", width)
	case *ast.HTMLBlock:
		return ansi.Hardwrap(strings.TrimSuffix(string(n.Lines().Value(src)), "\n"), width, true)
	default:
		return string(n.Text(src))
	}
}

// Give the line breaker a break opportunity on each side of a typeset
// inline. This keeps the cell grid together even against a long identifier.
func wrapProse(s string, width int) string {
	s = ansi.Wrap(s, width, "\u200b")
	// A word preceded by padding can exceed the limit in a very narrow pane.
	if lipgloss.Width(s) > width {
		s = ansi.Hardwrap(s, width, false)
	}
	return independentLines(strings.ReplaceAll(s, "\u200b", ""))
}

func codeBlock(source, language string, width int) string {
	if language != "" {
		if lexer := lexers.Get(language); lexer != nil && lexer != lexers.Fallback {
			tokens, err := chroma.Coalesce(lexer).Tokenise(nil, source)
			var styled strings.Builder
			if err == nil && formatters.TTY16m.Format(&styled, styles.Get("catppuccin-mocha"), tokens) == nil {
				return independentLines(ansi.Hardwrap(styled.String(), width, true))
			}
		}
	}
	lines := strings.Split(ansi.Hardwrap(source, width, true), "\n")
	for i, line := range lines {
		lines[i] = codeStyle.Render(line)
	}
	return strings.Join(lines, "\n")
}

// Scrolling can reveal any row first. Each row must carry its own styles and links.
func independentLines(s string) string {
	var out strings.Builder
	w := lipgloss.NewWrapWriter(&out)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return out.String()
}

func link(label, dest string) string {
	if filepath.IsAbs(dest) && !strings.HasPrefix(dest, "//") {
		if path, err := url.PathUnescape(dest); err == nil {
			return fileLink(path)
		}
	}
	return ansi.SetHyperlink(string(util.URLEscape([]byte(dest), true))) + label + ansi.ResetHyperlink()
}

// Reserve the margin before laying out children. Each child wraps at its
// available width, including nested lists, tables and display equations.
func (r *formatter) indented(n ast.Node, width int, first, rest, sep string) string {
	margin := ansi.StringWidth(first)
	if margin >= width {
		return r.children(n, width, sep)
	}
	body := r.children(n, width-margin, sep)
	return first + strings.ReplaceAll(body, "\n", "\n"+rest)
}

func (r *formatter) mathBlock(source []byte, width int) string {
	tex := strings.TrimSpace(string(source))
	if drawn := r.typeset(tex, width, false); drawn != "" {
		return drawn
	}
	return lipgloss.Wrap(tex, width, "")
}
