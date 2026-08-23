package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// version is overridable at build time with -ldflags "-X main.version=...".
var version = "1.0.0"

const usage = `pasteclaude — convert terminal box-drawing tables to Markdown (and back)

Claude and many CLIs print tables with Unicode box-drawing characters
(┌──┬──┐ … │ … │). pasteclaude turns those — plus ASCII +--+--+ grid tables
and tab-separated rows (a copy from a spreadsheet or rendered table) — into
clean GitHub-flavored Markdown you can paste anywhere. With --to-box it goes
the other way, rendering a Markdown table as a pretty box table.

USAGE:
  pasteclaude [flags]

  With no flags, the I/O and format are automatic:
    • piped input (stdin)      → reads stdin, writes Markdown to stdout
    • interactive terminal     → reads the clipboard, converts, and copies
                                 back rich text (a real table for Slack/Gmail),
                                 printing a preview for review
  Output to the clipboard defaults to rich text; output to stdout/a file
  defaults to Markdown. Use --rich or --md to force either way.

INPUT:
  -i, --input FILE     read from FILE instead of stdin/clipboard
  -p, --paste          read from the clipboard
      --stdin          force reading from stdin
  -s, --styles         read rich text (RTF) and keep Claude's emphasis:
                       bold becomes **bold**, italic becomes *italic*, and
                       syntax-colored code/identifiers become inline code
                       spans. On by default for the clipboard (use iTerm
                       "Copy with styles"); macOS only.
      --no-styles      ignore RTF; treat the clipboard as plain text

OUTPUT:
  -o, --output FILE    write to FILE
  -c, --copy           copy the result to the clipboard
      --stdout         force writing to stdout

CONVERSION:
      --align MODE     column alignment: auto|left|right|center (default auto)
                       auto right-aligns numeric columns, left-aligns the rest
      --to-box         reverse: render a Markdown table as a box-drawing table
      --style NAME     box style for --to-box: single|rounded|heavy|double|ascii
                       (default rounded)
  -r, --rich           force rich text (HTML). Pasting into Slack, Gmail, or
                       a doc yields a real rendered table. To the clipboard it
                       sets the HTML flavor (with a tab-separated plain-text
                       fallback); to stdout/a file it writes HTML source.
                       This is the default when the destination is the clipboard.
      --md, --plain    force Markdown output even to the clipboard
      --only-tables    drop surrounding prose; output only converted tables
      --no-merge       keep wrapped-cell continuation lines as separate rows
                       (by default a line whose first column is empty is
                       merged into the row above)

MISC:
  -v, --version        print version and exit
  -h, --help           show this help

EXAMPLES:
  claude -p "summarize as a table" | pasteclaude          # pipe → Markdown
  pasteclaude                                             # clipboard round-trip
  pasteclaude -i report.txt -o report.md
  pasteclaude --to-box --style double < table.md
  pasteclaude --rich                                      # paste a table into Slack
`

type config struct {
	inputPath  string
	outputPath string
	paste      bool
	copy       bool
	forceStdin bool
	forceOut   bool
	align      string
	toBox      bool
	style      string
	onlyTables bool
	noMerge    bool
	styles     bool
	noStyles   bool
	rich       bool
	plainMd    bool
	showVer    bool
	showHelp   bool
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(argv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pasteclaude", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }

	var c config
	strFlag := func(p *string, def string, names ...string) {
		for _, n := range names {
			fs.StringVar(p, n, def, "")
		}
	}
	boolFlag := func(p *bool, names ...string) {
		for _, n := range names {
			fs.BoolVar(p, n, false, "")
		}
	}

	strFlag(&c.inputPath, "", "input", "i")
	strFlag(&c.outputPath, "", "output", "o")
	strFlag(&c.align, "auto", "align")
	strFlag(&c.style, "rounded", "style")
	boolFlag(&c.paste, "paste", "p")
	boolFlag(&c.copy, "copy", "c")
	boolFlag(&c.forceStdin, "stdin")
	boolFlag(&c.forceOut, "stdout")
	boolFlag(&c.toBox, "to-box")
	boolFlag(&c.onlyTables, "only-tables")
	boolFlag(&c.noMerge, "no-merge")
	boolFlag(&c.styles, "styles", "s")
	boolFlag(&c.noStyles, "no-styles")
	boolFlag(&c.rich, "rich", "r")
	boolFlag(&c.rich, "html", "slack")
	boolFlag(&c.plainMd, "md", "plain")
	boolFlag(&c.showVer, "version", "v")
	boolFlag(&c.showHelp, "help", "h")

	if err := fs.Parse(argv); err != nil {
		return 2
	}
	if c.showHelp {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if c.showVer {
		fmt.Fprintf(stdout, "pasteclaude %s\n", version)
		return 0
	}

	alignMode, err := parseAlign(c.align)
	if err != nil {
		fmt.Fprintf(stderr, "pasteclaude: %v\n", err)
		return 2
	}
	if c.toBox {
		if _, ok := boxStyles[c.style]; !ok {
			fmt.Fprintf(stderr, "pasteclaude: unknown style %q (want %s)\n", c.style, strings.Join(StyleNames, "|"))
			return 2
		}
	}

	src := resolveSource(&c, stdin)
	// Styled (RTF) reading is the default for the clipboard — that is where
	// iTerm's "Copy with styles" puts bold/code runs we can recover. It can be
	// forced elsewhere with --styles or disabled with --no-styles.
	wantStyles := !c.noStyles && (c.styles || src == targetClipboard)
	input, err := readInput(src, c.inputPath, wantStyles, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "pasteclaude: %v\n", err)
		return 1
	}

	opts := Options{Align: alignMode, Passthrough: !c.onlyTables, NoMerge: c.noMerge}
	dst := resolveSink(&c, src)

	// --to-box renders Markdown back to a box table and is never rich.
	if c.toBox {
		result := ToBox(input, c.style, opts)
		if err := writeOutput(dst, c.outputPath, result, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "pasteclaude: %v\n", err)
			return 1
		}
		return 0
	}

	// Default to rich text when writing to the clipboard (the Slack use case);
	// fall back to Markdown for stdout/files. --rich and --md/--plain override.
	useRich := c.rich || (!c.plainMd && dst == targetClipboard)

	result := Convert(input, opts)
	var werr error
	if useRich {
		werr = writeRich(dst, c.outputPath, result, stdout, stderr)
	} else {
		werr = writeOutput(dst, c.outputPath, result, stdout, stderr)
	}
	if werr != nil {
		fmt.Fprintf(stderr, "pasteclaude: %v\n", werr)
		return 1
	}
	return 0
}

