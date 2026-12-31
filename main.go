package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/aadhavanpl/quentin-torrentino/torrent"
)

const usage = `Usage: qt [options] [torrent-file or folder]

Without a torrent file, qt lists the ones in the current folder and ~/Downloads.

Options:
  -o <folder>     save to this folder instead of the current one
  -peer ip:port   download from this peer only
  -debug          show all logs
`

const refreshInterval = 100 * time.Millisecond

var (
	errCancelled = errors.New("cancelled")
	errStopped   = errors.New("stopped")
)

type options struct {
	target string // torrent file or folder, if given
	outDir string
	peer   string
	debug  bool
}

func parseArgs(args []string) (options, error) {
	opts := options{}
	flags := flag.NewFlagSet("qt", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.outDir, "o", ".", "")
	flags.StringVar(&opts.peer, "peer", "", "")
	flags.BoolVar(&opts.debug, "debug", false, "")

	// The flag package stops at the first argument, but options may follow it
	for {
		if err := flags.Parse(args); err != nil {
			return options{}, err
		}
		if flags.NArg() == 0 {
			return opts, nil
		}
		if opts.target != "" {
			return options{}, fmt.Errorf("expected one torrent file, got %q and %q", opts.target, flags.Arg(0))
		}
		opts.target = flags.Arg(0)
		args = flags.Args()[1:]
	}
}

func main() {
	os.Exit(run(os.Args[1:]))
}

// run returns the exit code
func run(args []string) int {
	d := newDisplay()

	opts, err := parseArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(usage)
		return 0
	}
	if err != nil {
		d.fail(err, "Run qt -help to see the options.")
		return 2
	}

	log.SetFlags(log.Ltime)
	log.SetOutput(io.Discard)
	if opts.debug {
		log.SetOutput(d.logWriter())
	}

	path, err := chooseTorrent(d, opts.target)
	if errors.Is(err, errCancelled) {
		return 130
	}
	if err != nil {
		hint := ""
		if opts.target == "" {
			hint = "Pass one directly, as in: qt path/to/file.torrent"
		}
		d.fail(err, hint)
		return 1
	}

	stats := &torrent.Stats{}
	err = download(d, path, opts, stats)
	if errors.Is(err, errStopped) {
		return 130
	}
	if err != nil {
		hint := ""
		if stats.Phase() != torrent.PhaseChecking && !opts.debug {
			hint = "Run it again to retry, or with -debug to see why."
		}
		d.fail(err, hint)
		return 1
	}
	return 0
}

// chooseTorrent resolves what the user passed to a torrent file, asking if needed
func chooseTorrent(d *display, target string) (string, error) {
	dirs := []string{"."}
	if target != "" {
		info, err := os.Stat(target)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return target, nil
		}
		dirs = []string{target}
	} else if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "Downloads"))
	}
	return pickTorrent(d, dirs)
}

func download(d *display, path string, opts options, stats *torrent.Stats) error {
	tf, err := torrent.ParseTorrentFile(path)
	if err != nil {
		return err
	}
	outputPath, err := tf.OutputPath(opts.outDir)
	if err != nil {
		return err
	}
	peerId, err := torrent.GeneratePeerId()
	if err != nil {
		return err
	}
	var peers []torrent.Peer
	if opts.peer != "" {
		peer, err := torrent.ParsePeer(opts.peer)
		if err != nil {
			return err
		}
		peers = []torrent.Peer{peer}
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	done := make(chan error, 1)
	go func() { done <- torrent.DownloadFile(tf, peers, peerId, outputPath, stats) }()

	v := newDownloadView(tf.Name, displayPath(outputPath), int64(tf.Length), opts.debug)
	d.start()
	defer d.stop()
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		v.update(stats, time.Now())
		d.show(v)

		select {
		case err := <-done:
			if err != nil {
				return err
			}
			v.update(stats, time.Now())
			d.finish(v.finished(d))
			return nil
		case <-signals:
			d.finish(v.stopped(d))
			return errStopped
		case <-ticker.C:
		}
	}
}

// displayPath makes relative paths look like paths, as in ./Sintel
func displayPath(path string) string {
	if filepath.IsAbs(path) || path[0] == '.' {
		return path
	}
	return "." + string(filepath.Separator) + path
}
