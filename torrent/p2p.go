package torrent

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"log"
	"sync"
	"time"
)

// MaxBlockSize is the largest number of bytes a request can ask for
const MaxBlockSize = 16384

// MaxBacklog is the number of unfulfilled requests a client can have in its pipeline
const MaxBacklog = 5

// defaultTimeout is how long a peer can go without sending anything useful
const defaultTimeout = 30 * time.Second

// pieceWork holds the work needed to download a single piece
type pieceWork struct {
	index  int
	hash   [20]byte
	length int
}

// pieceResult holds the bytes of a successfully downloaded piece
type pieceResult struct {
	index int
	buf   []byte
}

// workPool hands out pieces to workers, matching each to what its peer has
type workPool struct {
	mu      sync.Mutex
	pending []*pieceWork
	active  int           // pieces currently held by workers
	changed chan struct{} // closed and replaced whenever a piece is put back
	done    chan struct{} // closed when the download is over
}

func newWorkPool(pending []*pieceWork) *workPool {
	return &workPool{
		pending: pending,
		changed: make(chan struct{}),
		done:    make(chan struct{}),
	}
}

// take returns a pending piece that the peer has. If there is none it returns
// nil and a channel that is closed once it's worth trying again
func (p *workPool) take(bf Bitfield) (*pieceWork, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, pw := range p.pending {
		if bf.HasPiece(pw.index) {
			p.pending = append(p.pending[:i], p.pending[i+1:]...)
			p.active++
			return pw, nil
		}
	}
	return nil, p.changed
}

// putBack returns a piece that couldn't be downloaded
func (p *workPool) putBack(pw *pieceWork) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.active--
	p.pending = append(p.pending, pw)
	close(p.changed)
	p.changed = make(chan struct{})
}

// finish marks a taken piece as downloaded
func (p *workPool) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.active--
}

func (p *workPool) hasActive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.active > 0
}

// peerWorker downloads pieces from a single peer
type peerWorker struct {
	client    *Client
	numPieces int
	timeout   time.Duration
	messages  chan *Message
	readErr   error // set before messages is closed
}

// pieceProgress tracks the state while downloading a single piece
type pieceProgress struct {
	index      int
	buf        []byte
	received   []bool // blocks we already have
	downloaded int
	requested  int
	backlog    int
}

// calculateBoundsForPiece returns the byte range of a piece in the final file
func (t *Torrent) calculateBoundsForPiece(index int) (begin int, end int) {
	begin = index * t.PieceLength
	end = begin + t.PieceLength
	if end > t.Length {
		end = t.Length
	}
	return begin, end
}

// readLoop forwards messages from the peer until the connection fails or stop is closed
func (w *peerWorker) readLoop(stop <-chan struct{}) {
	defer close(w.messages)
	for {
		msg, err := w.client.Read()
		if err != nil {
			w.readErr = err
			return
		}
		if msg == nil { // keep-alive
			continue
		}
		select {
		case w.messages <- msg:
		case <-stop:
			return
		}
	}
}

// handleMessage updates the state we keep about the peer
func (w *peerWorker) handleMessage(msg *Message) error {
	switch msg.ID {
	case MsgUnchoke:
		w.client.Choked = false
	case MsgChoke:
		w.client.Choked = true
	case MsgBitfield:
		if len(msg.Payload) != len(w.client.Bitfield) {
			return fmt.Errorf("Expected bitfield of length %d, got length %d", len(w.client.Bitfield), len(msg.Payload))
		}
		w.client.Bitfield = msg.Payload
	case MsgHave:
		index, err := msg.ParseHave()
		if err != nil {
			return err
		}
		if index >= w.numPieces {
			return fmt.Errorf("Have index too high. %d >= %d", index, w.numPieces)
		}
		w.client.Bitfield.SetPiece(index)
	}
	return nil
}

