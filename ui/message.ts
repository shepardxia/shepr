import {
  BoxRenderable, MarkdownRenderable, StyledText, SyntaxStyle, TextRenderable,
  fg, link, type MarkdownBlock, type MarkdownInlineSpan, type RenderContext,
} from "@opentui/core"
import { bundledLanguages, bundledLanguagesAlias, codeToTokens } from "shiki"
import { pathToFileURL } from "node:url"
import { Equation } from "./equation"

export type Message = { author?: string; pane?: string; text: string; paths?: string[]; time?: string }
const codeColor = "#a9baff"

export function theme(ctx: RenderContext) {
  return SyntaxStyle.fromStyles({
    "markup.heading": { bold: true }, "markup.strong": { bold: true },
    "markup.italic": { italic: true }, "markup.raw": { fg: codeColor },
  }, ctx.nativeScene)
}

function paths(span: MarkdownInlineSpan): MarkdownInlineSpan[] {
  const withLink = (text: string) => ({ ...span, text, link: { url: pathToFileURL(text).href } })
  if (span.code || span.link) {
    if (span.text.startsWith("/") && !span.text.startsWith("//")) return [withLink(span.text)]
    return [span]
  }
  return span.text.split(/((?<!\S)\/(?!\/)[^\s]+?)(?=[.,;:!?]?(?:\s|$))/gu)
    .map((text, i) => i % 2 ? withLink(text) : { ...span, text })
}

