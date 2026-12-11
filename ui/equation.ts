import { BoxRenderable, ImageRenderable, TextRenderable, type RenderContext, type ImageRenderableOptions, type Selection } from "@opentui/core"
import { renderLatexToPng } from "opentui-math/graphics"

// The formula is one selectable object in the layout, regardless of how it is painted.
export class Equation extends BoxRenderable {
  constructor(ctx: RenderContext, source: string, tex: string, inline: boolean) {
    super(ctx, { alignSelf: "flex-start", maxWidth: "100%", flexShrink: 0 })
    const label = new TextRenderable(ctx, { content: source, wrapMode: "char" })
    this.add(label)
    if (!(ctx.capabilities?.kitty_graphics || ctx.capabilities?.sixel)) return
    void renderLatexToPng(tex, {
      displayMode: !inline, fontSize: 28, pixelRatio: 2, maxRasterPixels: 2_000_000,
    }).then(({ png, width, height, svg }) => {
      if (this.isDestroyed || svg.includes('data-mml-node="merror"')) return
      const rows = inline ? 1 : Math.max(1, Math.ceil(height / 64))
      const columns = Math.max(1, Math.ceil(width / (inline ? Math.max(32, height / 2) : 32)))
      if (inline && height > 85) return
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
