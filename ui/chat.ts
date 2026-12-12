import {
  createCliRenderer, createHostClipboard, createClipboard, createRendererClipboardAdapter,
  BoxRenderable, ScrollBoxRenderable, TextareaRenderable, TextRenderable, StyledText,
  fg, type CliRenderer, type Selection, type ClipboardService,
} from "@opentui/core"
import { basename, join } from "node:path"
import { writeFile } from "node:fs/promises"
import { spawn } from "node:child_process"
import { createInterface } from "node:readline"
import { MessageView, theme, type Message } from "./message"

type Member = { Name: string; Pane: string; Status: string; Waiting: string; Queued: number }
type RoomEvent = { type: "ready"; directory: string } | ({ type: "message" } & Message) | { type: "roster"; members: Member[] | null; addable: string[] | null }
type Send = (action: string, text: string, paths?: string[]) => void
const palette = ["#72dfec", "#df95de", "#efc779", "#8fb7ff", "#f08f92"]
const commands = ["/add", "/kick", "/help"]
const help = `/add <kind|name>  start or invite an agent
/kick <name>      remove an agent from the room
@one @two         direct a message to both
Enter sends · Shift+Enter adds a line · Tab completes
Drag to copy · Page Up/Down scroll · F2 shows source
Ctrl+V pastes · Ctrl+C clears the draft or quits`

class Transcript extends ScrollBoxRenderable {
  // OpenTUI drives edge scrolling from frame time, independently of wheel steps.
  protected override onUpdate(elapsed: number) {
    super.onUpdate(elapsed * 0.85)
  }
}