// Promote runs of pipe-separated rows to standard Markdown tables before layout.
function tableMarkup(raw: string) {
  if (!raw.includes("|") || !raw.includes("\n")) return
  const lines = raw.split("\n")
  const fields = (line: string) => {
    if (!line.includes(" | ") && !line.trimStart().startsWith("|")) return 0
    // An escaped pipe or a pipe inside code is data.
    return line.trim().replace(/^\||\|$/g, "").replace(/\\\||`[^`]*`/g, "").split("|").length
  }
  const result: string[] = []
  for (let i = 0; i < lines.length;) {
    const start = i++, count = fields(lines[start])
    while (count > 1 && i < lines.length && fields(lines[i]) === count) i++
    if (i - start > 1) result.push("", lines[start], Array(count).fill("---").join(" | "), ...lines.slice(start + 1, i), "")
    else result.push(lines[start])
  }
  const marked = result.join("\n")
  return marked === raw ? undefined : marked
}

function mathParagraph(ctx: RenderContext, spans: MarkdownInlineSpan[]) {
  const column = new BoxRenderable(ctx, {})
  const newLine = () => {
    const row = new BoxRenderable(ctx, { flexDirection: "row", flexWrap: "wrap", minHeight: 1 })
    column.add(row)
    return row
  }
  let row = newLine()
  for (const span of spans) {
    if (span.math !== undefined) {
      row.add(new Equation(ctx, span.text, span.math, true))
      continue
    }
    for (const part of span.text.match(/\n|[^\S\n]+|\S+[^\S\n]*/gu) ?? []) {
      if (part === "\n") row = newLine()
      else row.add(new TextRenderable(ctx, { content: new StyledText([{ ...span, __isChunk: true, text: part }]), maxWidth: "100%", flexShrink: 0 }))
    }
  }
  return column
}

function code(ctx: RenderContext, text: string, language: string) {
  if (language === "json") {
    try { text = JSON.stringify(JSON.parse(text), null, 2) } catch { /* Show incomplete JSON verbatim. */ }
  }
  const view = new TextRenderable(ctx, { content: text, fg: codeColor, wrapMode: "char" })
  if (Object.hasOwn(bundledLanguages, language) || Object.hasOwn(bundledLanguagesAlias, language)) {
    void codeToTokens(text, { lang: language as keyof typeof bundledLanguages, theme: "catppuccin-mocha" })
      .then(({ tokens }) => {
        if (!view.isDestroyed) view.content = new StyledText(tokens.flatMap((line, i) => [
          ...(i ? [fg(codeColor)("\n")] : []), ...line.map(t => fg(t.color ?? codeColor)(t.content)),
        ]))
      }).catch(() => { /* The original code is already visible. */ })
  }
  return view
}

function body(ctx: RenderContext, source: string, syntaxStyle: SyntaxStyle, shorthand = true): MarkdownRenderable | TextRenderable {
  if (/^\s*[[{]/.test(source)) {
    try {
      JSON.parse(source)
      return code(ctx, source, "json")
    } catch { /* Ordinary Markdown can also start with a bracket. */ }
  }
  const graphics = ctx.capabilities?.kitty_graphics || ctx.capabilities?.sixel
  const margins = new Map<string, string[]>()
  const math = new Map<string, MarkdownInlineSpan[]>()
  const doc = new MarkdownRenderable(ctx, {
    content: source, syntaxStyle, extensions: ["math"], tableOptions: { style: "columns" },
    inlineHook(spans, block) {
      const indent = margins.get(block.source)
      let line = 0
      const styled = spans.flatMap(span => span.math === undefined ? paths(span) :
        [{ ...span, text: "$" + span.math + "$" }])
      if (indent) for (const span of styled) {
        span.text = span.text.replace(/\n/g, () => "\n" + (indent[++line] ?? ""))
      }
      if (graphics && !block.tableCell && styled.some(span => span.math !== undefined)) math.set(block.source, styled)
      return styled
    },
    renderBlock(block) {
      if (block.kind === "code" && block.lang === "math") return new Equation(ctx, block.raw.trimEnd(), block.text, false)
      if (block.kind === "code") return code(ctx, block.text, block.lang ?? "")
      if (block.kind === "paragraph") {
        const raw = block.raw.trimEnd()
        const table = shorthand && tableMarkup(raw)
        if (table) return body(ctx, table, syntaxStyle, false)
        if (/\n[ \t]+/.test(raw)) margins.set(raw.replace(/\n[ \t]+/g, "\n"),
          raw.split("\n").map(line => line.match(/^[ \t]*/)![0]))
      }
    },
  })
  // Native Markdown exposes inline content as styled text. A paragraph containing
  // pictures needs a row of widgets so the same layout handles wrapping and selection.
  if (math.size) {
    function rich(block: MarkdownBlock): BoxRenderable | undefined {
      const raw = block.raw.trimEnd().replace(/\n[ \t]+/g, "\n")
      const spans = math.get(block.kind === "heading" ? raw.replace(/^#{1,6}\s+/, "") : raw)
      if (spans && (block.kind === "paragraph" || block.kind === "heading")) return mathParagraph(ctx, spans)
      if (block.kind !== "list" && block.kind !== "quote" && block.kind !== "item") return
      const children = block.children
      const widgets = children.map(rich)
      if (!widgets.some(Boolean)) return
      const box = new BoxRenderable(ctx, block.kind === "quote" ? { border: ["left"], paddingLeft: 1 } : {})
      children.forEach((child, i) => {
        const content = widgets[i] ?? body(ctx, child.kind === "item"
          ? child.children.map(b => b.raw).join("\n\n") : child.raw, syntaxStyle)
        if (block.kind !== "list") { box.add(content); return }
        const row = new BoxRenderable(ctx, { flexDirection: "row" })
        row.add(new TextRenderable(ctx, { content: block.ordered ? ((block.start ?? 1) + i) + ". " : "• " }))
        content.flexShrink = 1
        row.add(content)
        box.add(row)
      })
      return box
    }
    const defaults = doc.renderBlock!
    doc.renderBlock = (block, context) => rich(block) ?? defaults(block, context)
  }
  return doc
}

export function messageView(ctx: RenderContext, m: Message, color: string, source: boolean, style: SyntaxStyle) {
  const box = new BoxRenderable(ctx, { flexShrink: 0 })
  if (m.author) box.add(new TextRenderable(ctx, {
    content: new StyledText([fg(color)(m.author), fg("#92949c")("  " + m.time)]),
  }))
  if (m.text) box.add(source || !m.author ? new TextRenderable(ctx, { content: m.text }) : body(ctx, m.text, style))
  for (const p of m.paths ?? []) box.add(new TextRenderable(ctx, {
    content: new StyledText([link(pathToFileURL(p).href)(p)]), wrapMode: "char",
  }))
  return box
}
