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

// testContent returns n bytes that differ from block to block
func testContent(n int) []byte {
	content := make([]byte, n)
	for i := range content {
		content[i] = byte(i*7 + i/MaxBlockSize)
	}
	return content
}

func newTestTorrent(content []byte, pieceLength int, peers ...Peer) *Torrent {
	t := &Torrent{
		Peers:       peers,
		PieceLength: pieceLength,
		Length:      len(content),
		Name:        "test",
		timeout:     300 * time.Millisecond,
	}
	for begin := 0; begin < len(content); begin += pieceLength {
		end := min(begin+pieceLength, len(content))
		t.PieceHashes = append(t.PieceHashes, sha1.Sum(content[begin:end]))
	}
	return t
}

// startPeer runs script against the first connection, once the handshake is done
func startPeer(t *testing.T, script func(conn net.Conn)) Peer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(10 * time.Second))
		hs, err := ReadHandshake(conn)
		if err != nil {
			return
		}
		conn.Write(hs.Serialize())
		script(conn)
		io.Copy(io.Discard, conn)
	}()
	return Peer{IP: net.IPv4(127, 0, 0, 1), Port: uint16(ln.Addr().(*net.TCPAddr).Port)}
}

func send(conn net.Conn, id messageID, payload ...byte) {
	conn.Write((&Message{ID: id, Payload: payload}).Serialize())
}

// serveRequests answers up to limit requests (no limit if negative)
func serveRequests(conn net.Conn, content []byte, pieceLength int, limit int) {
	for served := 0; served != limit; {
		msg, err := ReadMessage(conn)
		if err != nil {
			return
		}
		if msg == nil || msg.ID != MsgRequest {
			continue
		}
		index := int(binary.BigEndian.Uint32(msg.Payload[0:4]))
		begin := int(binary.BigEndian.Uint32(msg.Payload[4:8]))
		length := int(binary.BigEndian.Uint32(msg.Payload[8:12]))
		start := index*pieceLength + begin
		send(conn, MsgPiece, append(msg.Payload[0:8:8], content[start:start+length]...)...)
		served++
	}
}

func checkDownload(t *testing.T, tor *Torrent, want []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.bin")
	if err := tor.DownloadToFile(path); err != nil {
		t.Fatalf("download failed: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("downloaded content does not match")
	}
}

func TestDownloadHandlesKeepAlive(t *testing.T) {
	content := testContent(100)
	peer := startPeer(t, func(conn net.Conn) {
		send(conn, MsgBitfield, 0x80)
		conn.Write(make([]byte, 4)) // keep-alive
		send(conn, MsgUnchoke)
		serveRequests(conn, content, 100, -1)
	})
	checkDownload(t, newTestTorrent(content, 100, peer), content)
}

func TestDownloadFromPeerWithoutBitfield(t *testing.T) {
	content := testContent(100)
	peer := startPeer(t, func(conn net.Conn) {
		send(conn, MsgUnchoke)
		time.Sleep(50 * time.Millisecond)
		send(conn, MsgHave, 0, 0, 0, 0)
		serveRequests(conn, content, 100, -1)
	})
	checkDownload(t, newTestTorrent(content, 100, peer), content)
}

func TestDownloadRerequestsBlocksAfterChoke(t *testing.T) {
	content := testContent(4 * MaxBlockSize)
	peer := startPeer(t, func(conn net.Conn) {
		send(conn, MsgBitfield, 0x80)
		send(conn, MsgUnchoke)
		serveRequests(conn, content, len(content), 1)
		// The remaining pipelined requests are dropped, as BEP 3 allows
		for range 3 {
			if _, err := ReadMessage(conn); err != nil {
				return
			}
		}
		send(conn, MsgChoke)
		send(conn, MsgUnchoke)
		serveRequests(conn, content, len(content), -1)
	})
	checkDownload(t, newTestTorrent(content, len(content), peer), content)
}

func TestDownloadRecoversFromCorruptPeer(t *testing.T) {
	content := testContent(300)
	seed := func(data []byte, delay time.Duration) Peer {
		return startPeer(t, func(conn net.Conn) {
			time.Sleep(delay)
			send(conn, MsgBitfield, 0xE0)
			send(conn, MsgUnchoke)
			serveRequests(conn, data, 100, -1)
		})
	}
	corrupt := seed(make([]byte, 300), 0)
	good := seed(content, 100*time.Millisecond)
	checkDownload(t, newTestTorrent(content, 100, corrupt, good), content)
}

func TestDownloadFailsCleanly(t *testing.T) {
	tests := map[string]func(conn net.Conn){
		"peer has no pieces":  func(conn net.Conn) { send(conn, MsgBitfield, 0) },
		"peer never unchokes": func(conn net.Conn) { send(conn, MsgBitfield, 0x80) },
		"have out of range":   func(conn net.Conn) { send(conn, MsgHave, 0, 0, 1, 0) },
		"short bitfield":      func(conn net.Conn) { send(conn, MsgBitfield) },
		"oversized message":   func(conn net.Conn) { conn.Write([]byte{0xFF, 0xFF, 0xFF, 0xFF}) },
		"peer always corrupts": func(conn net.Conn) {
			send(conn, MsgBitfield, 0x80)
			send(conn, MsgUnchoke)
			serveRequests(conn, make([]byte, 100), 100, -1)
		},
	}
	for name, script := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tor := newTestTorrent(testContent(100), 100, startPeer(t, script))
			done := make(chan error, 1)
			path := filepath.Join(t.TempDir(), "out.bin")
			go func() { done <- tor.DownloadToFile(path) }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("expected an error")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("download hung")
			}
		})
	}
}

func TestFormatProgress(t *testing.T) {
	got := formatProgress(1, 8, 3_000_000, 2*time.Second)
	if want := "Downloaded 1/8 pieces (12.5%) at 1.5 MB/s"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
