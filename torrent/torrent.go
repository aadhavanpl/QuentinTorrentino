package torrent

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type TorrentFile struct {
	Announce     string
	AnnounceList [][]string
	Comment      string
	CreationDate int
	InfoHash     [20]byte // SHA-1 produces 20-byte hash
	Name         string
	Length       int         // total length of all files
	Files        []FileEntry // empty for single-file torrents
	PieceLength  int
	PieceHashes  [][20]byte
}

type Torrent struct {
	Peers       []Peer
	PeerID      [20]byte
	InfoHash    [20]byte
	PieceHashes [][20]byte
	PieceLength int
	Length      int
	Files       []FileEntry
	Name        string
	Stats       *Stats                 // optional
	findPeers   func() ([]Peer, error) // used if Peers is empty
	timeout     time.Duration          // defaultTimeout if zero
}

type Peer struct {
	IP   net.IP // 4 butes
	Port uint16 // 2 bytes - Big-endian
}

func (p Peer) String() string {
	return net.JoinHostPort(p.IP.String(), strconv.Itoa(int(p.Port)))
}

// ParsePeer parses an ip:port address into a Peer
func ParsePeer(addr string) (Peer, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return Peer{}, err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return Peer{}, fmt.Errorf("Invalid IP address %q", host)
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return Peer{}, err
	}
	return Peer{IP: ip, Port: uint16(port)}, nil
}

const PORT = 6000

// extractInfoBytes returns the raw bencoded bytes of the top-level "info" dict.
// The infohash must be computed over these exact bytes, so they can't be
// reconstructed by re-marshaling a partially-parsed struct.
func extractInfoBytes(data []byte) ([]byte, error) {
	if len(data) == 0 || data[0] != 'd' {
		return nil, fmt.Errorf("torrent file must be a bencoded dict")
	}
	i := 1
	for i < len(data) && data[i] != 'e' {
		key, next, err := parseBencodeString(data, i)
		if err != nil {
			return nil, err
		}
		i = next
		if string(key) == "info" {
			start := i
			end, err := skipBencodeValue(data, i)
			if err != nil {
				return nil, err
			}
			return data[start:end], nil
		}
		end, err := skipBencodeValue(data, i)
		if err != nil {
			return nil, err
		}
		i = end
	}
	return nil, fmt.Errorf("torrent file has no info dict")
}

// parseBencodeString parses a bencoded string at i, returning its bytes
func parseBencodeString(data []byte, i int) ([]byte, int, error) {
	j := i
	for j < len(data) && data[j] != ':' {
		if data[j] < '0' || data[j] > '9' {
			return nil, 0, fmt.Errorf("malformed string length at %d", j)
		}
		j++
	}
	if j >= len(data) {
		return nil, 0, fmt.Errorf("malformed string at %d", i)
	}
	length := 0
	for k := i; k < j; k++ {
		length = length*10 + int(data[k]-'0')
		if length > len(data) {
			return nil, 0, fmt.Errorf("string overruns buffer at %d", i)
		}
	}
	start := j + 1
	if start+length > len(data) {
		return nil, 0, fmt.Errorf("string overruns buffer at %d", i)
	}
	return data[start : start+length], start + length, nil
}

// skipBencodeValue returns the index just past the bencoded value at i
func skipBencodeValue(data []byte, i int) (int, error) {
	if i >= len(data) {
		return 0, fmt.Errorf("unexpected end of data")
	}
	switch data[i] {
	case 'i':
		j := i + 1
		for j < len(data) && data[j] != 'e' {
			j++
		}
		if j >= len(data) {
			return 0, fmt.Errorf("malformed integer at %d", i)
		}
		return j + 1, nil
	case 'l':
		j := i + 1
		for j < len(data) && data[j] != 'e' {
			next, err := skipBencodeValue(data, j)
			if err != nil {
				return 0, err
			}
			j = next
		}
		if j >= len(data) {
			return 0, fmt.Errorf("malformed list at %d", i)
		}
		return j + 1, nil
	case 'd':
		j := i + 1
		for j < len(data) && data[j] != 'e' {
			_, next, err := parseBencodeString(data, j)
			if err != nil {
				return 0, err
			}
			j = next
			next, err = skipBencodeValue(data, j)
			if err != nil {
				return 0, err
			}
			j = next
		}
		if j >= len(data) {
			return 0, fmt.Errorf("malformed dict at %d", i)
		}
		return j + 1, nil
	default:
		if data[i] >= '0' && data[i] <= '9' {
			_, next, err := parseBencodeString(data, i)
			return next, err
		}
		return 0, fmt.Errorf("malformed value at %d: %q", i, data[i])
	}
}

