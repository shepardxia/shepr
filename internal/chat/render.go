package chat

import (
	"bytes"
	"html"
	"net/url"
	"strings"
	"unicode"

	glam "charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	pass "github.com/gohugoio/hugo-goldmark-extensions/passthrough"
	"github.com/yuin/goldmark/ast"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var bold = lipgloss.NewStyle().Bold(true)

var chatStyle = func() glam.StyleConfig {
	var s glam.StyleConfig
	s.Strong.Bold, s.Heading.Bold, s.Emph.Italic = new(true), new(true), new(true)
	s.Strikethrough.CrossedOut = new(true)
	s.Heading.BlockSuffix = "\n"
	s.HorizontalRule.Format = "───"
	s.List.LevelIndent, s.Item.BlockPrefix, s.Enumeration.BlockPrefix = 2, "• ", ". "
	s.Task.Ticked, s.Task.Unticked = "☑ ", "☐ "
	s.BlockQuote.Indent, s.BlockQuote.IndentToken = new(uint(1)), new("│")
	s.CodeBlock.Theme = "native"
	s.Code.Color = new("6")
	s.LinkText.Bold, s.ImageText.Bold = new(true), new(true)
	return s
}()

type picture struct {
	id     int
	upload string
}
type renderedMessage struct {
	lines    []string
	pictures []picture
}

type paneLayout struct {
	width int
	math  paneMath
	dir   string
}

// Each render owns its parse tree. Source records can be delivered or reflowed independently.
type formatter struct {
	paneLayout
	styles   roomStyles
	source   []byte
	pictures []picture
}

type roomStyles map[string]lipgloss.Style

func (c *chat) styles() roomStyles {
	s := roomStyles{human: c.nameStyle(human, "")}
	for pane := range c.colors {
		s[pane] = c.nameStyle("", pane)
	}
	for _, a := range c.members() {
		s["@"+strings.ToLower(a.Handle())] = c.nameStyle(a.Handle(), a.PaneID)
	}
	return s
}

func (d paneLayout) render(msg message, styles roomStyles) renderedMessage {
	author, ok := styles[msg.pane]
	if msg.pane == "" && msg.author == human {
		author, ok = styles[human]
	}
	if !ok {
		author = bold
	}
	if msg.audience == noteAudience {
		return renderedMessage{lines: strings.Split(faint.Render(lipgloss.Wrap(msg.text, d.width, "")), "\n")}
	}
	r := formatter{paneLayout: d, styles: styles}
	lines := []string{lipgloss.Wrap(author.Render(msg.author)+"  "+faint.Render(msg.at.Format("15:04")), d.width, "")}
	if msg.text != "" {
		lines = append(lines, r.body(msg.text))
	}
	for _, img := range msg.images {
		uri := (&url.URL{Scheme: "file", Path: img.path}).String()
		lines = append(lines, lipgloss.Wrap(ansi.SetHyperlink(uri)+img.name+ansi.ResetHyperlink(), d.width, ""))
	}
	return renderedMessage{strings.Split(strings.Join(lines, "\n"), "\n"), r.pictures}
}

func (r *formatter) body(body string) string {
	r.source = []byte(strings.ReplaceAll(body, "\t", "    "))
	if isJSON(r.source) {
		return ansi.Hardwrap(string(prettyJSON(r.source)), r.width, true)
	}
	r.source = addTableDelimiters(r.source)
	root := markdown.Parser().Parse(text.NewReader(r.source))
	r.prepare(root, r.width)
	g := glam.NewRenderer(glam.Options{WordWrap: r.width, PreserveNewLines: true, InlineTableLinks: true, Styles: chatStyle})
	out := renderer.NewRenderer(renderer.WithNodeRenderers(util.Prioritized(g, 100)))
	var b bytes.Buffer
	if err := out.Render(&b, r.source, root); err != nil {
		r.pictures = nil
		return ansi.Hardwrap(body, r.width, true)
	}
	lines := strings.Split(b.String(), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Trim(ansi.Hardwrap(strings.Join(lines, "\n"), r.width, true), "\n")
}

// Glamour consumes ordinary Goldmark nodes. Only room-specific extensions need translating.
func (r *formatter) segment(value string) text.Segment {
	start := len(r.source)
	r.source = append(r.source, value...)
	return text.NewSegment(start, len(r.source))
}

func (r *formatter) prepare(parent ast.Node, width int) {
	for n := parent.FirstChild(); n != nil; {
		next := n.NextSibling()
		var value string
		switch v := n.(type) {
		case *ast.Text:
			raw := string(v.Value(r.source))
			shown := raw
			if parent.Kind() == ast.KindCodeSpan {
				// Glamour decodes entities in code spans. Keep the authored text.
				shown = strings.ReplaceAll(raw, "&", "&amp;")
			} else {
				if strings.Contains(raw, "&#") && strings.ContainsFunc(html.UnescapeString(raw), unicode.IsControl) {
					shown = html.EscapeString(raw)
				}
				if strings.Contains(shown, "@") {
					shown = mentionRe.ReplaceAllStringFunc(shown, func(s string) string {
						before, name, _ := strings.Cut(s, "@")
						if style, ok := r.styles["@"+strings.ToLower(name)]; ok {
							return before + style.Render("@"+name)
						}
						return s
					})
				}
			}
			if shown != raw {
				v.Segment = r.segment(shown)
			}
		case *ast.RawHTML, *ast.HTMLBlock:
			value = string(n.Text(r.source))
		case *pass.PassthroughInline:
			authored := v.Segment.Value(r.source)
			// The adjoining parts of the same word wrap with the formula.
			available := width
			if prev, ok := v.PreviousSibling().(*ast.Text); ok && !prev.SoftLineBreak() && !prev.HardLineBreak() {
				word := string(prev.Value(r.source))
				available -= ansi.StringWidth(word[strings.LastIndexAny(word, " \t\n")+1:])
			}
			if after, ok := next.(*ast.Text); ok {
				word := string(after.Value(r.source))
				if end := strings.IndexFunc(word, unicode.IsSpace); end >= 0 {
					word = word[:end]
				}
				available -= ansi.StringWidth(word)
			}
			value = r.typeset(string(withoutDelimiters(authored, v.Delimiters)), available, true)
			if value == "" {
				value = string(authored)
			}
		case *pass.PassthroughBlock:
			value = r.displayEquation(withoutDelimiters(v.Lines().Value(r.source), v.Delimiters), width)
		case *ast.FencedCodeBlock:
			switch strings.ToLower(string(v.Language(r.source))) {
			case "math":
				value = r.displayEquation(v.Lines().Value(r.source), width)
			case "json":
				s := r.segment(string(prettyJSON(v.Lines().Value(r.source))) + "\n")
				v.Lines().Clear()
				v.Lines().Append(s)
			}
		case *ext.Table:
			r.prepare(v, 0)
			value = r.table(v, width)
		case *ast.ListItem, *ast.Blockquote:
			r.prepare(n, max(0, width-3))
		default:
			r.prepare(n, width)
		}
		if value != "" {
			var replacement ast.Node = ast.NewTextSegment(r.segment(html.EscapeString(strings.ReplaceAll(value, `\`, `\\`))))
			if n.Type() == ast.TypeBlock {
				p := ast.NewParagraph()
				p.AppendChild(p, replacement)
				replacement = p
			}
			parent.ReplaceChild(parent, n, replacement)
		}
		n = next
	}
}

func (r *formatter) displayEquation(source []byte, width int) string {
	s := strings.TrimSpace(string(source))
	if drawn := r.typeset(s, width, false); drawn != "" {
		return drawn
	}
	return s
}
