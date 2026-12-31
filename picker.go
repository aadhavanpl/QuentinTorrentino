package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aadhavanpl/quentin-torrentino/torrent"
	"golang.org/x/term"
)

// choice is a torrent file the user can pick
type choice struct {
	path   string
	name   string
	folder string // empty if it's in the first folder we looked in
	size   int64
	files  int
	added  time.Time
}

// findTorrents lists the torrent files in each folder, newest first
func findTorrents(dirs []string) []choice {
	choices := []choice{}
	seen := map[string]bool{}
	for i, dir := range dirs {
		if abs, err := filepath.Abs(dir); err == nil {
			if seen[abs] {
				continue
			}
			seen[abs] = true
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			log.Printf("could not list %s: %v", dir, err)
			continue
		}

		found := []choice{}
		for _, entry := range entries {
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".torrent") {
				continue
			}
			c := choice{path: filepath.Join(dir, entry.Name()), name: clean(entry.Name())}
			info, err := os.Stat(c.path)
			if err != nil {
				continue
			}
			tf, err := torrent.ParseTorrentFile(c.path)
			if err != nil {
				log.Printf("skipping %s: %v", c.path, err)
				continue
			}
			c.added = info.ModTime()
			c.size = int64(tf.Length)
			c.files = max(len(tf.Files), 1)
			if i > 0 {
				c.folder = clean(shortenHome(dir))
			}
			found = append(found, c)
		}
		sort.SliceStable(found, func(a, b int) bool { return found[a].added.After(found[b].added) })
		choices = append(choices, found...)
	}
	return choices
}

func shortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

type key int

const (
	keyUp key = iota
	keyDown
	keyEnter
	keyQuit
)

// parseKeys turns the bytes read from the terminal into the keys we know
func parseKeys(input []byte) []key {
	keys := []key{}
	for s := string(input); s != ""; {
		size := 1
		switch {
		case strings.HasPrefix(s, "\x1b[A"), strings.HasPrefix(s, "\x1bOA"):
			keys, size = append(keys, keyUp), 3
		case strings.HasPrefix(s, "\x1b[B"), strings.HasPrefix(s, "\x1bOB"):
			keys, size = append(keys, keyDown), 3
		case s[0] == 'k':
			keys = append(keys, keyUp)
		case s[0] == 'j':
			keys = append(keys, keyDown)
		case s[0] == '\r', s[0] == '\n':
			keys = append(keys, keyEnter)
		case s[0] == 'q', s[0] == 3, s[0] == 4: // Ctrl+C, Ctrl+D
			keys = append(keys, keyQuit)
		}
		s = s[size:]
	}
	return keys
}

// pickerFrame returns the lines to draw, scrolling if they don't all fit
func pickerFrame(d *display, choices []choice, selected, width, height int) []string {
	nameWidth := 0
	for _, c := range choices {
		nameWidth = max(nameWidth, textWidth(c.name))
	}
	nameWidth = min(nameWidth, max(width-40, 10))

	rows := min(len(choices), max(height-len(bannerLines(d, width, height))-6, 1))
	first := min(max(selected-rows/2, 0), len(choices)-rows)

	lines := []string{truncate("Choose a torrent", width), ""}
	for i := first; i < first+rows; i++ {
		c := choices[i]
		name := truncate(c.name, nameWidth)
		name += strings.Repeat(" ", nameWidth-textWidth(name))
		row := strings.TrimRight(fmt.Sprintf("%s   %7s   %-9s  %s", name, formatBytes(c.size), formatFiles(c.files), c.folder), " ")
		if i == selected {
			lines = append(lines, d.style(styleBold, truncate("› "+row, width)))
		} else {
			lines = append(lines, d.style(styleDim, truncate("  "+row, width)))
		}
	}
	return append(lines, "", d.style(styleDim, truncate("↑↓ move   enter select   q quit", width)))
}

// pickTorrent lets the user choose one of the torrent files in dirs
func pickTorrent(d *display, dirs []string) (string, error) {
	choices := findTorrents(dirs)
	if len(choices) == 0 {
		names := make([]string, len(dirs))
		for i, dir := range dirs {
			names[i] = shortenHome(dir)
		}
		if names[0] == "." {
			names[0] = "this folder"
		}
		return "", fmt.Errorf("no torrent files in %s", strings.Join(names, " or "))
	}

	stdin := int(os.Stdin.Fd())
	if !d.live || !term.IsTerminal(stdin) {
		return "", fmt.Errorf("choosing a torrent needs a terminal")
	}
	state, err := term.MakeRaw(stdin)
	if err != nil {
		return "", err
	}
	defer term.Restore(stdin, state)
	d.showBanner()
	d.start()
	defer d.stop()
	defer d.draw(nil)

	selected := 0
	buf := make([]byte, 64)
	for {
		width, height := d.size()
		d.draw(pickerFrame(d, choices, selected, width, height))

		n, err := os.Stdin.Read(buf)
		if err != nil {
			return "", err
		}
		for _, k := range parseKeys(buf[:n]) {
			switch k {
			case keyUp:
				selected = max(selected-1, 0)
			case keyDown:
				selected = min(selected+1, len(choices)-1)
			case keyEnter:
				return choices[selected].path, nil
			case keyQuit:
				return "", errCancelled
			}
		}
	}
}
