# Untie layout fixes

This is the renderer from [Untie v0.5.1](https://github.com/caelyreth/untie/tree/v0.5.1).
Its public font, IR, display and encoding packages still come from the Go
module. The renderer and its private Go packages live here so ordinary
`go build` and `go install` include the fixes.

- `internal/layout/aligned.go` carries each column's right edge forward as
  the next column's left edge. Upstream shadows the accumulated position
  inside the loop, which overlaps columns three and later.
- `internal/tex/environments.go` inserts one em between alignment pairs in
  `align`, `align*` and `aligned`. The `alignat` family uses authored spacing.

The other Go sources match the runtime sources at the tag, with their
private import paths rooted here. The licenses and notices are from that release.
When upgrading, run the chat tests for aligned grammars and successive
alignment pairs against the upstream renderer before retiring this copy.
