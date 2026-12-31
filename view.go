package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/aadhavanpl/quentin-torrentino/torrent"
)

const (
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
	debug      bool

	phase            torrent.Phase
	found            int64
	tried, connected int64
	existing, done   int64
	started, now     time.Time
	samples          []sample
}

func newDownloadView(name, path string, total int64, debug bool) *downloadView {
	return &downloadView{name: clean(name), path: clean(path), total: total, debug: debug}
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
	if speed > 0 {
		left := time.Duration(float64(v.total-v.done) / speed * float64(time.Second))
		parts = append(parts, formatDuration(left)+" left")
	}
	return strings.Join(parts, "   ")
}

func (v *downloadView) peers() string {
	noun := "peers"
	if v.connected == 1 {
		noun = "peer"
	}
	return fmt.Sprintf("%d %s connected, %d tried", v.connected, noun, v.tried)
}

func (v *downloadView) bar(d *display, width int) string {
	barWidth := max(min(maxBarWidth, width-7), 1)
	filled := min(int(float64(v.done)/float64(v.total)*float64(barWidth)), barWidth)
	return d.style(styleGreen, strings.Repeat("━", filled)) +
		d.style(styleDim, strings.Repeat("─", barWidth-filled)) +
		fmt.Sprintf("  %d%%", v.percent())
}

func (v *downloadView) title(d *display, width int) string {
	return d.style(styleBold, truncate(v.name, width))
}

// frame returns the lines to draw, none of them wider than width
func (v *downloadView) frame(d *display, width int) []string {
	if v.phase != torrent.PhaseDownloading {
		return []string{v.title(d, width), d.style(styleDim, truncate(v.status(), width))}
	}
	if v.debug {
		// Leave as much room as possible for the logs
		details := fmt.Sprintf("   %s/s   %d of %d peers", formatBytes(int64(v.speed())), v.connected, v.tried)
		return []string{v.title(d, width), v.bar(d, width) + truncate(details, max(width-maxBarWidth-6, 0))}
	}
	return []string{
		v.title(d, width),
		v.bar(d, width),
		"",
		truncate(v.progress(), width),
		d.style(styleDim, truncate(v.peers(), width)),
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
	saved := d.style(styleDim, "saved to "+v.path)
	if !d.live {
		return []string{fmt.Sprintf("%s: %s   %s", v.name, summary, saved)}
	}
	width, _ := d.size()
	return []string{v.title(d, width), v.bar(d, width), "", summary + "   " + saved}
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
