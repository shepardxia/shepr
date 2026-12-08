package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	pass "github.com/gohugoio/hugo-goldmark-extensions/passthrough"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.Table, roomMath{}))
var bold = lipgloss.NewStyle().Bold(true)

// Limit the reading width of prose. Tables, code and equations use the pane.
const proseWidth = 92

const mentionStart = `(?i)(?:^|[\s,;:!?("'\[\{])@`
const handle = `[a-z][a-z0-9_-]*`

var mentionRe = regexp.MustCompile(mentionStart + "(" + handle + ")")
var mentionAtCursor = regexp.MustCompile(mentionStart + "(" + handle + "|)$")

// plainText strips terminal instructions at ingress while preserving indentation.
func plainText(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(ansi.Strip(s))
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

type markdownBody struct {
	source []byte
	root   ast.Node
}

func parseBody(s string) markdownBody {
	source := []byte(strings.ReplaceAll(s, "\t", "    "))
	if t := bytes.TrimSpace(source); len(t) != 0 && (t[0] == '{' || t[0] == '[') {
		if formatted, ok := prettyJSON(t); ok {
			return markdownBody{source: formatted}
		}
	}
	root := markdown.Parser().Parse(text.NewReader(source))
	if bytes.ContainsRune(source, '|') {
		if normalized := looseTables(root, source); normalized != nil {
			source = normalized
			root = markdown.Parser().Parse(text.NewReader(source))
		}
	}
	return markdownBody{source, root}
}

func (b markdownBody) mentions() []string {
	if b.root == nil {
		return nil
	}
	var names []string
	_ = ast.Walk(b.root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch v := n.(type) {
			case *ast.CodeSpan:
				return ast.WalkSkipChildren, nil
			case *ast.Text:
				for _, m := range mentionRe.FindAllSubmatch(v.Value(b.source), -1) {
					names = append(names, string(m[1]))
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return names
}

type terminalMarkdown struct {
	source      []byte
	names       map[string]lipgloss.Style
	math        paneMath
	dir         string
	uploads     *strings.Builder
	inlineWidth int
}

func (r terminalMarkdown) inlines(n ast.Node) string {
	var b strings.Builder
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch v := child.(type) {
		case *pass.PassthroughInline:
			authored := v.Segment.Value(r.source)
			expr := withoutDelimiters(authored, v.Delimiters)
			formula := r.typeset(string(expr), r.inlineWidth, true)
			if formula == "" {
				formula = string(authored)
			}
			b.WriteString(formula)
		case *ast.Text:
			value := mentionRe.ReplaceAllStringFunc(string(v.Value(r.source)), func(s string) string {
				lead, name, _ := strings.Cut(s, "@")
				if style, ok := r.names[strings.ToLower(name)]; ok {
					return lead + style.Render("@"+name)
				}
				return s
			})
			b.Write(util.UnescapePunctuations([]byte(value)))
			if v.SoftLineBreak() || v.HardLineBreak() {
				b.WriteByte('\n')
			}
		case *ast.CodeSpan:
			b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Render(string(v.Text(r.source))))
		case *ast.Emphasis:
			b.WriteString(lipgloss.NewStyle().Italic(v.Level == 1).Bold(v.Level == 2).Render(r.inlines(v)))
		case *ast.Link:
			b.WriteString(r.inlines(v) + " (" + string(v.Destination) + ")")
		case *ast.Image:
			b.WriteString(r.inlines(v) + " (" + string(v.Destination) + ")")
		case *ast.AutoLink:
			b.Write(v.Label(r.source))
		case *ast.RawHTML:
			b.Write(v.Segments.Value(r.source))
		case *ast.String:
			b.Write(v.Value)
		default:
			b.WriteString(r.inlines(child))
		}
	}
	return b.String()
}

func (r terminalMarkdown) blocks(n ast.Node, width int) string {
	var b strings.Builder
	tight := false
	if list, ok := n.Parent().(*ast.List); ok {
		tight = list.IsTight
	}
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if prev := child.PreviousSibling(); prev != nil {
			b.WriteByte('\n')
			// A displayed equation sits between the lines it belongs to.
			if !tight && !r.isDisplayMath(prev) && !r.isDisplayMath(child) && (child.Kind() != ast.KindList || child.HasBlankPreviousLines()) {
				b.WriteByte('\n')
			}
		}
		b.WriteString(r.block(child, width))
	}
	return b.String()
}

func (r terminalMarkdown) isDisplayMath(n ast.Node) bool {
	switch v := n.(type) {
	case *pass.PassthroughBlock:
		return true
	case *ast.FencedCodeBlock:
		return strings.EqualFold(string(v.Language(r.source)), "math")
	}
	return false
}

func (r terminalMarkdown) block(n ast.Node, width int) string {
	switch v := n.(type) {
	case *pass.PassthroughBlock:
		return r.displayMath(withoutDelimiters(v.Lines().Value(r.source), v.Delimiters), width)
	case *ast.Paragraph, *ast.TextBlock, *ast.Heading:
		return r.paragraph(n, min(width, proseWidth))
	case *ast.ThematicBreak:
		return faint.Render(strings.Repeat("─", min(width, 32)))
	case *ast.FencedCodeBlock:
		code := v.Lines().Value(r.source)
		switch strings.ToLower(string(v.Language(r.source))) {
		case "math":
			return r.displayMath(code, width)
		case "json":
			code, _ = prettyJSON(code)
		}
		return literal(code, width)
	case *ast.CodeBlock, *ast.HTMLBlock:
		return literal(n.Text(r.source), width)
	case *ast.Blockquote:
		return r.prefixed(n, "│ ", "│ ", width)
	case *ast.List:
		var items []string
		i := v.Start
		for item := v.FirstChild(); item != nil; item = item.NextSibling() {
			prefix := "• "
			if v.IsOrdered() {
				prefix = fmt.Sprintf("%d%c ", i, v.Marker)
				i++
			}
			if n.Parent().Kind() != ast.KindListItem && width >= ansi.StringWidth(prefix)+4 {
				prefix = "  " + prefix
			}
			items = append(items, r.prefixed(item, prefix, strings.Repeat(" ", ansi.StringWidth(prefix)), width))
		}
		if !v.IsTight {
			return strings.Join(items, "\n\n")
		}
		return strings.Join(items, "\n")
	case *ext.Table:
		return r.table(v, width)
	}
	return r.blocks(n, width)
}

func (r terminalMarkdown) paragraph(n ast.Node, width int) string {
	r.inlineWidth = width
	uploads := r.uploads
	var local strings.Builder
	r.uploads = &local
	s := strings.TrimSpace(r.inlines(n))
	// A formula is one word for wrapping. If the author joined it to a
	// longer word that must be hard-wrapped, use the text form in that paragraph.
	if local.Len() > 0 {
		for line := range strings.SplitSeq(ansi.Wordwrap(s, width, ""), "\n") {
			if strings.ContainsRune(line, kitty.Placeholder) && ansi.StringWidth(line) > width {
				r.inlineWidth = 0
				s = strings.TrimSpace(r.inlines(n))
				local.Reset()
				break
			}
		}
		uploads.WriteString(local.String())
	}
	if n.Kind() == ast.KindHeading {
		s = bold.Render(s)
	}
	return lipgloss.Wrap(s, width, "")
}

func (r terminalMarkdown) prefixed(n ast.Node, first, rest string, width int) string {
	w := ansi.StringWidth(first)
	if w+2 > width {
		return r.blocks(n, width)
	}
	return first + strings.ReplaceAll(r.blocks(n, width-w), "\n", "\n"+rest)
}

func prettyJSON(source []byte) ([]byte, bool) {
	var buf bytes.Buffer
	if json.Indent(&buf, bytes.TrimSpace(source), "", "  ") == nil {
		return buf.Bytes(), true
	}
	return source, false
}

func literal(source []byte, width int) string {
	return ansi.Hardwrap(strings.TrimSuffix(string(source), "\n"), width, true)
}

type messageLayout struct {
	terminalMarkdown
	msg    message
	author lipgloss.Style
}

// Snapshot the room on the UI loop. Typesetting this message may continue
// while the roster changes or the user edits their next message.
func (c *chat) layout(msg message) messageLayout {
	r := terminalMarkdown{source: msg.body.source, names: map[string]lipgloss.Style{}, math: c.math, dir: c.dir}
	for _, a := range c.members() {
		r.names[strings.ToLower(a.Handle())] = c.nameStyle(a.Handle(), a.PaneID)
	}
	return messageLayout{r, msg, c.nameStyle(msg.author, msg.pane)}
}

func (l messageLayout) render(width int) string {
	if width <= 1 {
		// singleColumn strips all terminal controls. Keep readable formula
		// text instead of producing image cells whose upload would be lost.
		l.math.graphics = false
		l.dir = ""
		return singleColumn(l.render(2))
	}
	msg := l.msg
	if msg.audience == noteAudience {
		indent := strings.Repeat(" ", min(2, width-2))
		return faint.Render(indent + strings.ReplaceAll(lipgloss.Wrap(strings.ReplaceAll(msg.text, "\t", "    "), width-len(indent), ""), "\n", "\n"+indent))
	}
	head := l.author.Render(msg.author) + "  " + faint.Render(msg.at.Format("15:04"))
	parts := []string{"", lipgloss.Wrap(head, width, "")}
	var uploads strings.Builder
	if msg.text != "" {
		r := l.terminalMarkdown
		r.uploads = &uploads
		if msg.body.root == nil {
			parts = append(parts, literal(r.source, width))
		} else {
			block := r.blocks(msg.body.root, width)
			if block == "" {
				block = literal(r.source, width)
			}
			parts = append(parts, block)
		}
	}
	for _, img := range msg.images {
		uri := (&url.URL{Scheme: "file", Path: img.path}).String()
		label := ansi.SetHyperlink(uri) + img.name + ansi.ResetHyperlink()
		parts = append(parts, lipgloss.Wrap(label, width, ""))
	}
	return uploads.String() + strings.Join(parts, "\n")
}

// Fall back to a replacement glyph for an indivisible two-cell grapheme.
func singleColumn(block string) string {
	var narrow strings.Builder
	for rest := ansi.Strip(block); len(rest) > 0; {
		cluster, w := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if w > 1 {
			narrow.WriteRune('�')
		} else {
			narrow.WriteString(cluster)
		}
		rest = rest[len(cluster):]
	}
	return ansi.Hardwrap(narrow.String(), 1, true)
}
