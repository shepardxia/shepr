// @ts-expect-error MathJax does not ship types for its packaged Node entry point.
import MathJax from "mathjax"
import { Resvg } from "@resvg/resvg-js"

// A widget displays one formula. MathJax's default inline output instead splits
// at break opportunities and returns several SVGs for a browser to lay out.
const typesetter = MathJax.init({
  loader: { load: ["input/tex", "output/svg"] },
  svg: { fontCache: "local", linebreaks: { inline: false } },
})

export async function typeset(tex: string, inline: boolean, aspect: number) {
  const math = await typesetter
  const node = await math.tex2svgPromise(tex, { display: !inline })
  const a = math.startup.adaptor
  const [svg] = a.tags(node, "svg")
  if (!svg || a.tags(svg, "g").some((g: unknown) => a.getAttribute(g, "data-mml-node") === "merror")) return
  const [left, top, width, height] = String(a.getAttribute(svg, "viewBox")).split(/\s+/).map(Number)
  // MathJax uses 1000 units per em. Reserve whole terminal cells, including
  // the leading around the glyphs, so short expressions share the prose baseline.
  // One em occupies 93% of a row. Deep inline expressions use the
  // available row height before falling back to source.
  if (inline && height > 1450) return
  const cellH = inline ? Math.max(1075, height) : 1075
  const cellW = cellH * aspect
  const columns = Math.ceil(width / cellW), rows = inline ? 1 : Math.ceil(height / cellH)
  if (!(columns > 0 && rows > 0) || columns * rows > 1600) return
  const w = columns * cellW, h = rows * cellH
  const y = inline ? Math.max(top + height - h, Math.min(top, -0.77 * h)) : top - (h - height) / 2
  a.setAttribute(svg, "viewBox", [left - (w - width) / 2, y, w, h].join(" "))
  a.setAttribute(svg, "width", String(Math.max(1, Math.round(columns * 48 * aspect))))
  a.setAttribute(svg, "height", String(rows * 48))
  a.setAttribute(svg, "color", "#e8e8f0")
  return { png: new Resvg(a.serializeXML(svg), { font: { loadSystemFonts: false } }).render().asPng(), columns, rows }
}
