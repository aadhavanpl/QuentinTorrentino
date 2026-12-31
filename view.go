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
	v.existing = stats.BytesExisting.Load()
	v.done = stats.BytesDone.Load()
	if v.done < v.total { // once complete, we're the ones hanging up on peers
		v.found = stats.PeersFound.Load()
		v.connected = stats.PeersConnected.Load() // before tried, so it's never higher
		v.tried = stats.PeersTried.Load()
	}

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

// row starts a line with a label, or lines up with the row above without one
func row(d *display, label, text string, width int) string {
	padded := fmt.Sprintf("%-*s", labelWidth, label)
	if width <= labelWidth {
		return d.style(styleDim, truncate(padded, width))
	}
	return d.style(styleDim, padded) + truncate(text, width-labelWidth)
}

// segment is a colored part of a bar
type segment struct {
	style  string
	amount int64
}

// barRow draws a bar followed by text, leaving out the bar if it doesn't fit
func barRow(d *display, label string, segments []segment, total int64, text string, width int) string {
	barWidth := min(maxBarWidth, width-labelWidth-textWidth(text)-2)
	if barWidth < 1 {
		return row(d, label, text, width)
	}
	bar := ""
	sum, drawn := int64(0), 0
	for _, s := range segments {
		sum += s.amount
		end := drawn
		if total > 0 {
			end = min(int(float64(sum)/float64(total)*float64(barWidth)), barWidth)
		}
		if s.amount > 0 && end == drawn {
			end = min(drawn+1, barWidth) // never hide a few connected peers
		}
		bar += d.style(s.style, strings.Repeat("━", max(end-drawn, 0)))
		drawn = max(drawn, end)
	}
	bar += d.style(styleDim, strings.Repeat("─", barWidth-drawn))
	return row(d, label, "", width) + bar + "  " + text
}

// peerRows shows how many peers worked out, in green, and how many didn't, in red
func (v *downloadView) peerRows(d *display, width int) []string {
	failed := v.tried - v.connected
	segments := []segment{{styleGreen, v.connected}, {styleRed, failed}}
	return []string{
		barRow(d, "Peers", segments, v.found, fmt.Sprintf("%d of %d tried", v.tried, v.found), width),
		row(d, "", fmt.Sprintf("%d connected   %d failed", v.connected, failed), width),
	}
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
	return barRow(d, "Download", []segment{{styleGreen, v.done}}, v.total, fmt.Sprintf("%d%%", v.percent())+text, width)
}

// frame returns the lines to draw, none of them wider than width
func (v *downloadView) frame(d *display, width int) []string {
	lines := []string{v.torrentRow(d, width), row(d, "Saving to", v.path, width)}
	gap := []string{""}
	if v.debug {
		gap = nil // leaves as much room as possible for the logs
	}
	lines = append(lines, gap...)

	switch v.phase {
	case torrent.PhaseChecking:
		return append(lines, row(d, "Download", v.status(), width))
	case torrent.PhaseFindingPeers:
		return append(lines, row(d, "Peers", v.status(), width))
	}

	lines = append(lines, v.peerRows(d, width)...)
	if v.isConnecting() {
		return lines
	}
	lines = append(lines, gap...)
	if v.debug {
		return append(lines, v.downloadRow(d, "   "+formatBytes(int64(v.speed()))+"/s", width))
	}
	return append(lines, v.downloadRow(d, "", width), row(d, "", v.progress(), width))
}

// plain describes the download on a single line, for logs and pipes
func (v *downloadView) plain() string {
	if v.phase != torrent.PhaseDownloading {
		return v.name + ": " + v.status()
	}
	peers := fmt.Sprintf("%d connected   %d of %d tried", v.connected, v.tried, v.found)
	return fmt.Sprintf("%s: %d%%   %s   %s", v.name, v.percent(), v.progress(), peers)
}

// finished returns the summary that stays on screen
func (v *downloadView) finished(d *display) []string {
	summary := "Already downloaded"
	if v.done > v.existing {
		summary = fmt.Sprintf("%s in %s", formatBytes(v.done-v.existing), formatDuration(v.now.Sub(v.started)))
	}
	if !d.live {
		return []string{v.name + ": " + summary + "   saved to " + v.path}
	}
	width, _ := d.size()
	lines := []string{
		v.torrentRow(d, width),
		// Not truncated, so that the path can always be read in full
		row(d, "Saved to", "", width) + v.path,
		"",
	}
	if v.done > v.existing {
		lines = append(append(lines, v.peerRows(d, width)...), "")
	}
	return append(lines, v.downloadRow(d, "", width), row(d, "", summary, width), "")
}

// stopped returns the lines to leave on screen after Ctrl+C
func (v *downloadView) stopped(d *display) []string {
	line := v.name + ": stopped"
	if v.done > 0 {
		line = fmt.Sprintf("%s: stopped at %d%%. Run the same command again to resume.", v.name, v.percent())
	}
	if !d.live {
		return []string{line}
	}
	return []string{line, ""}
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
