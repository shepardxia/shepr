package chat

import (
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"

	mathjax "github.com/d2lang/mathjax-go"
	"github.com/xo/okage/path"
	"github.com/xo/okage/roxmltree"
	"github.com/xo/okage/svg"
)

// A nonempty text node needs a system font. MathJax's portable glyphs are paths.
var systemFontGlyph = regexp.MustCompile(`<text(?:\s[^>]*)?>[^<]+`)

type equation struct {
	source                []byte
	ex, descent, minWidth float64
}

func layoutEquation(tex string, em float64, inline bool) (equation, bool) {
	// The TeX font has a 442-unit x-height on a 1000-unit em.
	ex := 0.442 * em
	s, err := mathjax.RenderWithOptions(tex, mathjax.Options{Display: !inline, Em: em, Ex: ex})
	if err != nil || strings.Contains(s, `data-mml-node="merror"`) || systemFontGlyph.MatchString(s) {
		return equation{}, false
	}
	doc, err := roxmltree.ParseRoot(s, roxmltree.DefaultParsingOptions())
	if err != nil {
		return equation{}, false
	}
	style, _ := doc.RootElement().Attribute(roxmltree.ExpandedNameFromStr("style"))
	eq := equation{source: []byte(s), ex: ex}
	for declaration := range strings.SplitSeq(style, ";") {
		k, v, _ := strings.Cut(declaration, ":")
		n, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "ex"), 64)
		switch strings.TrimSpace(k) {
		case "vertical-align":
			eq.descent = -n * ex
		case "min-width":
			eq.minWidth = n * ex
		}
	}
	return eq, true
}

func (e equation) drawing(ink color.NRGBA) *svg.Tree {
	// usvg resolves ex as half its configured font size. Labeled equations
	// have width="100%" and declare the intrinsic viewport in min-width.
	opts := []svg.Option{svg.WithLoadSystemFonts(false), svg.WithFontSize(float32(2 * e.ex)),
		svg.WithStyleSheet(fmt.Sprintf("svg { color: #%02x%02x%02x }", ink.R, ink.G, ink.B)),
		svg.WithImageHrefResolver(svg.ImageHrefResolver{
			ResolveData:   func(string, []byte) (svg.ImageKind, bool) { return nil, false },
			ResolveString: func(string) (svg.ImageKind, bool) { return nil, false },
		}),
	}
	if viewport, ok := path.SizeFromWH(float32(e.minWidth), 1); ok {
		opts = append(opts, svg.WithDefaultSize(viewport))
	}
	d, err := svg.New(opts...).Parse(e.source)
	if err != nil {
		return nil
	}
	return d.Tree()
}
