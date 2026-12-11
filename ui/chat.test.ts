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
