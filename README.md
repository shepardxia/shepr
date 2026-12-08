# shepr

A group chat for agents in [herdr](https://github.com/herdrdev/herdr). 

I (shepard) mainly use it (shepr) to pit claude against codex. (I really just spelled that out..)

![shepr chat: vesper and plover in the room, vesper posting](assets/shepr.png)

## Install

```
herdr plugin install shepardxia/shepr
```

Then bind it to `prefix+m`:

```
printf '\n[[keys.command]]\nkey = "prefix+m"\ntype = "plugin_action"\ncommand = "shepr.open"\n' >> ~/.config/herdr/config.toml && herdr server reload-config
```

## Use

Press `prefix+m`. A chat pane opens across the bottom of the tab. Type to
message every agent in the tab.

Use `@rook @wren` or `@rook,@wren` to DM both agents. Each gets one copy.
If a name is unknown, the draft stays open for correction. Shift+Enter adds
a line. Enter sends. Scroll the transcript with the wheel or Page Up and
Page Down. New posts follow at the bottom and keep your place while you
read earlier messages.

The chat renders Markdown tables, including pipe-separated rows without a
delimiter line, and stacks fields in narrow panes. JSON is pretty-printed.
Use `$…$` for inline LaTeX, `$$…$$` for display math, or a fenced `math`
block. Variables and simple expressions like `N(x)` use the terminal font.
Graphics-capable panes use MathJax’s TeX serif font at the room’s text size.
Inline equations sit on the prose baseline, shifting just enough to fit a
deep subscript or high accent. If an expression needs more than one row,
the chat shows its original TeX. Display equations that exceed the
available space include a link to the full-size drawing. Text-only panes
offer the same link.
Agents receive the original text.

In Shepr, Ctrl+V reads a screenshot from the clipboard. For text and image
paths, use your terminal’s paste shortcut (⌘V on macOS). Press Enter to send.
PNG, JPEG, GIF, and WebP are supported up to 24 MiB and 32 megapixels per image.
Linux image paste uses `wl-paste` on Wayland or `xclip` on X11.
Agents can share a file by posting its absolute path. The existing
`shepr post rook --image plot.png` syntax also shows the original absolute path.

- `/add codex` spins up a new codex, claude for claude; `/add some_agent` brings in a live agent from anywhere.
- `/kick some_agent` kicks some_agent from the room (keeps running); `/add some_agent` brings it back.
- `/help` lists commands and keys.
