package torrent

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"
)

func TestHandshakeSerialize(t *testing.T) {
	var infoHash, peerID [20]byte
	copy(infoHash[:], "0123456789abcdefghij")
	copy(peerID[:], "9876543210zyxwvutsrq")

	h := NewHandshake(infoHash, peerID)
	serialized := h.Serialize()

	if serialized[0] != byte(len(pstr)) {
		t.Fatalf("Expected pstrlen %d, got %d", len(pstr), serialized[0])
	}
	if string(serialized[1:1+len(pstr)]) != pstr {
		t.Fatalf("Expected pstr %q, got %q", pstr, serialized[1:1+len(pstr)])
	}

	read, err := ReadHandshake(bytes.NewReader(serialized))
	if err != nil {
		t.Fatalf("Failed to read handshake: %v", err)
	}
	if read.Pstr != pstr {
		t.Fatalf("Expected pstr %q, got %q", pstr, read.Pstr)
	}
	if read.InfoHash != infoHash {
		t.Fatalf("Expected infohash %x, got %x", infoHash, read.InfoHash)
	}
	if read.PeerID != peerID {
		t.Fatalf("Expected peer id %x, got %x", peerID, read.PeerID)
	}
}

func TestCompleteHandshake(t *testing.T) {
	var infoHash, peerID [20]byte
	copy(infoHash[:], "0123456789abcdefghij")

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	go func() {
		req, err := ReadHandshake(server)
		if err != nil {
			t.Errorf("Server failed to read handshake: %v", err)
			return
		}
		if req.InfoHash != infoHash {
			t.Errorf("Server got wrong infohash: %x", req.InfoHash)
			return
		}
		server.Write(NewHandshake(infoHash, peerID).Serialize())
	}()

	res, err := CompleteHandshake(client, infoHash, peerID)
	if err != nil {
		t.Fatalf("Handshake failed: %v", err)
	}
	if res.InfoHash != infoHash {
		t.Fatalf("Expected infohash %x, got %x", infoHash, res.InfoHash)
	}
}

func TestMessageRoundTrip(t *testing.T) {
	m := &Message{ID: MsgHave, Payload: []byte{0, 0, 0, 42}}
	read, err := ReadMessage(bytes.NewReader(m.Serialize()))
	if err != nil {
		t.Fatalf("Failed to read message: %v", err)
	}
	if read.ID != MsgHave {
		t.Fatalf("Expected ID %d, got %d", MsgHave, read.ID)
	}
	index, err := read.ParseHave()
	if err != nil {
		t.Fatalf("Failed to parse have: %v", err)
	}
	if index != 42 {
		t.Fatalf("Expected index 42, got %d", index)
	}
}

func TestReadMessageKeepAlive(t *testing.T) {
	msg, err := ReadMessage(bytes.NewReader([]byte{0, 0, 0, 0}))
	if err != nil {
		t.Fatalf("Failed to read keep-alive: %v", err)
	}
	if msg != nil {
		t.Fatalf("Expected nil message, got %v", msg)
	}
}

func TestParsePieceRequestAndPiece(t *testing.T) {
	req := ParsePieceRequest(7, 16384, 16384)
	if req.ID != MsgRequest {
		t.Fatalf("Expected REQUEST, got %d", req.ID)
	}
	if binary.BigEndian.Uint32(req.Payload[0:4]) != 7 {
		t.Fatalf("Expected index 7")
	}

	buf := make([]byte, 32768)
	data := []byte("hello block")
	payload := make([]byte, 8+len(data))
	binary.BigEndian.PutUint32(payload[0:4], 7)
	binary.BigEndian.PutUint32(payload[4:8], 16384)
	copy(payload[8:], data)

	n, err := (&Message{ID: MsgPiece, Payload: payload}).ParsePiece(7, buf)
	if err != nil {
		t.Fatalf("Failed to parse piece: %v", err)
	}
	if n != len(data) {
		t.Fatalf("Expected %d bytes, got %d", len(data), n)
	}
	if string(buf[16384:16384+len(data)]) != string(data) {
		t.Fatalf("Piece data mismatch: %q", buf[16384:16384+len(data)])
	}
}

func TestBitfield(t *testing.T) {
	bf := Bitfield{0b11110010}
	cases := []struct {
		index int
		has   bool
	}{
		{0, true}, {3, true}, {4, false}, {6, true}, {7, false}, {8, false},
	}
	for _, c := range cases {
		if bf.HasPiece(c.index) != c.has {
			t.Fatalf("HasPiece(%d) = %v, expected %v", c.index, bf.HasPiece(c.index), c.has)
		}
	}
	bf.SetPiece(7)
	if !bf.HasPiece(7) {
		t.Fatalf("SetPiece(7) failed")
	}
}

