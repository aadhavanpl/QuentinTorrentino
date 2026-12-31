package main

import "strings"

// bannerArt is the project's logo, drawn with half blocks
const bannerArt = `
  ▄▄████▄      ▄█▀█▄ ██ ██ ██▀▀▀ ██▄ ██ ▀▀██▀▀ ▀██▀ ██▄ ██
 █████████     ▀█▄██ ██ ██ ██▀▀  ██▀███   ██    ██  ██▀███
███████████       ▀▀  ▀▀▀  ▀▀▀▀▀ ▀▀  ▀▀   ▀▀   ▀▀▀▀ ▀▀  ▀▀
█████████▀ ▄   ▀▀██▀▀ ▄█▀█▄ ██▀█▄ ██▀█▄ ██▀▀▀ ██▄ ██ ▀▀██▀▀ ▀██▀ ██▄ ██ ▄█▀█▄
 ▀█████▀▄███     ██   ██ ██ ██▀█▄ ██▀█▄ ██▀▀  ██▀███   ██    ██  ██▀███ ██ ██
   ▀▀▀▀ ████     ▀▀    ▀▀▀  ▀▀ ▀▀ ▀▀ ▀▀ ▀▀▀▀▀ ▀▀  ▀▀   ▀▀   ▀▀▀▀ ▀▀  ▀▀  ▀▀▀
`

// minBannerHeight leaves enough rows below the banner for everything else
const minBannerHeight = 20

// bannerLines returns the banner, or just the name if the terminal is too small
func bannerLines(d *display, width, height int) []string {
	lines := strings.Split(bannerArt, "\n") // starts and ends with an empty line
	for _, line := range lines {
		if textWidth(line) > width || height < minBannerHeight {
			return []string{"", d.style(styleBold, truncate("Quentin Torrentino", width)), ""}
		}
	}
	return lines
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
