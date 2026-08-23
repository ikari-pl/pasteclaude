package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// errNoClipboard is returned when no usable clipboard tool is found.
var errNoClipboard = errors.New("no clipboard tool found")

// clipboardAvailable reports whether reading/writing the clipboard is possible
// on this machine.
func clipboardAvailable() bool {
	_, _, err := clipboardReadCmd()
	if err != nil {
		return false
	}
	_, _, err = clipboardWriteCmd()
	return err == nil
}

// readClipboard returns the current clipboard contents as plain text.
//
// On macOS it prefers RTF when present (e.g. iTerm "Copy with styles") only as
// a hook for future rich-text handling, but currently always returns the
// plain-text flavor, which is what carries the box-drawing tables.
func readClipboard() (string, error) {
	name, args, err := clipboardReadCmd()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

// writeClipboard puts text onto the system clipboard.
func writeClipboard(text string) error {
	name, args, err := clipboardWriteCmd()
	if err != nil {
		return err
	}
	cmd := exec.Command(name, args...)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// readClipboardStyled reads the clipboard, preferring rich text (RTF) when
// styles are requested so bold/code formatting can be recovered. It falls back
// to plain text when no RTF flavor is present or the platform can't provide it.
func readClipboardStyled(styles bool) (string, error) {
	if !styles {
		return readClipboard()
	}
	if runtime.GOOS == "darwin" {
		if s := darwinReadRTF(); looksLikeRTF(s) {
			return RTFToMarkdownText(s), nil
		}
	}
	// No rich flavor available — use plain text (already carries box tables).
	return readClipboard()
}

// darwinReadRTF returns the pasteboard's public.rtf flavor, or "" when absent.
//
// It reads NSPasteboard directly via JXA rather than `pbpaste -Prefer rtf`:
// on recent macOS pbpaste returns the plain-text flavor even when public.rtf
// is on the pasteboard, silently dropping the styles.
func darwinReadRTF() string {
	script := `ObjC.import("AppKit");
var d = $.NSPasteboard.generalPasteboard.dataForType("public.rtf");
if (d && !d.isNil()) $.NSFileHandle.fileHandleWithStandardOutput.writeData(d);`
	cmd := exec.Command("osascript", "-l", "JavaScript", "-e", script)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return out.String()
}

// osaSetRich populates the macOS clipboard with every rich flavor a browser
// would: HTML (both the modern public.html and the legacy "Apple HTML
// pasteboard type" that Chromium/Electron apps such as Slack read), RTF (which
// many apps prefer for tables), and a plain-text fallback. Each is read from a
// temp file to avoid shell-escaping problems. An empty file path is skipped.
const osaSetRich = `use framework "Foundation"
use framework "AppKit"
on run argv
	set htmlPath to item 1 of argv
	set rtfPath to item 2 of argv
	set plainPath to item 3 of argv
	set enc to current application's NSUTF8StringEncoding
	set pb to current application's NSPasteboard's generalPasteboard()
	pb's clearContents()
	if rtfPath is not "" then
		set rtfStr to (current application's NSString's stringWithContentsOfFile:rtfPath encoding:enc |error|:(missing value))
		if rtfStr is not missing value then
			pb's setString:rtfStr forType:"public.rtf"
			pb's setString:rtfStr forType:"NeXT RTF pasteboard type"
		end if
	end if
	set htmlStr to (current application's NSString's stringWithContentsOfFile:htmlPath encoding:enc |error|:(missing value))
	pb's setString:htmlStr forType:"public.html"
	pb's setString:htmlStr forType:"Apple HTML pasteboard type"
	set plainStr to (current application's NSString's stringWithContentsOfFile:plainPath encoding:enc |error|:(missing value))
	pb's setString:plainStr forType:"public.utf8-plain-text"
	pb's setString:plainStr forType:"NSStringPboardType"
end run`

// writeClipboardHTML puts rich text on the clipboard — HTML and (on macOS) an
// RTF rendering plus a plain-text fallback — so pasting into Slack/Gmail/Notion
// yields a rendered table while plain targets still get readable text.
func writeClipboardHTML(html, plain string) error {
	switch runtime.GOOS {
	case "darwin":
		htmlFile, err := writeTemp("pasteclaude-*.html", html)
		if err != nil {
			return err
		}
		defer os.Remove(htmlFile)
		plainFile, err := writeTemp("pasteclaude-*.txt", plain)
		if err != nil {
			return err
		}
		defer os.Remove(plainFile)

		// Best-effort HTML→RTF via textutil; the RTF flavor is what some apps
		// (notably Slack) use to render pasted tables. Skip if unavailable.
		rtfFile := ""
		if rtf, err := htmlToRTF(html); err == nil {
			if f, err := writeTemp("pasteclaude-*.rtf", rtf); err == nil {
				rtfFile = f
				defer os.Remove(f)
			}
		}

		cmd := exec.Command("osascript", "-", htmlFile, rtfFile, plainFile)
		cmd.Stdin = strings.NewReader(osaSetRich)
		return cmd.Run()
	default:
		// Best effort on Linux: set the text/html target where supported.
		if path, err := exec.LookPath("wl-copy"); err == nil {
			cmd := exec.Command(path, "--type", "text/html")
			cmd.Stdin = strings.NewReader(html)
			return cmd.Run()
		}
		if path, err := exec.LookPath("xclip"); err == nil {
			cmd := exec.Command(path, "-selection", "clipboard", "-t", "text/html")
			cmd.Stdin = strings.NewReader(html)
			return cmd.Run()
		}
		return errNoClipboard
	}
}

// htmlToRTF converts an HTML fragment to RTF using macOS's textutil, which
// produces real RTF tables (\trowd/\cell/\row).
func htmlToRTF(html string) (string, error) {
	cmd := exec.Command("textutil", "-stdin", "-format", "html", "-convert", "rtf", "-stdout")
	cmd.Stdin = strings.NewReader(html)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

func writeTemp(pattern, content string) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), f.Close()
}

func clipboardReadCmd() (string, []string, error) {
	switch runtime.GOOS {
	case "darwin":
		return "pbpaste", nil, nil
	case "windows":
		return "powershell", []string{"-NoProfile", "-Command", "Get-Clipboard"}, nil
	default: // linux, *bsd
		if path, err := exec.LookPath("wl-paste"); err == nil {
			return path, []string{"--no-newline"}, nil
		}
		if path, err := exec.LookPath("xclip"); err == nil {
			return path, []string{"-selection", "clipboard", "-o"}, nil
		}
		if path, err := exec.LookPath("xsel"); err == nil {
			return path, []string{"--clipboard", "--output"}, nil
		}
		return "", nil, errNoClipboard
	}
}

func clipboardWriteCmd() (string, []string, error) {
	switch runtime.GOOS {
	case "darwin":
		return "pbcopy", nil, nil
	case "windows":
		return "clip", nil, nil
	default:
		if path, err := exec.LookPath("wl-copy"); err == nil {
			return path, nil, nil
		}
		if path, err := exec.LookPath("xclip"); err == nil {
			return path, []string{"-selection", "clipboard"}, nil
		}
		if path, err := exec.LookPath("xsel"); err == nil {
			return path, []string{"--clipboard", "--input"}, nil
		}
		return "", nil, errNoClipboard
	}
}