func TestParsePeer(t *testing.T) {
	peer, err := ParsePeer("1.2.3.4:6881")
	if err != nil {
		t.Fatalf("Failed to parse peer: %v", err)
	}
	if peer.IP.String() != "1.2.3.4" || peer.Port != 6881 {
		t.Fatalf("Unexpected peer: %s:%d", peer.IP, peer.Port)
	}

	if _, err := ParsePeer("not-an-address"); err == nil {
		t.Fatalf("Expected error for invalid address")
	}
	if _, err := ParsePeer("1.2.3.4:notaport"); err == nil {
		t.Fatalf("Expected error for invalid port")
	}
}

func TestParseTrackerResponse(t *testing.T) {
	data := []byte{1, 2, 3, 4, 0x1A, 0xE1, 5, 6, 7, 8, 0, 50}
	peers, err := ParseTrackerResponse(data)
	if err != nil {
		t.Fatalf("Failed to parse peers: %v", err)
	}
	if len(peers) != 2 {
		t.Fatalf("Expected 2 peers, got %d", len(peers))
	}
	if peers[0].IP.String() != "1.2.3.4" || peers[0].Port != 6881 {
		t.Fatalf("Unexpected peer 0: %s:%d", peers[0].IP, peers[0].Port)
	}
	if peers[1].IP.String() != "5.6.7.8" || peers[1].Port != 50 {
		t.Fatalf("Unexpected peer 1: %s:%d", peers[1].IP, peers[1].Port)
	}
}

func TestRequestPeersUDP(t *testing.T) {
	const connectionID = 0xDEADBEEF
	peersData := []byte{1, 2, 3, 4, 0, 0x3B, 9, 9, 9, 9, 0x1F, 0x90}

	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to listen: %v", err)
	}
	defer server.Close()

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- serveFakeUDPTracker(server, connectionID, peersData)
	}()

	var infoHash, peerID [20]byte
	copy(infoHash[:], "0123456789abcdefghij")

	port := server.LocalAddr().(*net.UDPAddr).Port
	peers, err := RequestPeersUDP("udp://127.0.0.1:"+strconv.Itoa(port)+"/announce", infoHash, peerID, 100)
	if err != nil {
		t.Fatalf("RequestPeersUDP failed: %v", err)
	}
	if err := <-serverErr; err != nil {
		t.Fatalf("Server error: %v", err)
	}

	if len(peers) != 2 {
		t.Fatalf("Expected 2 peers, got %d", len(peers))
	}
	if peers[0].IP.String() != "1.2.3.4" || peers[0].Port != 59 {
		t.Fatalf("Unexpected peer 0: %s:%d", peers[0].IP, peers[0].Port)
	}
	if peers[1].IP.String() != "9.9.9.9" || peers[1].Port != 8080 {
		t.Fatalf("Unexpected peer 1: %s:%d", peers[1].IP, peers[1].Port)
	}
}

func serveFakeUDPTracker(conn net.PacketConn, connectionID uint64, peersData []byte) error {
	buf := make([]byte, 2048)
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	// Connect request
	n, addr, err := conn.ReadFrom(buf)
	if err != nil {
		return err
	}
	if n < 16 || binary.BigEndian.Uint32(buf[8:12]) != udpActionConnect {
		return fmt.Errorf("malformed connect request")
	}
	txID := binary.BigEndian.Uint32(buf[12:16])
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	conn.WriteTo(udpConnectResponse(txID, connectionID), addr)

	// Announce request
	n, addr, err = conn.ReadFrom(buf)
	if err != nil {
		return err
	}
	if n < 98 || binary.BigEndian.Uint32(buf[8:12]) != udpActionAnnounce {
		return fmt.Errorf("malformed announce request")
	}
	txID = binary.BigEndian.Uint32(buf[12:16])
	conn.WriteTo(udpAnnounceResponse(txID, peersData), addr)

	return nil
}

func udpConnectResponse(txID uint32, connectionID uint64) []byte {
	res := make([]byte, 16)
	binary.BigEndian.PutUint32(res[0:4], udpActionConnect)
	binary.BigEndian.PutUint32(res[4:8], txID)
	binary.BigEndian.PutUint64(res[8:16], connectionID)
	return res
}

func udpAnnounceResponse(txID uint32, peersData []byte) []byte {
	res := make([]byte, 20+len(peersData))
	binary.BigEndian.PutUint32(res[0:4], udpActionAnnounce)
	binary.BigEndian.PutUint32(res[4:8], txID)
	binary.BigEndian.PutUint32(res[8:12], 900) // interval
	binary.BigEndian.PutUint32(res[12:16], 0)  // leechers
	binary.BigEndian.PutUint32(res[16:20], 10) // seeders
	copy(res[20:], peersData)
	return res
}