// writeRich emits the result as HTML: to the clipboard it sets the rich-text
// flavor (with a Markdown plain-text fallback); to stdout/a file it writes the
// HTML source.
func writeRich(dst ioTarget, path, markdown string, stdout, stderr io.Writer) error {
	switch dst {
	case targetFile:
		return os.WriteFile(path, []byte(MarkdownToHTML(markdown)+"\n"), 0o644)
	case targetClipboard:
		// Slack rejects HTML pastes that mix a table with other block content,
		// so the HTML flavor carries only the table(s); surrounding text stays
		// in the plain-text fallback below.
		html, textDropped := MarkdownToTableHTML(markdown)
		// The plain-text fallback is tab-separated values, NOT Markdown — so a
		// target that ignores the rich flavors never shows raw "| … |" syntax.
		if err := writeClipboardHTML(html, MarkdownToText(markdown)); err != nil {
			return fmt.Errorf("rich clipboard copy failed: %w", err)
		}
		if textDropped {
			fmt.Fprintln(stderr, "✓ converted and copied as rich text (paste into Slack)")
			fmt.Fprintln(stderr, "  note: text around the table is omitted from the rich flavor (Slack can't paste table+text together); plain-text targets still get it")
		} else {
			fmt.Fprintln(stderr, "✓ converted and copied as rich text (paste into Slack)")
		}
		return nil
	default:
		fmt.Fprintln(stdout, MarkdownToHTML(markdown))
		return nil
	}
}

func parseAlign(s string) (AlignMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return AlignAuto, nil
	case "left":
		return AlignAllLeft, nil
	case "right":
		return AlignAllRight, nil
	case "center", "centre":
		return AlignAllCenter, nil
	default:
		return AlignAuto, fmt.Errorf("invalid --align %q (want auto|left|right|center)", s)
	}
}

// ioTarget is where input comes from / output goes to.
type ioTarget int

const (
	targetStdin ioTarget = iota
	targetStdout
	targetFile
	targetClipboard
)

// resolveSource decides where input is read from, honoring explicit flags and
// otherwise falling back to: stdin when piped, clipboard when interactive.
func resolveSource(c *config, stdin io.Reader) ioTarget {
	switch {
	case c.inputPath != "":
		return targetFile
	case c.paste:
		return targetClipboard
	case c.forceStdin:
		return targetStdin
	case isPiped(stdin):
		return targetStdin
	case clipboardAvailable():
		return targetClipboard
	default:
		return targetStdin
	}
}

// resolveSink decides where output goes. With no explicit flag, a clipboard
// read round-trips back to the clipboard; everything else goes to stdout.
func resolveSink(c *config, src ioTarget) ioTarget {
	switch {
	case c.outputPath != "":
		return targetFile
	case c.copy:
		return targetClipboard
	case c.forceOut:
		return targetStdout
	case src == targetClipboard && clipboardAvailable():
		return targetClipboard
	default:
		return targetStdout
	}
}

func readInput(src ioTarget, path string, styles bool, stdin io.Reader) (string, error) {
	switch src {
	case targetFile:
		b, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		text := string(b)
		if styles || strings.HasSuffix(strings.ToLower(path), ".rtf") {
			if looksLikeRTF(text) {
				return RTFToMarkdownText(text), nil
			}
		}
		return text, nil
	case targetClipboard:
		return readClipboardStyled(styles)
	default:
		b, err := io.ReadAll(stdin)
		if err != nil {
			return "", err
		}
		text := string(b)
		if styles && looksLikeRTF(text) {
			return RTFToMarkdownText(text), nil
		}
		return text, nil
	}
}

func writeOutput(dst ioTarget, path, result string, stdout, stderr io.Writer) error {
	switch dst {
	case targetFile:
		return os.WriteFile(path, []byte(result+"\n"), 0o644)
	case targetClipboard:
		if err := writeClipboard(result); err != nil {
			return err
		}
		// Echo a copy for review and a status note on stderr so stdout stays clean.
		fmt.Fprintln(stdout, result)
		fmt.Fprintln(stderr, "✓ converted and copied to clipboard")
		return nil
	default:
		fmt.Fprintln(stdout, result)
		return nil
	}
}

func isPiped(stdin io.Reader) bool {
	f, ok := stdin.(*os.File)
	if !ok {
		return true // non-file readers (tests) behave like a pipe
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice == 0
}
