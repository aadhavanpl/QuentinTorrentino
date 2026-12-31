package torrent

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestDownloadFileEndToEnd runs the full pipeline (handshake, bitfield,
// requests, piece verification, file assembly) against a local seeder.
func TestDownloadFileEndToEnd(t *testing.T) {
	const pieceLength = 16384
	numPieces := 3

	content := make([]byte, numPieces*pieceLength)
	for i := range content {
		content[i] = byte(i * 7)
	}

	pieceHashes := make([][20]byte, numPieces)
	for i := 0; i < numPieces; i++ {
		pieceHashes[i] = sha1.Sum(content[i*pieceLength : (i+1)*pieceLength])
	}

	var infoHash, peerID [20]byte
	copy(infoHash[:], "0123456789abcdefghij")

	tf := TorrentFile{
		InfoHash:    infoHash,
		Name:        "test",
		Length:      len(content),
		PieceLength: pieceLength,
		PieceHashes: pieceHashes,
	}

	port, _ := serveSeeder(t, content, pieceLength)
	peer := Peer{IP: net.ParseIP("127.0.0.1"), Port: uint16(port)}

	outputPath := filepath.Join(t.TempDir(), "out.bin")
	if err := DownloadFile(tf, []Peer{peer}, peerID, outputPath, &Stats{}); err != nil {
		t.Fatalf("DownloadFile failed: %v", err)
	}

	got, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("Failed to read output: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("Output mismatch: got %d bytes, want %d", len(got), len(content))
	}
}

// serveSeeder starts a local TCP server that speaks the peer wire protocol
// and serves the given content. It returns the listening port.
func serveSeeder(t *testing.T, content []byte, pieceLength int) (int, chan error) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to listen: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()
		defer ln.Close()
		errCh <- handleSeederConnection(conn, content, pieceLength)
	}()

	return ln.Addr().(*net.TCPAddr).Port, errCh
}

// handleSeederConnection serves one peer connection until the client disconnects.
func handleSeederConnection(conn net.Conn, content []byte, pieceLength int) error {
	conn.SetDeadline(time.Now().Add(30 * time.Second))

	// Read and echo the handshake
	hs := make([]byte, 68)
	if _, err := io.ReadFull(conn, hs); err != nil {
		return err
	}
	var infoHash [20]byte
	copy(infoHash[:], hs[28:48])

	var peerID [20]byte
	copy(peerID[:], "12345678901234567890")
	if _, err := conn.Write(NewHandshake(infoHash, peerID).Serialize()); err != nil {
		return err
	}

	// Send a bitfield marking all pieces as available
	numPieces := (len(content) + pieceLength - 1) / pieceLength
	bf := make(Bitfield, (numPieces+7)/8)
	for i := range numPieces {
		bf.SetPiece(i)
	}
	if _, err := conn.Write((&Message{ID: MsgBitfield, Payload: bf}).Serialize()); err != nil {
		return err
	}

	// Serve requests until the client closes the connection
	for {
		msg, err := ReadMessage(conn)
		if err != nil {
			return err
		}
		if msg == nil {
			continue
		}

		switch msg.ID {
		case MsgInterested:
			if _, err := conn.Write((&Message{ID: MsgUnchoke}).Serialize()); err != nil {
				return err
			}
		case MsgRequest:
			index := int(binary.BigEndian.Uint32(msg.Payload[0:4]))
			begin := int(binary.BigEndian.Uint32(msg.Payload[4:8]))
			length := int(binary.BigEndian.Uint32(msg.Payload[8:12]))

			start := index*pieceLength + begin
			data := content[start : start+length]

			pieceMsg := &Message{ID: MsgPiece, Payload: make([]byte, 8+len(data))}
			binary.BigEndian.PutUint32(pieceMsg.Payload[0:4], uint32(index))
			binary.BigEndian.PutUint32(pieceMsg.Payload[4:8], uint32(begin))
			copy(pieceMsg.Payload[8:], data)
			if _, err := conn.Write(pieceMsg.Serialize()); err != nil {
				return err
			}
		}
	}
}
