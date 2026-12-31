package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/aadhavanpl/quentin-torrentino/torrent"
)

const (
	labelWidth  = 11
	maxBarWidth = 40
	speedWindow = 5 * time.Second // speed is averaged over this long
)

type sample struct {
	at    time.Time
	bytes int64
}

// downloadView turns the live stats of a download into lines of text
type downloadView struct {
	name, path string
	total      int64
	files      int
	debug      bool

	phase            torrent.Phase
	found            int64
	tried, connected int64
	existing, done   int64
	started, now     time.Time
	samples          []sample
}

func newDownloadView(tf torrent.TorrentFile, path string, debug bool) *downloadView {
	return &downloadView{
		name:  clean(tf.Name),
		path:  clean(path),
		total: int64(tf.Length),
		files: max(len(tf.Files), 1),
		debug: debug,
	}
}

func (v *downloadView) update(stats *torrent.Stats, now time.Time) {
	if v.started.IsZero() {
		v.started = now
	}
	v.now = now
	v.phase = stats.Phase()
	v.found = stats.PeersFound.Load()
	v.tried = stats.PeersTried.Load()
	v.connected = stats.PeersConnected.Load()
	v.existing = stats.BytesExisting.Load()
	v.done = stats.BytesDone.Load()

	if v.phase != torrent.PhaseDownloading {
		return // data found on disk doesn't count towards the speed
	}
	v.samples = append(v.samples, sample{now, v.done})
	for len(v.samples) > 2 && now.Sub(v.samples[0].at) > speedWindow {
		v.samples = v.samples[1:]
	}
}

// speed returns the recent bytes per second
func (v *downloadView) speed() float64 {
	if len(v.samples) < 2 {
		return 0
	}
	first, last := v.samples[0], v.samples[len(v.samples)-1]
	return float64(last.bytes-first.bytes) / max(last.at.Sub(first.at).Seconds(), 1)
}

// percent rounds down, so that 100% always means complete
func (v *downloadView) percent() int {
	return int(float64(v.done) / float64(v.total) * 100)
}

// status describes the phases before the download starts
func (v *downloadView) status() string {
	if v.phase == torrent.PhaseChecking {
		return "Checking existing files"
	}
	dots := strings.Repeat(".", 1+int(v.now.Sub(v.started).Milliseconds()/400)%3)
	if v.found == 0 {
		return "Finding peers" + dots
	}
	return fmt.Sprintf("Finding peers%-3s %d found", dots, v.found)
}

// progress describes the amount, speed and time left
func (v *downloadView) progress() string {
	parts := []string{formatProgress(v.done, v.total)}
	speed := v.speed()
	parts = append(parts, formatBytes(int64(speed))+"/s")
	left := time.Duration(float64(v.total-v.done) / max(speed, 1) * float64(time.Second))
	switch {
	case v.percent() >= 99 && (speed == 0 || left < time.Second):
		parts = append(parts, "finishing") // the last pieces can take a while
	case speed > 0:
		parts = append(parts, formatDuration(max(left, time.Second))+" left")
	}
	return strings.Join(parts, "   ")
}

// isConnecting reports whether we're still waiting for the first piece
func (v *downloadView) isConnecting() bool {
	return v.phase == torrent.PhaseDownloading && v.done == v.existing
}

func (v *downloadView) peers() string {
	return fmt.Sprintf("%d connected   %d of %d tried", v.connected, v.tried, v.found)
}

// row starts a line with a label, or lines up with the row above without one
func row(d *display, label, text string, width int) string {
	padded := fmt.Sprintf("%-*s", labelWidth, label)
	if width <= labelWidth {
		return d.style(styleDim, truncate(padded, width))
	}
	return d.style(styleDim, padded) + truncate(text, width-labelWidth)
}

// barRow draws a bar followed by text, leaving out the bar if it doesn't fit
func barRow(d *display, label string, done, total int64, text string, width int) string {
	barWidth := min(maxBarWidth, width-labelWidth-textWidth(text)-2)
	if barWidth < 1 {
		return row(d, label, text, width)
	}
	filled := 0
	if total > 0 {
		filled = min(int(float64(done)/float64(total)*float64(barWidth)), barWidth)
	}
	return row(d, label, "", width) +
		d.style(styleGreen, strings.Repeat("━", filled)) +
		d.style(styleDim, strings.Repeat("─", barWidth-filled)) + "  " + text
}

