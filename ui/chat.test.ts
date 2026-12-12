import { expect, test } from "bun:test"
import { createTestRenderer } from "@opentui/core/testing"
import type { ClipboardService } from "@opentui/core"
import { chatView } from "./chat"

test("read a result, copy the equation, and keep editing while the room scrolls", async () => {
  const screen = await createTestRenderer({ width: 60, height: 16, kittyKeyboard: true, autoFocus: false })
  try {
    let copied = "", sent = ""
    const clipboard: Pick<ClipboardService, "writeText" | "read"> = {
      async writeText(text) {
        copied = text
        return { host: { status: "not-attempted" }, terminal: { status: "attempted", capability: "supported" } }
      },
      async read() { return { status: "empty" } },
    }
    const receive = chatView(screen.renderer, clipboard, (_, text) => { sent = text })
    const post = (text: string) => receive({ type: "message", author: "fen", time: "12:00", text })
    post("Compare $Q_K$ here.\n  Keep indent.\n\nSame cases\nRun | Hit\nv1 | 0.5\nlonger | 0.7")
    await screen.flush()
    const frame = screen.captureCharFrame().split("\n")
    expect(frame.some(s => s.startsWith("  Keep indent."))).toBe(true)
    expect(frame.find(s => s.includes("Hit"))!.indexOf("Hit")).toBe(frame.find(s => s.includes("0.5"))!.indexOf("0.5"))
    const y = frame.findIndex(s => s.startsWith("Compare"))
    await screen.mockMouse.drag(0, y, 18, y)
    expect(copied).toBe("Compare $Q_K$ here.")
    // The equation takes fewer screen rows than its source. Copying through
    // the following code must keep both blocks in reading order.
    Object.assign(screen.renderer.capabilities!, { kitty_graphics: true })
    screen.resize(60, 24)
    const equation = ["$$", "\\begin{aligned}", "a &= 1 " + "\\\\", "b &= 2", "\\end{aligned}", "$$"].join("\n")
    const original = "Start here.\n\n" + equation + "\n\n```python\ndef mean(xs):\n    return sum(xs) / len(xs)\n```"
    // The renderer can go idle while the typesetter module loads.
    screen.renderer.requestLive()
    post(original)
    await screen.waitForFrame(frame => frame.includes("def mean(xs)") && !frame.includes("begin{aligned}"))
    screen.renderer.dropLive()
    await screen.waitForVisualIdle()
    const rows = screen.captureCharFrame().split("\n")
    await screen.mockMouse.drag(0, rows.findIndex(s => s.startsWith("Start here.")),
      27, rows.findIndex(s => s.includes("return sum(xs)")))
    expect(copied).toBe("Start here.\n" + equation + "\ndef mean(xs):\n    return sum(xs) / len(xs)")

    screen.mockInput.pressKey("F2")
    await screen.flush()
    const source = screen.captureCharFrame().split("\n")
    await screen.mockMouse.drag(0, source.findIndex(line => line.startsWith("Start here.")),
      2, source.findIndex(line => line.trim() === "```"))
    expect(copied).toBe(original)
    screen.mockInput.pressKey("F2")

    await screen.mockInput.pasteBracketedText("first\nsecond")
    for (let i = 0; i < 24; i++) post("update " + i)
    screen.resize(36, 12)
    await screen.flush()
    await screen.mockMouse.scroll(5, 4, "up")
    await screen.flush()
    const before = screen.captureCharFrame().split("\n").slice(0, 5)
    post("latest")
    await screen.flush()
    expect(screen.captureCharFrame().split("\n").slice(0, 5)).toEqual(before)
    screen.mockInput.pressArrow("up")
    screen.mockInput.pressKey("HOME")
    await screen.mockInput.pasteBracketedText("edit ")
    screen.mockInput.pressEnter()
    await screen.flush()
    expect(sent).toBe("edit first\nsecond")
  } finally { await screen.dispose() }
})