// parseBencodeValue parses a bencoded value at i, returning it and the index past it
func parseBencodeValue(data []byte, i int) (interface{}, int, error) {
	if i >= len(data) {
		return nil, 0, fmt.Errorf("unexpected end of data")
	}
	switch data[i] {
	case 'i':
		j := i + 1
		neg := false
		if j < len(data) && data[j] == '-' {
			neg = true
			j++
		}
		val := 0
		for j < len(data) && data[j] != 'e' {
			if data[j] < '0' || data[j] > '9' {
				return nil, 0, fmt.Errorf("malformed integer at %d", i)
			}
			digit := int(data[j] - '0')
			if val > (math.MaxInt-digit)/10 {
				return nil, 0, fmt.Errorf("integer too large at %d", i)
			}
			val = val*10 + digit
			j++
		}
		if j >= len(data) {
			return nil, 0, fmt.Errorf("malformed integer at %d", i)
		}
		if neg {
			val = -val
		}
		return val, j + 1, nil
	case 'l':
		i++
		items := []interface{}{}
		for i < len(data) && data[i] != 'e' {
			item, next, err := parseBencodeValue(data, i)
			if err != nil {
				return nil, 0, err
			}
			items = append(items, item)
			i = next
		}
		if i >= len(data) {
			return nil, 0, fmt.Errorf("malformed list at %d", i)
		}
		return items, i + 1, nil
	case 'd':
		i++
		dict := map[string]interface{}{}
		for i < len(data) && data[i] != 'e' {
			key, next, err := parseBencodeString(data, i)
			if err != nil {
				return nil, 0, err
			}
			i = next
			val, next, err := parseBencodeValue(data, i)
			if err != nil {
				return nil, 0, err
			}
			dict[string(key)] = val
			i = next
		}
		if i >= len(data) {
			return nil, 0, fmt.Errorf("malformed dict at %d", i)
		}
		return dict, i + 1, nil
	default:
		if data[i] >= '0' && data[i] <= '9' {
			s, next, err := parseBencodeString(data, i)
			if err != nil {
				return nil, 0, err
			}
			return string(s), next, nil
		}
		return nil, 0, fmt.Errorf("malformed value at %d: %q", i, data[i])
	}
}