func (v *downloadView) torrentRow(d *display, width int) string {
	details := "   " + formatBytes(v.total) + "   " + formatFiles(v.files)
	room := width - labelWidth - textWidth(details)
	if room < 10 {
		return row(d, "Torrent", v.name, width)
	}
	return row(d, "Torrent", "", width) + d.style(styleBold, truncate(v.name, room)) + details
}

func (v *downloadView) downloadRow(d *display, text string, width int) string {
	return barRow(d, "Download", v.done, v.total, fmt.Sprintf("%d%%", v.percent())+text, width)
}

// frame returns the lines to draw, none of them wider than width
func (v *downloadView) frame(d *display, width int) []string {
	lines := []string{v.torrentRow(d, width)}
	if !v.debug {
		lines = append(lines, "") // debug leaves as much room as possible for the logs
	}

	switch {
	case v.phase == torrent.PhaseChecking:
		return append(lines, row(d, "Download", v.status(), width))
	case v.phase == torrent.PhaseFindingPeers:
		return append(lines, row(d, "Peers", v.status(), width))
	case v.isConnecting():
		tried := fmt.Sprintf("%d of %d tried", v.tried, v.found)
		return append(lines,
			barRow(d, "Peers", v.tried, v.found, tried, width),
			row(d, "", fmt.Sprintf("%d connected", v.connected), width))
	case v.debug:
		speed := "   " + formatBytes(int64(v.speed())) + "/s"
		return append(lines, row(d, "Peers", v.peers(), width), v.downloadRow(d, speed, width))
	default:
		return append(lines,
			row(d, "Peers", v.peers(), width),
			"",
			v.downloadRow(d, "", width),
			row(d, "", v.progress(), width))
	}
}

// plain describes the download on a single line, for logs and pipes
func (v *downloadView) plain() string {
	if v.phase != torrent.PhaseDownloading {
		return v.name + ": " + v.status()
	}
	return fmt.Sprintf("%s: %d%%   %s   %s", v.name, v.percent(), v.progress(), v.peers())
}

// finished returns the summary that stays on screen
func (v *downloadView) finished(d *display) []string {
	summary := "Already downloaded"
	if v.done > v.existing {
		summary = fmt.Sprintf("%s in %s", formatBytes(v.done-v.existing), formatDuration(v.now.Sub(v.started)))
	}
	summary += "   saved to " + v.path
	if !d.live {
		return []string{v.name + ": " + summary}
	}
	width, _ := d.size()
	return []string{
		v.torrentRow(d, width),
		"",
		v.downloadRow(d, "", width),
		// Not truncated, so that the path can always be read in full
		row(d, "", "", width) + summary,
	}
}

// stopped returns the lines to leave on screen after Ctrl+C
func (v *downloadView) stopped(d *display) []string {
	if v.done == 0 {
		return []string{v.name + ": stopped"}
	}
	return []string{fmt.Sprintf("%s: stopped at %d%%. Run the same command again to resume.", v.name, v.percent())}
}

// splitBytes returns the amount and unit separately
func splitBytes(n int64) (string, string) {
	switch {
	case n < 1_000_000:
		return fmt.Sprintf("%d", n/1000), "KB"
	case n < 10_000_000:
		return fmt.Sprintf("%.1f", float64(n)/1e6), "MB"
	case n < 1_000_000_000:
		return fmt.Sprintf("%d", n/1_000_000), "MB"
	default:
		return fmt.Sprintf("%.1f", float64(n)/1e9), "GB"
	}
}

func formatBytes(n int64) string {
	amount, unit := splitBytes(n)
	return amount + " " + unit
}

func formatFiles(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// formatProgress leaves out the first unit if both are the same
func formatProgress(done, total int64) string {
	doneAmount, doneUnit := splitBytes(done)
	_, totalUnit := splitBytes(total)
	if doneUnit == totalUnit {
		return doneAmount + " of " + formatBytes(total)
	}
	return formatBytes(done) + " of " + formatBytes(total)
}

func formatDuration(d time.Duration) string {
	seconds := int(d.Seconds() + 0.5)
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%dm %ds", seconds/60, seconds%60)
	case seconds < 100*3600:
		return fmt.Sprintf("%dh %dm", seconds/3600, seconds%3600/60)
	default:
		return "days"
	}
}
