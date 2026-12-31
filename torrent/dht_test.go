package torrent

import (
	"bytes"
	"testing"
)

func TestXorDistance(t *testing.T) {
	var a, b [20]byte
	a[0] = 0xFF
	b[0] = 0x0F
	d := xorDistance(a, b)
	if d[0] != 0xF0 {
		t.Fatalf("Expected distance 0xF0, got %x", d[0])
	}
	// Distance to self is zero
	self := xorDistance(a, a)
	if !bytes.Equal(self[:], make([]byte, 20)) {
		t.Fatalf("Distance to self should be zero")
	}
}

func TestKRPCMarshalUnmarshal(t *testing.T) {
	msg := krpcMessage{
		T: "aa",
		Y: "q",
		Q: "get_peers",
		A: krpcArgs{
			ID:       "0123456789abcdefghij",
			InfoHash: "mnopqrstuvwxyz123456",
		},
	}

	data, err := marshalDHT(msg)
	if err != nil {
		t.Fatalf("Failed to marshal: %v", err)
	}

	var got krpcMessage
	if err := unmarshalDHT(data, &got); err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}
	if got.T != "aa" {
		t.Fatalf("Expected t=aa, got %q", got.T)
	}
	if got.Q != "get_peers" {
		t.Fatalf("Expected q=get_peers, got %q", got.Q)
	}
	if got.A.InfoHash != "mnopqrstuvwxyz123456" {
		t.Fatalf("Unexpected info_hash: %q", got.A.InfoHash)
	}
}

func TestParseCompactNodes(t *testing.T) {
	nodeID := "0123456789abcdefghij"
	data := []byte(nodeID)
	data = append(data, 1, 2, 3, 4, 0x1A, 0xE1)

	nodes := parseCompactNodes(string(data))
	if len(nodes) != 1 {
		t.Fatalf("Expected 1 node, got %d", len(nodes))
	}
	if string(nodes[0].id[:]) != nodeID {
		t.Fatalf("Unexpected node id: %x", nodes[0].id)
	}
	if nodes[0].addr.IP.String() != "1.2.3.4" || nodes[0].addr.Port != 6881 {
		t.Fatalf("Unexpected node addr: %s:%d", nodes[0].addr.IP, nodes[0].addr.Port)
	}

	// Empty nodes field returns nil
	if parseCompactNodes("") != nil {
		t.Fatalf("Expected nil for empty nodes")
	}
}

func TestParseCompactPeers(t *testing.T) {
	peer := []byte{5, 6, 7, 8, 0x1F, 0x90}
	peers := parseCompactPeers([]string{string(peer)})
	if len(peers) != 1 {
		t.Fatalf("Expected 1 peer, got %d", len(peers))
	}
	if peers[0].IP.String() != "5.6.7.8" || peers[0].Port != 8080 {
		t.Fatalf("Unexpected peer: %s:%d", peers[0].IP, peers[0].Port)
	}

	// Empty values returns nil
	if parseCompactPeers(nil) != nil {
		t.Fatalf("Expected nil for empty values")
	}
}

func TestMergePeers(t *testing.T) {
	peerA := []Peer{{IP: []byte{1, 2, 3, 4}, Port: 100}}
	peerB := []Peer{{IP: []byte{1, 2, 3, 4}, Port: 100}, {IP: []byte{5, 6, 7, 8}, Port: 200}}

	merged := mergePeers(peerA, peerB)
	if len(merged) != 2 {
		t.Fatalf("Expected 2 unique peers, got %d", len(merged))
	}
}