// handleBlock stores a received block, reporting whether it was a new one
func (state *pieceProgress) handleBlock(msg *Message) (bool, error) {
	if len(msg.Payload) < 8 {
		return false, fmt.Errorf("Payload too short. %d < 8", len(msg.Payload))
	}
	// A block that was re-requested after a choke can arrive twice, even
	// after we've moved on to the next piece
	if int(binary.BigEndian.Uint32(msg.Payload[0:4])) != state.index {
		return false, nil
	}
	begin := int(binary.BigEndian.Uint32(msg.Payload[4:8]))
	block := begin / MaxBlockSize
	if begin%MaxBlockSize != 0 || block >= len(state.received) ||
		len(msg.Payload)-8 != min(MaxBlockSize, len(state.buf)-begin) {
		return false, fmt.Errorf("Unexpected block at offset %d with length %d", begin, len(msg.Payload)-8)
	}
	if state.received[block] {
		return false, nil
	}

	n, err := msg.ParsePiece(state.index, state.buf)
	if err != nil {
		return false, err
	}
	state.received[block] = true
	state.downloaded += n
	if state.backlog > 0 {
		state.backlog--
	}
	return true, nil
}

// requestBlocks fills the pipeline with requests for blocks we don't have
func (state *pieceProgress) requestBlocks(c *Client) error {
	for state.backlog < MaxBacklog && state.requested < len(state.buf) {
		begin := state.requested
		// Last block might be shorter than the typical block
		blockSize := min(MaxBlockSize, len(state.buf)-begin)
		state.requested += blockSize
		if state.received[begin/MaxBlockSize] {
			continue
		}
		if err := c.SendRequest(state.index, begin, blockSize); err != nil {
			return err
		}
		state.backlog++
	}
	return nil
}

// downloadPiece downloads a piece, pipelining requests for blocks
func (w *peerWorker) downloadPiece(pw *pieceWork) ([]byte, error) {
	state := pieceProgress{
		index:    pw.index,
		buf:      make([]byte, pw.length),
		received: make([]bool, (pw.length+MaxBlockSize-1)/MaxBlockSize),
	}

	// Gives up on peers that stop sending blocks
	timer := time.NewTimer(w.timeout)
	defer timer.Stop()

	for state.downloaded < pw.length {
		if !w.client.Choked {
			if err := state.requestBlocks(w.client); err != nil {
				return nil, err
			}
		}

		select {
		case msg, ok := <-w.messages:
			if !ok {
				return nil, w.readErr
			}
			if msg.ID == MsgPiece {
				isNew, err := state.handleBlock(msg)
				if err != nil {
					return nil, err
				}
				if isNew {
					timer.Reset(w.timeout)
				}
				continue
			}
			if err := w.handleMessage(msg); err != nil {
				return nil, err
			}
			if msg.ID == MsgChoke {
				// The peer drops pending requests, so ask again once unchoked
				state.requested = 0
				state.backlog = 0
			}
		case <-timer.C:
			return nil, fmt.Errorf("Timed out waiting for piece #%d", pw.index)
		}
	}

	return state.buf, nil
}

// waitForWork blocks until there may be a piece to take from this peer.
// It returns false if the worker should exit
func (w *peerWorker) waitForWork(pool *workPool, changed <-chan struct{}) bool {
	timer := time.NewTimer(w.timeout)
	defer timer.Stop()

	for {
		select {
		case msg, ok := <-w.messages:
			if !ok || w.handleMessage(msg) != nil {
				return false
			}
			if msg.ID == MsgHave || msg.ID == MsgBitfield {
				return true
			}
		case <-changed:
			return true
		case <-pool.done:
			return false
		case <-timer.C:
			// Another worker may still fail and put its piece back
			if !pool.hasActive() || w.client.send(nil) != nil {
				return false
			}
			timer.Reset(w.timeout)
		}
	}
}

// checkIntegrity verifies a downloaded piece against its SHA-1 hash
func checkIntegrity(pw *pieceWork, buf []byte) error {
	hash := sha1.Sum(buf)
	if !bytes.Equal(hash[:], pw.hash[:]) {
		return fmt.Errorf("Piece #%d failed integrity check", pw.index)
	}
	return nil
}

