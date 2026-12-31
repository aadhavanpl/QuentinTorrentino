package torrent

import (
	"os"
	"testing"
)

// TestFindPeersDHTNetwork is an integration test against the live DHT.
// It's skipped by default; set DHT_NETWORK_TEST=1 to run it.
func TestFindPeersDHTNetwork(t *testing.T) {
	if os.Getenv("DHT_NETWORK_TEST") == "" {
		t.Skip("set DHT_NETWORK_TEST=1 to run live DHT test")
	}

	tf, err := ParseTorrentFile("/tmp/sintel.torrent")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("infohash: %x", tf.InfoHash)
	if tf.InfoHash != sintelInfoHash {
		t.Fatalf("wrong infohash: got %x, want %x", tf.InfoHash, sintelInfoHash)
	}
	peers, err := FindPeersDHT(tf.InfoHash)
	t.Logf("err: %v", err)
	for _, p := range peers {
		t.Logf("peer: %s", p)
	}
	if len(peers) == 0 {
		t.Fatal("no peers found")
	}
}

var sintelInfoHash = [20]byte{0x08, 0xad, 0xa5, 0xa7, 0xa6, 0x18, 0x3a, 0xae, 0x1e, 0x09, 0xd8, 0x31, 0xdf, 0x67, 0x48, 0xd5, 0x66, 0x09, 0x5a, 0x10}
