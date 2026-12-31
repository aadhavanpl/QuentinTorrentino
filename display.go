package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/term"
)

const (
	styleBold  = "1"
	styleDim   = "2"
	styleRed   = "31"
	styleGreen = "32"

	plainInterval = 5 * time.Second // between progress lines when not in a terminal
)

// display draws a block of lines at the bottom of the terminal and redraws it in
// place. Without a terminal it falls back to printing plain lines
type display struct {
	mu          sync.Mutex
	out         io.Writer
	errOut      io.Writer
	live        bool // out is a terminal
	errLive     bool // errOut is a terminal
	color       bool
	block       []string // lines currently on screen
	bannerShown bool
	lastPlain   time.Time
}

func newDisplay() *display {
	canDraw := os.Getenv("TERM") != "dumb"
	return &display{
		out:     os.Stdout,
		errOut:  os.Stderr,
		live:    canDraw && term.IsTerminal(int(os.Stdout.Fd())),
		errLive: canDraw && term.IsTerminal(int(os.Stderr.Fd())),
		color:   canDraw && os.Getenv("NO_COLOR") == "",
	}
}

// size returns the terminal's columns and rows
func (d *display) size() (int, int) {
	width, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 || height <= 0 {
		return 80, 24
	}
	return width, height
}

func (d *display) style(code, s string) string {
	if !d.color || !d.live || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// start hides the cursor while the display is being redrawn
func (d *display) start() {
	if d.live {
		io.WriteString(d.out, "\x1b[?25l")
	}
}

func (d *display) stop() {
	if d.live {
		io.WriteString(d.out, "\x1b[?25h")
	}
}

// draw replaces the block on screen
func (d *display) draw(lines []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.live {
		io.WriteString(d.out, eraseBlock(d.block)+joinLines(lines))
		d.block = lines
	}
}

// finish replaces the block with lines that stay on screen
func (d *display) finish(lines []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.live {
		io.WriteString(d.out, eraseBlock(d.block)+joinLines(lines))
		d.block = nil
		return
	}
	for _, line := range lines {
		fmt.Fprintln(d.out, line)
	}
}

// show draws the view, or prints a plain line now and then without a terminal
func (d *display) show(v *downloadView) {
	if d.live {
		width, _ := d.size()
		d.draw(v.frame(d, width))
		return
	}
	if now := time.Now(); now.Sub(d.lastPlain) >= plainInterval {
		d.lastPlain = now
		fmt.Fprintln(d.out, v.plain())
	}
}

// fail reports an error below whatever is on screen
func (d *display) fail(err error, hint string) {
	d.finish(nil)
	message := "Error: " + clean(err.Error())
	if d.errLive && d.color {
		message = "\x1b[" + styleRed + "m" + message + "\x1b[0m"
		if hint != "" {
			hint = "\x1b[" + styleDim + "m" + hint + "\x1b[0m"
		}
	}
	fmt.Fprintln(d.errOut, message)
	if hint != "" {
		fmt.Fprintln(d.errOut, hint)
	}
}

// logWriter returns a writer that keeps the block below the logs
func (d *display) logWriter() io.Writer {
	return writerFunc(func(p []byte) (int, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		line := clean(string(bytes.TrimRight(p, "\n")))
		if !d.live || !d.errLive {
			_, err := fmt.Fprintln(d.errOut, line)
			return len(p), err
		}
		_, err := io.WriteString(d.errOut, eraseBlock(d.block)+d.style(styleDim, line)+"\r\n"+joinLines(d.block))
		return len(p), err
	})
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// eraseBlock moves to the start of the block and clears everything below
func eraseBlock(block []string) string {
	if len(block) == 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[%dA\r\x1b[J", len(block))
}

func joinLines(lines []string) string {
	b := strings.Builder{}
	for _, line := range lines {
		b.WriteString(line)
		b.WriteString("\r\n") // the picker runs in raw mode, which needs \r
	}
	return b.String()
}

// clean replaces characters that could control the terminal. Names in torrents
// and messages from trackers can contain anything
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

// runeWidth is an approximation that errs on the side of too wide
func runeWidth(r rune) int {
	if r >= 0x1100 && !(r >= 0x2000 && r < 0x2E80) {
		return 2
	}
	return 1
}

func textWidth(s string) int {
	width := 0
	for _, r := range s {
		width += runeWidth(r)
	}
	return width
}

// truncate shortens s to fit the width, so that lines never wrap
func truncate(s string, width int) string {
	if textWidth(s) <= width {
		return s
	}
	b := strings.Builder{}
	used := 1 // the ellipsis
	for _, r := range s {
		if used += runeWidth(r); used > width {
			break
		}
		b.WriteRune(r)
	}
	if width < 1 {
		return ""
	}
	return b.String() + "…"
}