func ParseTorrentFile(torrentFilePath string) (TorrentFile, error) {
	/* read file */
	data, err := os.ReadFile(torrentFilePath)
	if err != nil {
		return TorrentFile{}, err
	}

	/* parse the root dict */
	root, _, err := parseBencodeValue(data, 0)
	if err != nil {
		return TorrentFile{}, err
	}
	torrentDict, ok := root.(map[string]interface{})
	if !ok {
		return TorrentFile{}, fmt.Errorf("torrent file must be a bencoded dict")
	}

	announce, _ := torrentDict["announce"].(string)
	comment, _ := torrentDict["comment"].(string)
	creationDate, _ := torrentDict["creation date"].(int)

	announceList := [][]string{}
	if tiers, ok := torrentDict["announce-list"].([]interface{}); ok {
		for _, tier := range tiers {
			if tierList, ok := tier.([]interface{}); ok {
				trackers := []string{}
				for _, t := range tierList {
					if tracker, ok := t.(string); ok {
						trackers = append(trackers, tracker)
					}
				}
				announceList = append(announceList, trackers)
			}
		}
	}

	/* hash the raw info dict using SHA-1 */
	infoBytes, err := extractInfoBytes(data)
	if err != nil {
		return TorrentFile{}, err
	}
	infoHash := sha1.Sum(infoBytes)

	/* parse the info dict */
	infoValue, _, err := parseBencodeValue(infoBytes, 0)
	if err != nil {
		return TorrentFile{}, err
	}
	info, ok := infoValue.(map[string]interface{})
	if !ok {
		return TorrentFile{}, fmt.Errorf("torrent info must be a dict")
	}

	name, _ := info["name"].(string)
	pieceLength, _ := info["piece length"].(int)
	pieces, _ := info["pieces"].(string)

	length, _ := info["length"].(int)
	entries := []FileEntry{}
	if files, ok := info["files"].([]interface{}); ok {
		length = 0
		seen := map[string]bool{}
		for _, f := range files {
			file, ok := f.(map[string]interface{})
			if !ok {
				return TorrentFile{}, fmt.Errorf("malformed file entry in info")
			}
			fileLength, ok := file["length"].(int)
			if !ok || fileLength < 0 || length+fileLength < 0 {
				return TorrentFile{}, fmt.Errorf("invalid file length in info")
			}
			length += fileLength

			path, err := parseFilePath(file["path"])
			if err != nil {
				return TorrentFile{}, err
			}
			if seen[path] {
				return TorrentFile{}, fmt.Errorf("duplicate file path %q", path)
			}
			seen[path] = true
			entries = append(entries, FileEntry{Path: path, Length: fileLength})
		}
	}

	if length <= 0 || pieceLength <= 0 {
		return TorrentFile{}, fmt.Errorf("invalid length %d or piece length %d", length, pieceLength)
	}

	/* split pieces into [20]byte hashes */
	pieceBytes := []byte(pieces)
	if want := (length-1)/pieceLength + 1; len(pieceBytes)%20 != 0 || len(pieceBytes)/20 != want {
		return TorrentFile{}, fmt.Errorf("expected %d piece hashes, got %d bytes", want, len(pieceBytes))
	}
	numPieces := len(pieceBytes) / 20
	pieceHashes := make([][20]byte, numPieces)
	for i := 0; i < numPieces; i++ {
		copy(pieceHashes[i][:], pieceBytes[i*20:(i+1)*20])
	}

	return TorrentFile{
		Announce:     announce,
		AnnounceList: announceList,
		Comment:      comment,
		CreationDate: creationDate,
		InfoHash:     infoHash,
		Name:         name,
		Length:       length,
		Files:        entries,
		PieceLength:  pieceLength,
		PieceHashes:  pieceHashes,
	}, nil
}

func GeneratePeerId() ([20]byte, error) {
	var peerId [20]byte

	_, err := rand.Read(peerId[:])
	if err != nil {
		return [20]byte{}, err
	}

	return peerId, nil
}

func BuildTrackerUrl(announce string, torrentFile TorrentFile, peerId [20]byte) (string, error) {
	base, err := url.Parse(announce)
	if err != nil {
		return "", err
	}

	params := base.Query() // private trackers keep a passkey here
	params.Set("info_hash", string(torrentFile.InfoHash[:]))
	params.Set("peer_id", string(peerId[:]))
	params.Set("port", strconv.Itoa(int(PORT)))
	params.Set("uploaded", "0")
	params.Set("downloaded", "0")
	params.Set("compact", "1")
	params.Set("left", strconv.Itoa(torrentFile.Length))
	params.Set("event", "started")

	// Not every tracker decodes + as a space in the binary info_hash
	base.RawQuery = strings.ReplaceAll(params.Encode(), "+", "%20")
	return base.String(), nil
}

