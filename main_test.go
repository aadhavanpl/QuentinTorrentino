package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aadhavanpl/quentin-torrentino/torrent"
)

var escapes = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

func TestParseArgs(t *testing.T) {
	got, err := parseArgs([]string{"a.torrent", "--debug", "-o", "out"})
	if want := (options{target: "a.torrent", outDir: "out", debug: true}); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := parseArgs([]string{"a.torrent", "b.torrent"}); err == nil {
		t.Fatal("expected an error for two files")
	}
}

func TestParseKeys(t *testing.T) {
	got := parseKeys([]byte("\x1b[A\x1bOBjkx\rq\x03"))
	want := []key{keyUp, keyDown, keyDown, keyUp, keyEnter, keyQuit, keyQuit}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func testView() *downloadView {
	start := time.Unix(1000, 0)
	return &downloadView{
		name: "Sintel", path: "./Sintel", total: 129_302_391, files: 11, done: 79_000_000,
		phase: torrent.PhaseDownloading, found: 304, tried: 304, connected: 32,
		started: start, now: start.Add(20 * time.Second),
		samples: []sample{{start, 48_000_000}, {start.Add(5 * time.Second), 79_000_000}},
	}
}

func TestDownloadFrames(t *testing.T) {
	const title = "Torrent    Sintel   129 MB   11 files\n"
	bar := func(filled int) string {
		return strings.Repeat("━", filled) + strings.Repeat("─", 40-filled)
	}
	tests := []struct {
		name   string
		change func(v *downloadView)
		want   string
	}{
		{"finding", func(v *downloadView) { v.phase, v.now = torrent.PhaseFindingPeers, v.started },
			title + "\nPeers      Finding peers.   304 found"},
		{"connecting", func(v *downloadView) { v.done, v.tried, v.connected = 0, 152, 14 },
			title + "\nPeers      " + bar(20) + "  152 of 304 tried\n           14 connected"},
		{"downloading", func(v *downloadView) {},
			title + "\nPeers      32 connected   304 of 304 tried\n\nDownload   " + bar(24) + "  61%\n           79 of 129 MB   6.2 MB/s   8s left"},
		{"last pieces", func(v *downloadView) { v.done, v.samples = 129_000_000, nil },
			title + "\nPeers      32 connected   304 of 304 tried\n\nDownload   " + bar(39) + "  99%\n           129 of 129 MB   0 KB/s   finishing"},
		{"debug", func(v *downloadView) { v.debug = true },
			title + "Peers      32 connected   304 of 304 tried\nDownload   " + bar(24) + "  61%   6.2 MB/s"},
	}
	d := &display{live: true, color: true}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := testView()
			tt.change(v)
			frame := strings.Join(v.frame(d, 80), "\n")
			if got := escapes.ReplaceAllString(frame, ""); got != tt.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tt.want)
			}
			if bars := strings.Count(frame, "\x1b[32m"); bars > 1 {
				t.Fatalf("expected at most one green bar, got %d", bars)
			}
		})
	}
}

func TestBanner(t *testing.T) {
	d := &display{live: true}
	if full := bannerLines(d, 80, 24); len(full) != 8 {
		t.Errorf("expected the full banner, got %q", full)
	}
	for _, size := range [][2]int{{76, 24}, {80, 19}, {10, 24}} {
		small := bannerLines(d, size[0], size[1])
		if len(small) != 3 || textWidth(small[1]) > size[0] {
			t.Errorf("%v: expected just the name, got %q", size, small)
		}
	}

	out := &bytes.Buffer{}
	(&display{out: out}).showBanner()
	if out.Len() != 0 {
		t.Error("the banner should not be printed without a terminal")
	}
}

func TestNoColor(t *testing.T) {
	for _, line := range testView().frame(&display{live: true}, 80) {
		if strings.Contains(line, "\x1b") {
			t.Errorf("unexpected escape code in %q", line)
		}
	}
}

