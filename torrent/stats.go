package torrent

import (
	"log"
	"sync/atomic"
)

// Phase is what a download is currently busy with
type Phase int32

const (
	PhaseChecking Phase = iota // verifying data that is already on disk
	PhaseFindingPeers
	PhaseDownloading
)

// Stats is the live status of a download. It's safe to read at any time
type Stats struct {
	phase          atomic.Int32
	PeersFound     atomic.Int64
	PeersTried     atomic.Int64 // connection attempts that succeeded or failed
	PeersConnected atomic.Int64 // peers connected right now
	BytesExisting  atomic.Int64 // verified bytes that were already on disk
	BytesDone      atomic.Int64 // verified bytes on disk, including existing ones
}

// Phase returns what the download is currently busy with
func (s *Stats) Phase() Phase {
	return Phase(s.phase.Load())
}

func (s *Stats) setPhase(p Phase) {
	s.phase.Store(int32(p))
}

// logf logs a message under a short tag, such as "peer" or "tracker"
func logf(tag, format string, args ...interface{}) {
	log.Printf("%-8s "+format, append([]interface{}{tag}, args...)...)
}
