package torrent

import (
	"crypto/sha1"
	"os"
	"path/filepath"
	"testing"
)

func TestInfoHashFromRawBytes(t *testing.T) {
	info := "d6:lengthi42e4:name4:test12:piece lengthi16384e6:pieces20:01234567890123456789e"
	torrent := "d8:announce25:http://tracker.example/ae4:info" + info + "ee"

	path := filepath.Join(t.TempDir(), "test.torrent")
	if err := os.WriteFile(path, []byte(torrent), 0o644); err != nil {
		t.Fatal(err)
	}

	tf, err := ParseTorrentFile(path)
	if err != nil {
		t.Fatal(err)
	}

	want := sha1.Sum([]byte(info))
	if tf.InfoHash != want {
		t.Fatalf("infohash mismatch: got %x, want %x", tf.InfoHash, want)
	}
	if tf.Length != 42 {
		t.Fatalf("expected length 42, got %d", tf.Length)
	}
	if tf.Name != "test" {
		t.Fatalf("expected name test, got %q", tf.Name)
	}
	if len(tf.PieceHashes) != 1 {
		t.Fatalf("expected 1 piece, got %d", len(tf.PieceHashes))
	}
}

func TestInfoHashMultiFile(t *testing.T) {
	info := "d5:filesld6:lengthi10e4:pathl4:dirb5:file1eed6:lengthi32e4:pathl4:dirb5:file2eee4:name4:dirb12:piece lengthi16384e6:pieces20:01234567890123456789e"
	torrent := "d4:info" + info + "ee"

	path := filepath.Join(t.TempDir(), "multi.torrent")
	if err := os.WriteFile(path, []byte(torrent), 0o644); err != nil {
		t.Fatal(err)
	}

	tf, err := ParseTorrentFile(path)
	if err != nil {
		t.Fatal(err)
	}

	want := sha1.Sum([]byte(info))
	if tf.InfoHash != want {
		t.Fatalf("infohash mismatch: got %x, want %x", tf.InfoHash, want)
	}
	if tf.Length != 42 {
		t.Fatalf("expected total length 42, got %d", tf.Length)
	}
}

func TestExtractInfoBytes(t *testing.T) {
	if _, err := extractInfoBytes([]byte("i42e")); err == nil {
		t.Fatalf("expected error for non-dict input")
	}
	if _, err := extractInfoBytes([]byte("d4:name4:teste")); err == nil {
		t.Fatalf("expected error for missing info dict")
	}
}

func TestParseTorrentFileRejectsMalformed(t *testing.T) {
	const hash = "01234567890123456789"
	tests := map[string]string{
		"overflowing string length": "d9223372036854775807:ae",
		"overflowing integer":       "d4:infod6:lengthi99999999999999999999e12:piece lengthi4e6:pieces20:" + hash + "ee",
		"negative length":           "d4:infod6:lengthi-5e12:piece lengthi4e6:pieces20:" + hash + "ee",
		"zero piece length":         "d4:infod6:lengthi4e12:piece lengthi0e6:pieces20:" + hash + "ee",
		"partial piece hash":        "d4:infod6:lengthi4e12:piece lengthi4e6:pieces21:" + hash + "xee",
		"too few pieces":            "d4:infod6:lengthi8e12:piece lengthi4e6:pieces20:" + hash + "ee",
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.torrent")
			if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseTorrentFile(path); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
