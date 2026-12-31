package torrent

import (
	"bytes"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fullSeeder(t *testing.T, content []byte, pieceLength int) Peer {
	return startPeer(t, func(conn net.Conn) {
		send(conn, MsgBitfield, bytes.Repeat([]byte{0xFF}, ((len(content)-1)/pieceLength+8)/8)...)
		send(conn, MsgUnchoke)
		serveRequests(conn, content, pieceLength, -1)
	})
}

func TestDownloadMultiFile(t *testing.T) {
	content := testContent(250)
	tor := newTestTorrent(content, 100, fullSeeder(t, content, 100))
	tor.Files = []FileEntry{
		{Path: "a.bin", Length: 30},
		{Path: "empty.txt", Length: 0},
		{Path: filepath.Join("sub", "dir", "b.bin"), Length: 200}, // spans all three pieces
		{Path: "c.bin", Length: 20},
	}

	dir := filepath.Join(t.TempDir(), "out")
	if err := tor.DownloadToFile(dir); err != nil {
		t.Fatal(err)
	}

	offset := 0
	for _, f := range tor.Files {
		got, err := os.ReadFile(filepath.Join(dir, f.Path))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, content[offset:offset+f.Length]) {
			t.Errorf("%s does not match", f.Path)
		}
		offset += f.Length
	}
}

func TestDownloadResumes(t *testing.T) {
	content := testContent(300)
	path := filepath.Join(t.TempDir(), "out.bin")

	// The first peer only has pieces 0 and 2
	partial := startPeer(t, func(conn net.Conn) {
		send(conn, MsgBitfield, 0xA0)
		send(conn, MsgUnchoke)
		serveRequests(conn, content, 100, -1)
	})
	if err := newTestTorrent(content, 100, partial).DownloadToFile(path); err == nil {
		t.Fatal("expected the first download to be incomplete")
	}

	// The second peer only has piece 1, so this fails unless 0 and 2 were kept
	rest := startPeer(t, func(conn net.Conn) {
		send(conn, MsgBitfield, 0x40)
		send(conn, MsgUnchoke)
		serveRequests(conn, content, 100, -1)
	})
	if err := newTestTorrent(content, 100, rest).DownloadToFile(path); err != nil {
		t.Fatal(err)
	}

	// Once complete, no peers are needed
	if err := newTestTorrent(content, 100).DownloadToFile(path); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, content) {
		t.Fatal("resumed content does not match")
	}
}

func TestDownloadRefusesUnrelatedFile(t *testing.T) {
	content := testContent(100)
	for _, size := range []int{1, 101} {
		path := filepath.Join(t.TempDir(), "out.bin")
		existing := bytes.Repeat([]byte("x"), size)
		if err := os.WriteFile(path, existing, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := newTestTorrent(content, 100).DownloadToFile(path); err == nil {
			t.Fatalf("size %d: expected an error", size)
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, existing) {
			t.Fatalf("size %d: existing file was modified", size)
		}
	}
}

func TestDownloadLeavesNothingWithoutPeers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.bin")
	tor := newTestTorrent(testContent(100), 100)
	tor.findPeers = func() ([]Peer, error) { return nil, errors.New("no peers") }
	if err := tor.DownloadToFile(path); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no output file, got %v", err)
	}
}

func TestDownloadReportsStats(t *testing.T) {
	content := testContent(250)
	tor := newTestTorrent(content, 100, fullSeeder(t, content, 100))
	path := filepath.Join(t.TempDir(), "out.bin")
	if err := tor.DownloadToFile(path); err != nil {
		t.Fatal(err)
	}
	if s := tor.Stats; s.BytesDone.Load() != 250 || s.BytesExisting.Load() != 0 || s.PeersTried.Load() != 1 {
		t.Fatalf("unexpected stats: done %d, existing %d, tried %d", s.BytesDone.Load(), s.BytesExisting.Load(), s.PeersTried.Load())
	}

	again := newTestTorrent(content, 100)
	if err := again.DownloadToFile(path); err != nil {
		t.Fatal(err)
	}
	if s := again.Stats; s.BytesDone.Load() != 250 || s.BytesExisting.Load() != 250 {
		t.Fatalf("unexpected stats on rerun: done %d, existing %d", s.BytesDone.Load(), s.BytesExisting.Load())
	}
}

func TestOutputPath(t *testing.T) {
	if got, err := (TorrentFile{Name: "Sintel"}).OutputPath("dir"); err != nil || got != filepath.Join("dir", "Sintel") {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, name := range []string{"", "..", "../evil", "/etc/passwd"} {
		if got, err := (TorrentFile{Name: name}).OutputPath("dir"); err == nil {
			t.Errorf("%q: expected an error, got %q", name, got)
		}
	}
}

func TestParseFilePath(t *testing.T) {
	got, err := parseFilePath([]interface{}{"dir", "file.txt"})
	if err != nil || got != filepath.Join("dir", "file.txt") {
		t.Fatalf("got %q, %v", got, err)
	}

	bad := map[string]interface{}{
		"missing":        nil,
		"empty list":     []interface{}{},
		"empty part":     []interface{}{"dir", ""},
		"parent dir":     []interface{}{"..", "evil"},
		"current dir":    []interface{}{"."},
		"embedded slash": []interface{}{"../../evil"},
		"absolute":       []interface{}{"/etc/passwd"},
		"backslash":      []interface{}{`..\evil`},
		"nul byte":       []interface{}{"a\x00b"},
		"not a string":   []interface{}{1},
	}
	for name, value := range bad {
		if p, err := parseFilePath(value); err == nil {
			t.Errorf("%s: expected an error, got %q", name, p)
		}
	}
}

func TestParseTorrentFileListsFiles(t *testing.T) {
	entry := "d6:lengthi10e4:pathl3:dir5:file1ee"
	parse := func(files string) (TorrentFile, error) {
		path := filepath.Join(t.TempDir(), "multi.torrent")
		data := "d4:infod5:filesl" + files + "e4:name4:test12:piece lengthi16384e6:pieces20:01234567890123456789ee"
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return ParseTorrentFile(path)
	}

	tf, err := parse(entry)
	if err != nil {
		t.Fatal(err)
	}
	want := FileEntry{Path: filepath.Join("dir", "file1"), Length: 10}
	if len(tf.Files) != 1 || tf.Files[0] != want {
		t.Fatalf("unexpected files: %v", tf.Files)
	}
	if _, err := parse(entry + entry); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected a duplicate path error, got %v", err)
	}
}
