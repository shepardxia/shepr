package chat

import (
	"encoding/xml"
	"fmt"
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"

	mathjax "github.com/d2lang/mathjax-go"
	"github.com/xo/okage/svg"
)

// MathJax emits self-contained glyph paths. A glyph requiring a system font
// has no portable ink metrics, so the caller keeps the authored TeX for it.
var equationSVG = svg.New(svg.WithLoadSystemFonts(false), svg.WithImageHrefResolver(svg.ImageHrefResolver{
	ResolveData:   func(string, []byte) (svg.ImageKind, bool) { return nil, false },
	ResolveString: func(string) (svg.ImageKind, bool) { return nil, false },
}))

// Labels may include empty <text> anchors. A nonempty text node uses
// font fallback instead of MathJax's embedded paths.
var systemFontGlyph = regexp.MustCompile(`<text(?:\s[^>]*)?>[^<]+`)

type equation struct {
	body, viewBox           string
	width, height, baseline float64
}

func layoutEquation(tex string, em float64, inline bool) (equation, bool) {
	// MathJax's TeX font has a 442-unit x-height on a 1000-unit em.
	ex := 0.442 * em
	s, err := mathjax.RenderWithOptions(tex, mathjax.Options{Display: !inline, Em: em, Ex: ex})
	if err != nil || strings.Contains(s, `data-mml-node="merror"`) || systemFontGlyph.MatchString(s) {
		return equation{}, false
	}
	dec := xml.NewDecoder(strings.NewReader(s))
	token, err := dec.Token()
	root, ok := token.(xml.StartElement)
	if err != nil || !ok || root.Name.Local != "svg" {
		return equation{}, false
	}
	attrs := map[string]string{}
	for _, a := range root.Attr {
		attrs[a.Name.Local] = a.Value
	}
	for style := range strings.SplitSeq(attrs["style"], ";") {
		if k, v, ok := strings.Cut(style, ":"); ok {
			attrs[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	// Labeled equations use a responsive viewport. Its declared min-width
	// includes the tag column and preserves the inner SVG's end alignment.
	w := attrs["width"]
	if w == "100%" {
		w = attrs["min-width"]
	}
	length := func(s string) float64 {
		if s == "0" {
			return 0
		}
		n, ok := strings.CutSuffix(s, "ex")
		if !ok {
			return math.NaN()
		}
		v, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return math.NaN()
		}
		return v * ex
	}
	eq := equation{body: s[dec.InputOffset():], viewBox: attrs["viewBox"], width: length(w), height: length(attrs["height"])}
	eq.baseline = eq.height + length(attrs["vertical-align"])
	return eq, eq.width > 0 && eq.width < 1e6 && eq.height > 0 && eq.height < 1e6 && !math.IsNaN(eq.baseline) && !math.IsInf(eq.baseline, 0)
}

func (eq equation) drawing(ink color.NRGBA) *svg.Tree {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%f" height="%f" color="#%02x%02x%02x"`, eq.width, eq.height, ink.R, ink.G, ink.B)
	if eq.viewBox != "" {
		fmt.Fprintf(&b, ` viewBox="%s"`, eq.viewBox)
	}
	b.WriteByte('>')
	b.WriteString(eq.body)
	doc, err := equationSVG.Parse([]byte(b.String()))
	if err != nil {
		return nil
	}
	return doc.Tree()
}
