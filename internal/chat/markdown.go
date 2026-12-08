package chat

import (
	"bytes"
	"encoding/json"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/extension"
	"regexp"
	"strings"
	"unicode"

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

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM, roomMath{}))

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

func mentions(body string) []string {
	if !strings.Contains(body, "@") || isJSON([]byte(body)) {
		return nil
	}
	source := []byte(body)
	root := markdown.Parser().Parse(text.NewReader(source))
	var names []string
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch n := node.(type) {
			case *ast.CodeSpan:
				return ast.WalkSkipChildren, nil
			case *ast.Text:
				for _, m := range mentionRe.FindAllSubmatch(n.Value(source), -1) {
					names = append(names, string(m[1]))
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
