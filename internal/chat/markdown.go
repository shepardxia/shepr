package chat

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	pass "github.com/gohugoio/hugo-goldmark-extensions/passthrough"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM, pass.New(pass.Config{
		InlineDelimiters: []pass.Delimiters{{Open: `\(`, Close: `\)`}},
		BlockDelimiters:  []pass.Delimiters{{Open: "$$", Close: "$$"}, {Open: `\[`, Close: `\]`}},
	})),
	goldmark.WithParserOptions(
		parser.WithBlockParsers(util.Prioritized(chatParagraph{parser.NewParagraphParser()}, 999)),
		parser.WithInlineParsers(util.Prioritized(dollarParser{}, 500), util.Prioritized(pathParser{}, 500)),
	),
)

// Goldmark's default paragraph Close strips the left margin from every line.
// Chat keeps authored line breaks and their indentation together.
type chatParagraph struct{ parser.BlockParser }

func (chatParagraph) Close(n ast.Node, reader text.Reader, _ parser.Context) {
	lines := n.Lines()
	last := lines.Len() - 1
	if last >= 0 {
		line := lines.At(last)
		lines.Set(last, line.TrimRightSpace(reader.Source()))
	}
}

// Dollar math may start with a digit, but cannot close immediately before one.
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

const mentionStart = `(?i)(?:^|[\s,;:!?("'\[\{])@`
const handle = `[a-z][a-z0-9_-]*`

var mentionRe = regexp.MustCompile(mentionStart + "(" + handle + ")")
var mentionAtCursor = regexp.MustCompile(mentionStart + "(" + handle + "|)$")

func plainText(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(ansi.Strip(s))
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

func mentions(body string) map[string]bool {
	if !strings.Contains(body, "@") || isJSON([]byte(body)) {
		return nil
	}
	source := []byte(body)
	root := markdown.Parser().Parse(text.NewReader(source))
	names := map[string]bool{}
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch n := node.(type) {
			case *ast.CodeSpan:
				return ast.WalkSkipChildren, nil
			case *ast.Text:
				for _, m := range mentionRe.FindAllSubmatch(n.Value(source), -1) {
					names[strings.ToLower(string(m[1]))] = true
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return names
}

func isJSON(source []byte) bool {
	s := bytes.TrimSpace(source)
	return len(s) > 0 && (s[0] == '{' || s[0] == '[') && json.Valid(s)
}

func prettyJSON(source []byte) []byte {
	var b bytes.Buffer
	if json.Indent(&b, bytes.TrimSpace(source), "", "  ") == nil {
		return b.Bytes()
	}
	return source
}