export function chatView(r: CliRenderer, clipboard: Pick<ClipboardService, "writeText" | "read">, send: Send) {
  let directory = ""
  const style = theme(r)
  const log = new Transcript(r, {
    flexGrow: 1, minHeight: 0, stickyScroll: true, stickyStart: "bottom", focusable: false,
    contentOptions: { gap: 1 }, scrollbarOptions: { visible: false },
    scrollAcceleration: { tick: () => 2, reset() {} },
  })
  const status = new TextRenderable(r, { height: 1, selectable: false })
  const input = new TextareaRenderable(r, {
    placeholder: "message the room · @name directs · /help", minHeight: 1, maxHeight: 8,
    flexGrow: 1, focusedBackgroundColor: "transparent", backgroundColor: "transparent",
    keyBindings: [
      { name: "return", action: "submit" }, { name: "return", shift: true, action: "newline" },
      { name: "return", meta: true, action: "newline" }, { name: "j", ctrl: true, action: "newline" },
    ],
  })
  const composer = new BoxRenderable(r, { flexDirection: "row", flexShrink: 0 })
  composer.add(new TextRenderable(r, { content: "› ", selectable: false }))
  composer.add(input)
  r.root.add(log)
  r.root.add(status)
  r.root.add(composer)
  input.focus()

  const sent: string[] = []
  const colors = new Map<string, string>()
  let members: Member[] = [], addable: string[] = [], paths: string[] = []
  let source = false, draft = "", recall = 0
  let paste: AbortController | undefined, sendAfterPaste = false

  function color(pane?: string) {
    if (!pane) return "#80dc9b"
    if (!colors.has(pane)) colors.set(pane, palette[colors.size % palette.length])
    return colors.get(pane)!
  }
  function append(m: Message) {
    if (log.getChildrenCount() === 1000) log.getChildren()[0].destroyRecursively()
    const view = new MessageView(r, m, color(m.pane), style)
    if (source) view.showSource(true)
    log.add(view)
  }
  function aroundCursor() {
    const before = input.getTextRange(0, input.cursorOffset)
    return { before, after: input.plainText.slice(before.length) }
  }
  function matches() {
    const { before, after } = aroundCursor()
    if (/^\S/.test(after)) return []
    const complete = (options: string[], prefix: string) => {
      const lower = prefix.toLowerCase()
      return options.filter(name => name.toLowerCase().startsWith(lower))
        .map(name => ({ name, suffix: name.slice(prefix.length) + " " }))
    }
    if (/^\/\w*$/.test(before)) return complete(commands, before)
    const invite = before.match(/^\/add\s+(\S*)$/)
    if (invite) return complete(addable, invite[1])
    const member = before.match(/(?:^\/kick\s+|(?:^|[\s,])@)([\w-]*)$/)
    return member ? complete(members.map(m => m.Name), member[1]) : []
  }
  function refresh() {
    const choices = matches()
    const parts = []
    if (source) parts.push(fg("#abb6cb")("Source · F2 to return   "))
    if (paste) parts.push(fg("#abb6cb")("pasting…  "))
    for (const p of paths) parts.push(fg("#abb6cb")(basename(p) + "  "))
    if (choices.length) parts.push(fg("#abb6cb")(choices.map(m => m.name).join("  ") + " ⇥"))
    else if (!members.length) parts.push(fg("#92949c")("no agents in the room yet · /add <kind> starts one"))
    else for (const m of members) {
      const dot = ({ idle: "●", done: "●", working: "◐", blocked: "○" })[m.Status] ?? "·"
      parts.push(fg(color(m.Pane))(dot + " " + m.Name + (m.Waiting ? ` (${m.Queued} queued, ${m.Waiting})` : "") + "  "))
    }
    status.content = new StyledText(parts)
  }

  r.keyInput.on("paste", event => {
    const path = new TextDecoder().decode(event.bytes)
    if (!/^\/(?!\/)\S+$/.test(path)) return
    const { before, after } = aroundCursor()
    input.insertText((/[\p{L}\p{N}.,;:!?]$/u.test(before) ? " " : "") + path +
      (/^[\p{L}\p{N}]/u.test(after) ? " " : ""))
    event.preventDefault()
  })
  input.onContentChange = refresh
  input.onCursorChange = refresh
  function submit() {
    if (paste) { sendAfterPaste = true; return }
    const text = input.plainText
    if (!text.trim() && !paths.length) return
    const command = text.trim().match(/^\/(add|kick|help)(?:\s+([\s\S]*))?$/)
    if (command) {
      const [, action, arg] = command
      if (action === "help") append({ text: help })
      else if (arg) send(action, arg.trim())
      else { append({ text: "usage: /" + action + (action === "add" ? " <kind|name>" : " <name>") }); return }
    } else {
      send("send", text.replace(/^\/\/(?=(add|kick|help)(\s|$))/, "/"), paths)
      paths = []
    }
    if (text && sent.at(-1) !== text) sent.push(text)
    recall = sent.length
    draft = ""
    input.clear()
    refresh()
  }
  input.onSubmit = submit

  async function pasteClipboard() {
    if (paste || !directory) return
    const request = paste = new AbortController()
    refresh()
    try {
      const result = await clipboard.read({ preferredTypes: ["image/png", "image/jpeg", "image/gif", "image/webp", "text/plain"], signal: request.signal })
      if (result.status !== "read") {
        if (result.status === "failed") throw result.error
        return
      }
      const { mimeType, bytes } = result.representation
      if (mimeType.startsWith("image/")) {
        const path = join(directory, "clipboard-" + crypto.randomUUID() + "." + mimeType.slice(6))
        await writeFile(path, bytes, { mode: 0o600, flag: "wx" })
        if (!request.signal.aborted) paths.push(path)
      } else if (!request.signal.aborted) input.insertText(new TextDecoder().decode(bytes))
    } catch (e) {
      if (!r.isDestroyed && !request.signal.aborted) { append({ text: String(e) }); sendAfterPaste = false }
    } finally {
      if (paste === request && !r.isDestroyed) {
        paste = undefined
        if (sendAfterPaste) { sendAfterPaste = false; submit() }
        refresh()
      }
    }
  }

  let graphics = Boolean(r.capabilities?.kitty_graphics || r.capabilities?.sixel)
  r.on("capabilities", caps => {
    const available = Boolean(caps.kitty_graphics || caps.sixel)
    if (available === graphics) return
    graphics = available
    for (const view of log.getChildren()) {
      if (!(view instanceof MessageView)) continue
      view.destroyRecursively()
      append(view.message)
    }
  })
  r.on("selection", (selection: Selection) => {
    if (selection.behavior === "cell" && selection.anchor.x === selection.focus.x && selection.anchor.y === selection.focus.y) return
    // A selected widget supplies its clipboard text as a unit. A two-row
    // image can contribute six lines of TeX before the next widget starts.
    const chunks = selection.selectedRenderables.filter(widget => !widget.isDestroyed)
      .sort((a, b) => a.y - b.y || a.x - b.x)
    let text = "", previousRow: number | undefined
    for (const widget of chunks) {
      const part = widget.getSelectedText()
      if (!part) continue
      if (previousRow !== undefined && widget.y !== previousRow) text += "\n"
      text += part
      previousRow = widget.y
    }
    if (text) void clipboard.writeText(text, { destination: "terminal-only" })
  })
  r.keyInput.on("keypress", key => {
    if (key.name === "pageup" || key.name === "pagedown") log.scrollBy(key.name === "pageup" ? -1 : 1, "viewport")
    else if (key.name === "f2") {
      source = !source
      for (const view of log.getChildren()) {
        if (view instanceof MessageView) view.showSource(source)
      }
    } else if (key.ctrl && key.name === "v") void pasteClipboard()
    else if (key.ctrl && (key.name === "c" || key.name === "d")) {
      if (!input.plainText && !paths.length && !paste) r.destroy()
      else if (key.name === "c") {
        paste?.abort(); paste = undefined; sendAfterPaste = false
        input.clear(); paths = []; recall = sent.length; draft = ""
      }
    } else if (key.name === "tab") {
      const [choice] = matches()
      if (!choice) return
      input.insertText(choice.suffix)
    } else if (key.name === "up" && !key.shift && input.visualCursor.visualRow + input.scrollY === 0 && recall > 0) {
      if (recall === sent.length) draft = input.plainText
      input.setText(sent[--recall]); input.gotoBufferEnd()
    } else if (key.name === "down" && !key.shift && input.visualCursor.visualRow + input.scrollY === input.virtualLineCount - 1 && recall < sent.length) {
      input.setText(++recall === sent.length ? draft : sent[recall]); input.gotoBufferEnd()
    } else { sendAfterPaste = false; return }
    key.preventDefault()
    if (!r.isDestroyed) refresh()
  })
  refresh()
  return (event: RoomEvent) => {
    if (r.isDestroyed) return
    if (event.type === "ready") directory = event.directory
    else if (event.type === "message") append(event)
    else { members = event.members ?? []; addable = event.addable ?? []; refresh() }
  }
}

if (import.meta.main) {
  const room = spawn(process.argv[2], ["room"], { stdio: ["pipe", "pipe", "inherit"] })
  const host = createHostClipboard({ maxReadBytes: 24 << 20, maxImagePixels: 32_000_000 })
  const r = await createCliRenderer({ exitOnCtrlC: false, autoFocus: false, consoleMode: "disabled",
    onDestroy() { room.stdin.end(); void host.dispose() },
  })
  const clipboard = createClipboard({ host, terminal: createRendererClipboardAdapter(r) })
  const receive = chatView(r, clipboard, (action, text, paths) => {
    room.stdin.write(JSON.stringify({ action, text, paths }) + "\n")
  })
  const lines = createInterface({ input: room.stdout })
  lines.on("line", line => receive(JSON.parse(line)))
  room.on("close", code => { process.exitCode = code ?? 1; r.destroy() })
}