func TestFramesFitTheTerminal(t *testing.T) {
	d := &display{live: true, color: true}
	v := testView()
	v.name = strings.Repeat("long 名前 ", 20)
	choices := []choice{}
	for i := range 50 {
		choices = append(choices, choice{name: strings.Repeat("x", 100), size: 5e9, files: 1234, folder: fmt.Sprint("~/Downloads", i)})
	}
	for _, width := range []int{10, 20, 40, 80, 200} {
		lines := pickerFrame(d, choices, 49, width, 10)
		for _, done := range []int64{0, 79_000_000} {
			for _, debug := range []bool{false, true} {
				v.done, v.debug = done, debug
				lines = append(lines, v.frame(d, width)...)
			}
		}
		for _, line := range lines {
			if w := textWidth(escapes.ReplaceAllString(line, "")); w > width {
				t.Errorf("width %d: line is %d wide", width, w)
			}
		}
	}
	if frame := pickerFrame(d, choices, 49, 80, 10); len(frame) > 7 || !strings.Contains(frame[len(frame)-3], "›") {
		t.Errorf("the selected row should stay visible: %q", frame)
	}
}

func TestSpeedIgnoresExistingData(t *testing.T) {
	v := newDownloadView(torrent.TorrentFile{Name: "x", Length: 100}, "x", false)
	stats := &torrent.Stats{}
	stats.BytesDone.Store(90)
	v.update(stats, time.Unix(1, 0))
	if len(v.samples) != 0 {
		t.Fatal("checking existing files should not count as speed")
	}
}

func TestClean(t *testing.T) {
	if got := clean("a\x1b[2Jb\nc\u202Ed é 名"); got != "a?[2Jb?c?d é 名" {
		t.Fatalf("got %q", got)
	}
}

func TestLogsStayAboveTheBlock(t *testing.T) {
	out := &bytes.Buffer{}
	d := &display{out: out, errOut: out, live: true, errLive: true}
	d.draw([]string{"one", "two"})
	out.Reset()
	fmt.Fprint(d.logWriter(), "hello\x1b[2J\n")
	if want := "\x1b[2A\r\x1b[Jhello?[2J\r\none\r\ntwo\r\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestPlainOutputHasNoControlCharacters(t *testing.T) {
	out := &bytes.Buffer{}
	d := &display{out: out, errOut: out, color: true}
	d.show(testView())
	d.finish(testView().finished(d))
	d.fail(fmt.Errorf("oops"), "hint")
	if strings.ContainsAny(out.String(), "\r\x1b") {
		t.Fatalf("unexpected control characters: %q", out.String())
	}
}

func TestFindTorrents(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	valid := "d4:infod6:lengthi42e4:name4:test12:piece lengthi16384e6:pieces20:01234567890123456789ee"
	write := func(dir, name, data string, age time.Duration) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		os.Chtimes(path, at, at)
	}
	write(first, "old.torrent", valid, time.Hour)
	write(first, "new.TORRENT", valid, time.Minute)
	write(first, "broken.torrent", "nope", 0)
	write(first, "notes.txt", valid, 0)
	write(second, "other.torrent", valid, 0)

	names := []string{}
	for _, c := range findTorrents([]string{first, second, first}) {
		names = append(names, c.name)
	}
	if want := []string{"new.TORRENT", "old.torrent", "other.torrent"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("got %v, want %v", names, want)
	}
}

func TestFormat(t *testing.T) {
	tests := map[string]string{
		formatBytes(999):                       "0 KB",
		formatBytes(6_200_000):                 "6.2 MB",
		formatBytes(2_092_613_426):             "2.1 GB",
		formatProgress(500_000, 2_000_000_000): "500 KB of 2.0 GB",
		formatDuration(8 * time.Second):        "8s",
		formatDuration(200 * time.Second):      "3m 20s",
		formatDuration(2 * time.Hour):          "2h 0m",
	}
	for got, want := range tests {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
