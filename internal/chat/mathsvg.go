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

func layoutEquation(tex string, em float64, inline bool, ink color.NRGBA) (*svg.Tree, float64) {
	// The TeX font has a 442-unit x-height on a 1000-unit em.
	ex := 0.442 * em
	s, err := mathjax.RenderWithOptions(tex, mathjax.Options{Display: !inline, Em: em, Ex: ex})
	if err != nil || strings.Contains(s, `data-mml-node="merror"`) || systemFontGlyph.MatchString(s) {
		return nil, 0
	}
	doc, err := roxmltree.Parse(s)
	if err != nil {
		return nil, 0
	}
	style, _ := doc.RootElement().Attribute(roxmltree.ExpandedNameFromStr("style"))
	var descent, minWidth float64
	for declaration := range strings.SplitSeq(style, ";") {
		k, v, _ := strings.Cut(declaration, ":")
		n, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "ex"), 64)
		switch strings.TrimSpace(k) {
		case "vertical-align":
			descent = -n * ex
		case "min-width":
			minWidth = n * ex
		}
	}
	// usvg resolves ex as half its configured font size. Labeled equations
	// have width="100%" and declare the intrinsic viewport in min-width.
	opts := []svg.Option{svg.WithLoadSystemFonts(false), svg.WithFontSize(float32(2 * ex)),
		// MathJax draws glyphs in 1000 units per em. A 24-unit outline
		// adds about half a pixel of weight at the room's 20 px text size.
		svg.WithStyleSheet(fmt.Sprintf(`svg { color: #%02x%02x%02x }
			[data-c] { stroke-width: 24; stroke-linejoin: round }`, ink.R, ink.G, ink.B)),
		svg.WithImageHrefResolver(svg.ImageHrefResolver{
			ResolveData:   func(string, []byte) (svg.ImageKind, bool) { return nil, false },
			ResolveString: func(string) (svg.ImageKind, bool) { return nil, false },
		}),
	}
	if viewport, ok := path.SizeFromWH(float32(minWidth), 1); ok {
		opts = append(opts, svg.WithDefaultSize(viewport))
	}
	tree, _ := svg.FromXMLTree(doc, opts...)
	return tree, descent
}