// RequestPeers queries every tracker in parallel, merging the unique peers it finds
func RequestPeers(torrentFile TorrentFile, peerId [20]byte, stats *Stats) ([]Peer, error) {
	trackers := []string{}
	if torrentFile.Announce != "" {
		trackers = append(trackers, torrentFile.Announce)
	}
	for _, tier := range torrentFile.AnnounceList {
		trackers = append(trackers, tier...)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	peers := []Peer{}
	for _, tracker := range trackers {
		wg.Add(1)
		go func(tracker string) {
			defer wg.Done()
			trackerPeers, err := requestPeersFromTracker(torrentFile, peerId, tracker)
			if err != nil {
				logf("tracker", "%s failed: %v", tracker, err)
				return
			}
			logf("tracker", "%s returned %d peers", tracker, len(trackerPeers))

			mu.Lock()
			defer mu.Unlock()
			peers = mergePeers(peers, trackerPeers)
			stats.PeersFound.Store(int64(len(peers)))
		}(tracker)
	}
	wg.Wait()

	if len(peers) == 0 {
		return nil, fmt.Errorf("All %d tracker(s) failed to return peers", len(trackers))
	}

	logf("tracker", "found %d unique peers across %d trackers", len(peers), len(trackers))
	return peers, nil
}

func requestPeersFromTracker(torrentFile TorrentFile, peerId [20]byte, tracker string) ([]Peer, error) {
	if strings.HasPrefix(tracker, "udp://") {
		return RequestPeersUDP(tracker, torrentFile.InfoHash, peerId, torrentFile.Length)
	}

	trackerUrl, err := BuildTrackerUrl(tracker, torrentFile, peerId)
	if err != nil {
		return nil, err
	}

	return requestPeersHTTP(trackerUrl)
}

func requestPeersHTTP(trackerUrl string) ([]Peer, error) {
	httpClient := &http.Client{Timeout: 10 * time.Second}
	resp, err := httpClient.Get(trackerUrl)
	if err != nil {
		// Leave out the full URL, which is long and may hold a passkey
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	value, _, err := parseBencodeValue(body, 0)
	if err != nil {
		return nil, fmt.Errorf("malformed tracker response (HTTP %d): %w", resp.StatusCode, err)
	}
	response, ok := value.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("malformed tracker response (HTTP %d)", resp.StatusCode)
	}
	if reason, ok := response["failure reason"].(string); ok {
		return nil, fmt.Errorf("tracker refused the request: %s", reason)
	}

	switch peers := response["peers"].(type) {
	case string:
		return ParseTrackerResponse([]byte(peers))
	case []interface{}:
		return parsePeerDicts(peers), nil
	default:
		return nil, fmt.Errorf("tracker response has no peers")
	}
}

// parsePeerDicts parses the non-compact peer list some trackers still send
func parsePeerDicts(dicts []interface{}) []Peer {
	peers := []Peer{}
	for _, d := range dicts {
		dict, _ := d.(map[string]interface{})
		host, _ := dict["ip"].(string)
		port, _ := dict["port"].(int)
		peer, err := ParsePeer(net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			continue
		}
		peers = append(peers, peer)
	}
	return peers
}

func ParseTrackerResponse(peersData []byte) ([]Peer, error) {
	const peerSize = 6

	if len(peersData)%peerSize != 0 {
		return nil, fmt.Errorf("Received malformed peers")
	}

	numPeers := len(peersData) / peerSize
	peers := make([]Peer, numPeers)
	for i := range numPeers {
		offset := i * peerSize
		peers[i].IP = net.IP(peersData[offset : offset+4])
		peers[i].Port = binary.BigEndian.Uint16(peersData[offset+4 : offset+6])
	}
	return peers, nil
}

// OutputPath returns where the torrent is saved inside dir
func (tf TorrentFile) OutputPath(dir string) (string, error) {
	name, err := parseFilePath([]interface{}{tf.Name})
	if err != nil {
		return "", fmt.Errorf("torrent has no usable name: %w", err)
	}
	return filepath.Join(dir, name), nil
}

// DownloadFile downloads the torrent to outputPath, which is a directory if the
// torrent has multiple files. If no peers are given, it discovers them
func DownloadFile(torrentFile TorrentFile, peers []Peer, peerId [20]byte, outputPath string, stats *Stats) error {
	torrent := Torrent{
		Peers:       peers,
		PeerID:      peerId,
		InfoHash:    torrentFile.InfoHash,
		PieceHashes: torrentFile.PieceHashes,
		PieceLength: torrentFile.PieceLength,
		Length:      torrentFile.Length,
		Files:       torrentFile.Files,
		Name:        torrentFile.Name,
		Stats:       stats,
		findPeers: func() ([]Peer, error) {
			return DiscoverPeers(torrentFile, peerId, stats)
		},
	}

	return torrent.DownloadToFile(outputPath)
}
