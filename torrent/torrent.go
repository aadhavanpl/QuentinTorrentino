package torrent

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/jackpal/bencode-go"
)

type TorrentFile struct {
	Announce     string
	AnnounceList [][]string
	Comment      string
	CreationDate int
	InfoHash     [20]byte // SHA-1 produces 20-byte hash
	Name         string
	Length       int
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
	Name        string
}

type BencodeTrackerResponse struct {
	Interval int    `bencode:"interval"`
	Peers    string `bencode:"peers"`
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
	port, err := strconv.Atoi(portStr)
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
			val = val*10 + int(data[j]-'0')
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
	if files, ok := info["files"].([]interface{}); ok {
		length = 0
		for _, f := range files {
			file, ok := f.(map[string]interface{})
			if !ok {
				return TorrentFile{}, fmt.Errorf("malformed file entry in info")
			}
			if fileLength, ok := file["length"].(int); ok {
				length += fileLength
			}
		}
	}

	/* split pieces into [20]byte hashes */
	pieceBytes := []byte(pieces)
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

	params := url.Values{
		"info_hash":  []string{string(torrentFile.InfoHash[:])},
		"peer_id":    []string{string(peerId[:])},
		"port":       []string{strconv.Itoa(int(PORT))},
		"uploaded":   []string{"0"},
		"downloaded": []string{"0"},
		"compact":    []string{"1"},
		"left":       []string{strconv.Itoa(torrentFile.Length)},
		"event":      []string{"started"},
	}

	base.RawQuery = params.Encode()
	return base.String(), nil
}

// RequestPeers queries every tracker in parallel, merging the unique peers it finds
func RequestPeers(torrentFile TorrentFile, peerId [20]byte) ([]Peer, error) {
	trackers := []string{}
	if torrentFile.Announce != "" {
		trackers = append(trackers, torrentFile.Announce)
	}
	for _, tier := range torrentFile.AnnounceList {
		trackers = append(trackers, tier...)
	}

	var wg sync.WaitGroup
	peersCh := make(chan []Peer, len(trackers))
	for _, tracker := range trackers {
		wg.Add(1)
		go func(tracker string) {
			defer wg.Done()
			trackerPeers, err := requestPeersFromTracker(torrentFile, peerId, tracker)
			if err != nil {
				log.Printf("Tracker %s failed: %v\n", tracker, err)
				return
			}
			peersCh <- trackerPeers
		}(tracker)
	}
	wg.Wait()
	close(peersCh)

	peers := []Peer{}
	seen := map[string]bool{}
	for trackerPeers := range peersCh {
		for _, p := range trackerPeers {
			key := p.String()
			if !seen[key] {
				seen[key] = true
				peers = append(peers, p)
			}
		}
	}

	if len(peers) == 0 {
		return nil, fmt.Errorf("All %d tracker(s) failed to return peers", len(trackers))
	}

	log.Printf("Discovered %d unique peer(s) across %d tracker(s)\n", len(peers), len(trackers))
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
	httpClient := &http.Client{}
	resp, err := httpClient.Get(trackerUrl)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	trackerResponse := BencodeTrackerResponse{}
	err = bencode.Unmarshal(resp.Body, &trackerResponse)
	if err != nil {
		return nil, err
	}

	return ParseTrackerResponse([]byte(trackerResponse.Peers))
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

func DownloadFile(torrentFile TorrentFile, peers []Peer, peerId [20]byte, outputPath string) error {
	torrent := Torrent{
		Peers:       peers,
		PeerID:      peerId,
		InfoHash:    torrentFile.InfoHash,
		PieceHashes: torrentFile.PieceHashes,
		PieceLength: torrentFile.PieceLength,
		Length:      torrentFile.Length,
		Name:        torrentFile.Name,
	}

	return torrent.DownloadToFile(outputPath)
}
