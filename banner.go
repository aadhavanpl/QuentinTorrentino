package main

import "strings"

// wideBanner is the project's logo
const wideBanner = `
  ▗▄▟████▄▖       ▄███████▄ ██▌   ▐██ █████████ ██▙▄  ▐██ █████████ █████████ ██▙▄  ▐██
 ▟█████████▙      ██▌   ▐█▛ ██▌   ▐██ ███▆▆▆▆▆  ██▛██▄▟██    ███       ███    ██▛██▄▟██
▟███████████▌     ▀████████ ▀███████▀ ███▆▆▆▆▆▆ ██▌  ▀▜██    ███    █████████ ██▌  ▀▜██
████████████▘
▜████████▛▘▄▄▄    █████████ ▄███████▄ ████████▄ ████████▄ █████████ ██▙▄  ▐██ █████████ █████████ ██▙▄  ▐██ ▄███████▄
 ▀██████▘▄████       ███    ██▌   ▐██ ███▆▆▆██▀ ███▆▆▆██▀ ███▆▆▆▆▆  ██▛██▄▟██    ███       ███    ██▛██▄▟██ ██▌   ▐██
   ▝▀▀▀▘ █████       ███    ▀███████▀ ██▌   ▐██ ██▌   ▐██ ███▆▆▆▆▆▆ ██▌  ▀▜██    ███    █████████ ██▌  ▀▜██ ▀███████▀
`

// compactBanner is the same logo for narrower terminals
const compactBanner = `
  ▄▄████▄      ▄█▀█▄ ██ ██ ██▀▀▀ ██▄ ██ ▀▀██▀▀ ▀██▀ ██▄ ██
 █████████     ▀█▄██ ██ ██ ██▀▀  ██▀███   ██    ██  ██▀███
███████████       ▀▀  ▀▀▀  ▀▀▀▀▀ ▀▀  ▀▀   ▀▀   ▀▀▀▀ ▀▀  ▀▀
█████████▀ ▄   ▀▀██▀▀ ▄█▀█▄ ██▀█▄ ██▀█▄ ██▀▀▀ ██▄ ██ ▀▀██▀▀ ▀██▀ ██▄ ██ ▄█▀█▄
 ▀█████▀▄███     ██   ██ ██ ██▀█▄ ██▀█▄ ██▀▀  ██▀███   ██    ██  ██▀███ ██ ██
   ▀▀▀▀ ████     ▀▀    ▀▀▀  ▀▀ ▀▀ ▀▀ ▀▀ ▀▀▀▀▀ ▀▀  ▀▀   ▀▀   ▀▀▀▀ ▀▀  ▀▀  ▀▀▀
`

// minBannerHeight leaves enough rows below the banner for everything else
const minBannerHeight = 20

// bannerLines returns the largest banner that fits, or else just the name
func bannerLines(d *display, width, height int) []string {
	if height >= minBannerHeight {
		for _, art := range []string{wideBanner, compactBanner} {
			lines := strings.Split(art, "\n") // starts and ends with an empty line
			if fits(lines, width) {
				return lines
			}
		}
	}
	return []string{"", d.style(styleBold, truncate("Quentin Torrentino", width)), ""}
}

func fits(lines []string, width int) bool {
	for _, line := range lines {
		if textWidth(line) > width {
			return false
		}
	}
	return true
}

// showBanner prints the banner once, above anything that gets redrawn
func (d *display) showBanner() {
	if !d.live || d.bannerShown {
		return
	}
	d.bannerShown = true
	width, height := d.size()
	d.finish(bannerLines(d, width, height))
}