// startDownloadWorker connects to a peer and downloads pieces from it
func (t *Torrent) startDownloadWorker(peer Peer, pool *workPool, results chan<- *pieceResult) {
	c, err := NewClient(peer, t.PeerID, t.InfoHash)
	if err != nil {
		log.Printf("Could not handshake with %s: %v\n", peer, err)
		return
	}
	defer c.Conn.Close()
	log.Printf("Completed handshake with %s\n", peer)

	// Peers may skip the bitfield if they have no pieces, so start out empty
	c.Bitfield = make(Bitfield, (len(t.PieceHashes)+7)/8)
	w := &peerWorker{
		client:    c,
		numPieces: len(t.PieceHashes),
		timeout:   t.timeout,
		messages:  make(chan *Message),
	}
	if w.timeout == 0 {
		w.timeout = defaultTimeout
	}
	stop := make(chan struct{})
	defer close(stop)
	go w.readLoop(stop)

	c.SendUnchoke()
	c.SendInterested()

	for {
		pw, changed := pool.take(c.Bitfield)
		if pw == nil {
			if !w.waitForWork(pool, changed) {
				return
			}
			continue
		}

		buf, err := w.downloadPiece(pw)
		if err == nil {
			err = checkIntegrity(pw, buf)
		}
		if err != nil {
			log.Printf("Dropping %s: %v\n", peer, err)
			pool.putBack(pw)
			return
		}

		select {
		case results <- &pieceResult{pw.index, buf}:
			pool.finish()
		case <-pool.done:
			return
		}
		c.SendHave(pw.index)
	}
}

// findMissingPieces returns the work left to do, given what's already on disk
func (t *Torrent) findMissingPieces(store *storage, hasData bool) ([]*pieceWork, error) {
	missing := []*pieceWork{}
	for index, hash := range t.PieceHashes {
		begin, end := t.calculateBoundsForPiece(index)
		pw := &pieceWork{index, hash, end - begin}
		if hasData {
			buf := make([]byte, pw.length)
			if err := store.readAt(buf, begin); err != nil {
				return nil, err
			}
			if checkIntegrity(pw, buf) == nil {
				continue
			}
		}
		missing = append(missing, pw)
	}
	return missing, nil
}

// formatProgress describes the pieces we have and the average speed of this run
func formatProgress(done, total, downloaded int, elapsed time.Duration) string {
	speed := float64(downloaded) / 1e6 / max(elapsed.Seconds(), 0.001)
	return fmt.Sprintf("Downloaded %d/%d pieces (%.1f%%) at %.1f MB/s", done, total, 100*float64(done)/float64(total), speed)
}

// DownloadToFile downloads the torrent to the given path, writing each piece as
// soon as it's verified. Pieces that are already there are not downloaded again
func (t *Torrent) DownloadToFile(path string) error {
	store, hasData, err := openStorage(path, t.Files, t.Length)
	if err != nil {
		return err
	}
	if hasData {
		log.Printf("Checking existing data in %s\n", path)
	}
	missing, err := t.findMissingPieces(store, hasData)
	if err != nil {
		return err
	}
	donePieces := len(t.PieceHashes) - len(missing)
	if donePieces > 0 {
		log.Printf("Already have %d of %d pieces\n", donePieces, len(t.PieceHashes))
	}
	if len(missing) == 0 {
		return nil
	}

	log.Printf("Starting download for %s from %d peers\n", t.Name, len(t.Peers))

	// Init the pool of work and the channel for workers to send results
	pool := newWorkPool(missing)
	defer close(pool.done) // stop remaining workers
	results := make(chan *pieceResult)

	// Start workers
	var workers sync.WaitGroup
	for _, peer := range t.Peers {
		workers.Add(1)
		go func(peer Peer) {
			defer workers.Done()
			t.startDownloadWorker(peer, pool, results)
		}(peer)
	}

	// Close the results channel once every worker has exited, so that a
	// total failure surfaces as an error instead of hanging forever
	go func() {
		workers.Wait()
		close(results)
	}()

	// Write results to disk until complete
	start := time.Now()
	lastLog := start
	downloaded := 0
	for res := range results {
		begin, _ := t.calculateBoundsForPiece(res.index)
		if err := store.writeAt(res.buf, begin); err != nil {
			return err
		}
		donePieces++
		downloaded += len(res.buf)
		isDone := donePieces == len(t.PieceHashes)
		if isDone || time.Since(lastLog) >= time.Second {
			lastLog = time.Now()
			log.Println(formatProgress(donePieces, len(t.PieceHashes), downloaded, time.Since(start)))
		}
		if isDone {
			return nil
		}
	}

	return fmt.Errorf("could not download all pieces: got %d of %d from %d peer(s), run again to resume", donePieces, len(t.PieceHashes), len(t.Peers))
}
