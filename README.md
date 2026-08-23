# pasteclaude

Convert the Unicode box-drawing tables that Claude (and many CLIs) print to the
terminal into clean **GitHub-flavored Markdown** you can paste into a PR, an
issue, a doc, or a wiki — and back again.

```
┌─────────────────────────┬───────┬───────┐          | Outcome | Count | Share |
│         Outcome         │ Count │ Share │   ──▶     | :--- | ---: | ---: |
├─────────────────────────┼───────┼───────┤          | ✅ Confirmed | 273 | 79.1% |
│ ✅ Confirmed completed  │ 273   │ 79.1% │          | 🔴 Fatal | 58 | 16.8% |
│ 🔴 Fatal                │ 58    │ 16.8% │
└─────────────────────────┴───────┴───────┘
```

## Why

When Claude renders a table in the terminal it uses box-drawing characters
(`┌─┬─┐ │ … │`). Copy that into GitHub and it shows up as a useless monospace
blob. `pasteclaude` rewrites it into a real Markdown table in one step.

## Install

```sh
go build -o pasteclaude .
# optionally: install onto your PATH
go install .
```

Requires Go 1.25+. No third-party dependencies.

## Usage

```sh
pasteclaude [flags]
```

With **no flags**, I/O is automatic:

| Situation | Reads from | Writes to | Format |
| :--- | :--- | :--- | :--- |
| Piped input (`… \| pasteclaude`) | stdin | stdout | Markdown |
| Interactive terminal | clipboard | clipboard (+ preview) | rich text (Slack-ready) |

Output to the clipboard defaults to **rich text** (a real table when pasted into
Slack/Gmail); output to stdout or a file defaults to **Markdown**. Force either
direction with `--rich` or `--md`.

So the everyday flow is: select a table in your terminal, copy it, run
`pasteclaude`, and paste the Markdown wherever you like.

```sh
claude -p "summarize the run outcomes as a table" | pasteclaude   # pipe → Markdown
pasteclaude                                                       # clipboard round-trip
pasteclaude -i report.txt -o report.md                            # files
pasteclaude --to-box --style double < table.md                    # Markdown → pretty box
pasteclaude --rich                                                # → rich text for Slack
```

### Flags

| Flag | Meaning |
| :--- | :--- |
| `-i, --input FILE` | Read from `FILE` instead of stdin/clipboard |
| `-o, --output FILE` | Write to `FILE` |
| `-p, --paste` | Read from the clipboard |
| `-c, --copy` | Copy the result to the clipboard |
| `--stdin` / `--stdout` | Force stdin / stdout |
| `--align MODE` | `auto` (default), `left`, `right`, `center` |
| `--to-box` | Reverse: render a Markdown table as a box-drawing table |
| `--style NAME` | Box style for `--to-box`: `single`, `rounded`, `heavy`, `double`, `ascii` |
| `-r, --rich` | Force rich text (HTML) — paste a real table into Slack/Gmail (default to clipboard) |
| `--md, --plain` | Force Markdown output even to the clipboard |
| `--only-tables` | Drop surrounding prose; emit only converted tables |
| `-s, --styles` | Read rich text (RTF) and keep emphasis (see below) |
| `--no-styles` | Treat the clipboard as plain text |
| `-v, --version` / `-h, --help` | Version / help |

## What it handles

- **Unicode box-drawing tables** — single, rounded, heavy, and double styles.
- **ASCII grid tables** — `+---+---+` output from `psql`, `mysql`, etc.
- **Tab-separated rows** — a copy from a spreadsheet, Slack, or any rendered
  rich-text table. Two or more consecutive lines with the same tab count are
  treated as a table (first line is the header); anything else — prose or code
  that merely contains tabs — passes through untouched.
- **Mixed documents** — only the table blocks are converted; surrounding prose,
  code, and multiple tables are preserved in place.
- **Existing Markdown tables** — passed through untouched (not double-converted).
- **Auto alignment** — numeric columns (counts, `%`, `$`) are right-aligned,
  everything else left. Override with `--align`.
- **Wide glyphs** — emoji and CJK widths are accounted for when redrawing boxes.
- **Pipes in cells** — a literal `|` inside a box-table cell is escaped.

## Pasting tables into Slack (rich text)

Slack, Gmail, Notion, and most editors don't render a pasted Markdown table —
they show the raw `| … |` text. They *do* read the **HTML** flavor of the
clipboard on paste and render it as a real table. (This is the same trick
[markdowntorichtext.com](https://markdowntorichtext.com/) uses.)

`--rich` does exactly that:

```sh
# copy a box table from your terminal, then:
pasteclaude --rich           # reads clipboard, writes rich HTML back to it
# now ⌘V into Slack — you get a rendered table
```

- To the **clipboard**, it sets the `public.html` flavor (plus a Markdown
  plain-text fallback for plain targets).
- To **stdout or a file**, it writes the HTML source (`pasteclaude --rich --stdout`).

The clipboard HTML flavor carries **only the table(s)**: Slack's paste handler
rejects HTML that mixes a `<table>` with other block content (a header line
above the table would make the paste fail outright). Text around the table is
not lost — it stays in the plain-text fallback flavor, in Markdown output, and
in HTML written to stdout/a file. pasteclaude prints a note when it omits text
from the rich flavor.

Bold, italic, and inline code inside cells are carried through to
`<strong>`/`<em>`/`<code>`, and numeric columns keep their right alignment.

Clipboard HTML is set via `osascript`/AppKit on macOS, and via
`wl-copy`/`xclip` (`text/html` target) on Linux.

## Keeping bold and code (iTerm "Copy with styles")

A terminal draws everything in one monospace font, so plain text alone can't
tell you what Claude rendered as **bold** or as `code`. But iTerm2's
**Copy with styles** puts *rich text (RTF)* on the clipboard, and that carries
the styling:

- **bold** ANSI runs → `**bold**`
- *italic* runs → `*italic*`
- syntax-colored code/identifiers → `` `code` ``

This is **on by default** when reading the clipboard on macOS. Enable
"Copy with styles" in iTerm (Preferences → General, or the Edit menu) and copy
your table; `pasteclaude` recovers the emphasis automatically. Use `-s/--styles`
to force RTF handling on a file or pipe, or `--no-styles` to disable it.

> **Caveat.** Bold and italic are recovered reliably. "Code" detection relies on
> syntax *color*, which is theme-dependent, so it is best-effort: a brightly
> colored non-code token may also become an inline code span. Plain-text copying
> (without styles) always works for the table structure itself.

## Development

```sh
go test ./...      # unit tests
go vet ./...
```

Source layout:

| File | Responsibility |
| :--- | :--- |
| `main.go` | CLI flags, smart I/O routing |
| `convert.go` | box / ASCII-grid / TSV → Markdown |
| `render.go` | Markdown → box-drawing (`--to-box`) |
| `html.go` | Markdown → HTML for the rich-text clipboard (`--rich`) |
| `rtf.go` | RTF → Markdown text (bold/italic/code recovery) |
| `clipboard.go` | Cross-platform clipboard, incl. rich `public.html` flavor |
| `width.go` | Display-width measurement for alignment |
