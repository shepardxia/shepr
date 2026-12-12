import { BoxRenderable, ImageRenderable, TextRenderable, type RenderContext, type ImageRenderableOptions, type Selection } from "@opentui/core"
// @ts-expect-error MathJax does not ship types for its packaged Node entry point.
import MathJax from "mathjax"
import { Resvg } from "@resvg/resvg-js"

// A widget displays one formula. MathJax's default inline output instead splits
// at break opportunities and returns several SVGs for a browser to lay out.
const typesetter = MathJax.init({
  loader: { load: ["input/tex", "output/svg"] },
  svg: { fontCache: "local", linebreaks: { inline: false } },
})

async function typeset(tex: string, inline: boolean, aspect: number) {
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

// The formula is one selectable object in the layout, regardless of how it is painted.
export class Equation extends BoxRenderable {
  constructor(ctx: RenderContext, source: string, tex: string, inline: boolean) {
    super(ctx, { alignSelf: "flex-start", maxWidth: "100%", flexShrink: 0 })
    const label = new TextRenderable(ctx, { content: source, wrapMode: "char" })
    this.add(label)
    if (!(ctx.capabilities?.kitty_graphics || ctx.capabilities?.sixel)) return
    if (tex.length > 16_384) return
    const pixels = ctx.resolution
    const aspect = pixels?.height && ctx.width ? (pixels.width / ctx.width) / (pixels.height / ctx.height) : 0.5
    void typeset(tex, inline, aspect).then(result => {
      if (!result || this.isDestroyed) return
      const { png, columns, rows } = result
      this.width = columns
      const image = new FormulaImage(ctx, source, {
        source: png, width: columns, maxWidth: "100%", height: rows,
        onLoad: () => {
          const fit = () => {
            const legible = this.width >= columns * (inline ? 1 : 0.75)
            image.visible = image.selectable = legible
            label.visible = label.selectable = !legible
          }
          this.onSizeChange = fit
          fit()
        },
        onError: () => { label.visible = true },
      })
      this.add(image)
    }).catch(() => { /* The authored expression is already visible. */ })
  }
}

class FormulaImage extends ImageRenderable {
  constructor(ctx: RenderContext, readonly sourceText: string, options: ImageRenderableOptions) {
    super(ctx, options)
    this.selectable = true
  }
  override shouldStartSelection() { return true }
  override getSelectedText() { return this.sourceText }
  override onSelectionChanged(selection: Selection | null) {
    let hit = false
    if (selection?.isActive) {
      let { anchor: a, focus: b } = selection
      if (a.y > b.y || (a.y === b.y && a.x > b.x)) [a, b] = [b, a]
      const last = this.y + this.height - 1
      hit = last >= a.y && this.y <= b.y && (last > a.y || this.x + this.width > a.x)
        && (this.y < b.y || this.x <= b.x)
    }
    if (this.parent instanceof BoxRenderable) this.parent.backgroundColor = hit ? "#465477" : "transparent"
    return hit
  }
}
