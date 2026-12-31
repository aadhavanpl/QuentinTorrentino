package torrent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestPeersHTTP(t *testing.T) {
	tests := []struct {
		name, body, peer, errContains string
	}{
		{"compact", "d8:intervali900e5:peers6:\x01\x02\x03\x04\x1A\xE1e", "1.2.3.4:6881", ""},
		{"dictionary", "d5:peersld2:ip7:1.2.3.44:porti6881eeee", "1.2.3.4:6881", ""},
		{"failure reason", "d14:failure reason11:not allowede", "", "not allowed"},
		{"not bencode", "<html>", "", "malformed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			peers, err := requestPeersHTTP(srv.URL)
			if tt.errContains != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errContains) {
					t.Fatalf("expected error containing %q, got %v", tt.errContains, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(peers) != 1 || peers[0].String() != tt.peer {
				t.Fatalf("unexpected peers: %v", peers)
			}
		})
	}
}

func TestBuildTrackerUrl(t *testing.T) {
	tf := TorrentFile{Length: 42}
	tf.InfoHash[0] = ' '
	got, err := BuildTrackerUrl("http://tracker.example/announce?passkey=abc", tf, [20]byte{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "passkey=abc") {
		t.Errorf("existing query was dropped: %s", got)
	}
	if !strings.Contains(got, "info_hash=%20%00") {
		t.Errorf("space in info_hash must be encoded as %%20: %s", got)
	}
}
