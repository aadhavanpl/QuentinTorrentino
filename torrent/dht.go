package torrent

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"

	"github.com/jackpal/bencode-go"
)

// dhtBootstrapNodes are well-known entry points into the Mainline DHT (BEP 5)
var dhtBootstrapNodes = []string{
	"router.bittorrent.com:6881",
	"router.utorrent.com:6881",
	"dht.transmissionbt.com:6881",
	"dht.libtorrent.org:25401",
}

const (
	dhtMaxPeers     = 50
	dhtK            = 8
	dhtQueryTimeout = 2 * time.Second
)

// dhtNode is a node in the DHT network
type dhtNode struct {
	id   [20]byte
	addr *net.UDPAddr
}

// krpcMessage is a bencoded KRPC message (BEP 5)
type krpcMessage struct {
	T string     `bencode:"t"`
	Y string     `bencode:"y"`
	Q string     `bencode:"q"`
	A krpcArgs   `bencode:"a"`
	R krpcResult `bencode:"r"`
}

type krpcArgs struct {
	ID       string `bencode:"id"`
	Target   string `bencode:"target"`
	InfoHash string `bencode:"info_hash"`
}

type krpcResult struct {
	ID     string   `bencode:"id"`
	Nodes  string   `bencode:"nodes"`
	Values []string `bencode:"values"`
	Token  string   `bencode:"token"`
}

// dhtClient crawls the DHT to find peers for an infohash
type dhtClient struct {
	conn      *net.UDPConn
	nodeID    [20]byte
	timeout   time.Duration
	pending   map[string]chan krpcMessage
	pendingMu sync.Mutex
}

// FindPeersDHT discovers peers for the given infohash via the Mainline DHT
func FindPeersDHT(infoHash [20]byte) ([]Peer, error) {
	client := &dhtClient{
		nodeID:  randomNodeID(),
		timeout: 15 * time.Second,
		pending: map[string]chan krpcMessage{},
	}

	conn, err := net.ListenUDP("udp", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	client.conn = conn
	client.startReader()

	return client.find(infoHash)
}

// startReader owns the socket, routing each response to its pending query
func (d *dhtClient) startReader() {
	go func() {
		buf := make([]byte, 8192)
		for {
			n, _, err := d.conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var resp krpcMessage
			if err := unmarshalDHT(buf[:n], &resp); err != nil {
				continue
			}
			d.pendingMu.Lock()
			ch := d.pending[resp.T]
			d.pendingMu.Unlock()
			if ch != nil {
				select {
				case ch <- resp:
				default:
				}
			}
		}
	}()
}

// find crawls the DHT until it collects peers or the timeout expires
func (d *dhtClient) find(infoHash [20]byte) ([]Peer, error) {
	deadline := time.Now().Add(d.timeout)

	routes := map[string]*dhtNode{}
	queried := map[string]bool{}
	peers := []Peer{}
	peerSeen := map[string]bool{}

	// Bootstrap by asking well-known nodes for nodes close to the infohash
	bootstrapNodes := make([]*dhtNode, 0, len(dhtBootstrapNodes))
	for _, host := range dhtBootstrapNodes {
		addr, err := net.ResolveUDPAddr("udp", host)
		if err != nil {
			continue
		}
		bootstrapNodes = append(bootstrapNodes, &dhtNode{addr: addr})
	}
	for _, nodes := range d.parallelFindNode(bootstrapNodes, infoHash) {
		for _, n := range nodes {
			routes[string(n.id[:])] = n
		}
	}

	if len(routes) == 0 {
		return nil, fmt.Errorf("could not reach any DHT bootstrap node")
	}

	// Iteratively query the closest known nodes with get_peers in parallel
	for time.Now().Before(deadline) && len(peers) < dhtMaxPeers {
		closest := sortedClosest(routes, infoHash)
		round := []*dhtNode{}
		for _, n := range closest {
			if !queried[string(n.id[:])] {
				round = append(round, n)
			}
			if len(round) >= dhtK {
				break
			}
		}
		if len(round) == 0 {
			break
		}
		for _, n := range round {
			queried[string(n.id[:])] = true
		}

		foundNew := false
		for _, res := range d.parallelGetPeers(round, infoHash) {
			for _, n := range res.nodes {
				if _, ok := routes[string(n.id[:])]; !ok {
					routes[string(n.id[:])] = n
					foundNew = true
				}
			}
			for _, p := range res.peers {
				key := p.String()
				if !peerSeen[key] {
					peerSeen[key] = true
					peers = append(peers, p)
					foundNew = true
				}
			}
		}

		// A round that found nothing new means we've exhausted the neighborhood
		if !foundNew {
			break
		}
	}

	if len(peers) == 0 {
		return nil, fmt.Errorf("DHT found no peers for this infohash")
	}

	logf("dht", "found %d peers", len(peers))
	return peers, nil
}

type getPeersResult struct {
	nodes []*dhtNode
	peers []Peer
}

// parallelFindNode queries several nodes concurrently
func (d *dhtClient) parallelFindNode(nodes []*dhtNode, target [20]byte) [][]*dhtNode {
	results := make([][]*dhtNode, len(nodes))
	var wg sync.WaitGroup
	for i, node := range nodes {
		wg.Add(1)
		go func(i int, node *dhtNode) {
			defer wg.Done()
			found, err := d.findNode(node.addr, target)
			if err != nil {
				return
			}
			results[i] = found
		}(i, node)
	}
	wg.Wait()
	return results
}

// parallelGetPeers queries several nodes concurrently
func (d *dhtClient) parallelGetPeers(nodes []*dhtNode, infoHash [20]byte) []getPeersResult {
	results := make([]getPeersResult, len(nodes))
	var wg sync.WaitGroup
	for i, node := range nodes {
		wg.Add(1)
		go func(i int, node *dhtNode) {
			defer wg.Done()
			found, values, err := d.getPeers(node.addr, infoHash)
			if err != nil {
				return
			}
			results[i] = getPeersResult{nodes: found, peers: values}
		}(i, node)
	}
	wg.Wait()
	return results
}

// findNode asks a node for the nodes it knows closest to target
func (d *dhtClient) findNode(addr *net.UDPAddr, target [20]byte) ([]*dhtNode, error) {
	res, err := d.krpcQuery(addr, "find_node", krpcArgs{
		ID:     string(d.nodeID[:]),
		Target: string(target[:]),
	})
	if err != nil {
		return nil, err
	}
	return parseCompactNodes(res.Nodes), nil
}

// getPeers asks a node for peers of infoHash, also returning closer nodes
func (d *dhtClient) getPeers(addr *net.UDPAddr, infoHash [20]byte) ([]*dhtNode, []Peer, error) {
	res, err := d.krpcQuery(addr, "get_peers", krpcArgs{
		ID:       string(d.nodeID[:]),
		InfoHash: string(infoHash[:]),
	})
	if err != nil {
		return nil, nil, err
	}
	return parseCompactNodes(res.Nodes), parseCompactPeers(res.Values), nil
}

// krpcQuery sends a query and waits for the matching response
func (d *dhtClient) krpcQuery(addr *net.UDPAddr, query string, args krpcArgs) (krpcResult, error) {
	tx := randomTransactionID()
	ch := make(chan krpcMessage, 1)

	d.pendingMu.Lock()
	d.pending[tx] = ch
	d.pendingMu.Unlock()
	defer func() {
		d.pendingMu.Lock()
		delete(d.pending, tx)
		d.pendingMu.Unlock()
	}()

	payload, err := marshalDHT(krpcMessage{T: tx, Y: "q", Q: query, A: args})
	if err != nil {
		return krpcResult{}, err
	}
	if _, err := d.conn.WriteToUDP(payload, addr); err != nil {
		return krpcResult{}, err
	}

	select {
	case resp := <-ch:
		if resp.Y != "r" {
			return krpcResult{}, fmt.Errorf("DHT node returned %q", resp.Y)
		}
		return resp.R, nil
	case <-time.After(dhtQueryTimeout):
		return krpcResult{}, fmt.Errorf("DHT query timed out")
	}
}

func marshalDHT(msg krpcMessage) ([]byte, error) {
	buf := bytes.Buffer{}
	if err := bencode.Marshal(&buf, msg); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unmarshalDHT(data []byte, msg *krpcMessage) error {
	return bencode.Unmarshal(bytes.NewReader(data), msg)
}

// parseCompactNodes parses the "nodes" field (26 bytes per node) of a response
func parseCompactNodes(nodesStr string) []*dhtNode {
	data := []byte(nodesStr)
	if len(data) == 0 {
		return nil
	}
	const nodeSize = 26 // 20-byte id + 4-byte IP + 2-byte port
	nodes := []*dhtNode{}
	for i := 0; i+nodeSize <= len(data); i += nodeSize {
		var id [20]byte
		copy(id[:], data[i:i+20])
		ip := net.IP(data[i+20 : i+24])
		port := binary.BigEndian.Uint16(data[i+24 : i+26])
		nodes = append(nodes, &dhtNode{
			id:   id,
			addr: &net.UDPAddr{IP: ip, Port: int(port)},
		})
	}
	return nodes
}

// parseCompactPeers parses the "values" field (6 bytes per peer) of a response
func parseCompactPeers(values []string) []Peer {
	if len(values) == 0 {
		return nil
	}
	peers := []Peer{}
	for _, v := range values {
		data := []byte(v)
		if len(data) != 6 {
			continue
		}
		peers = append(peers, Peer{
			IP:   net.IP(data[0:4]),
			Port: binary.BigEndian.Uint16(data[4:6]),
		})
	}
	return peers
}

// sortedClosest returns all known nodes ordered by XOR distance to target
func sortedClosest(routes map[string]*dhtNode, target [20]byte) []*dhtNode {
	nodes := make([]*dhtNode, 0, len(routes))
	for _, n := range routes {
		nodes = append(nodes, n)
	}
	dist := make(map[[20]byte][20]byte, len(nodes))
	sort.Slice(nodes, func(i, j int) bool {
		di, ok := dist[nodes[i].id]
		if !ok {
			di = xorDistance(nodes[i].id, target)
			dist[nodes[i].id] = di
		}
		dj, ok := dist[nodes[j].id]
		if !ok {
			dj = xorDistance(nodes[j].id, target)
			dist[nodes[j].id] = dj
		}
		return bytes.Compare(di[:], dj[:]) < 0
	})
	return nodes
}

func xorDistance(a, b [20]byte) [20]byte {
	var d [20]byte
	for i := range d {
		d[i] = a[i] ^ b[i]
	}
	return d
}

func randomNodeID() [20]byte {
	var id [20]byte
	_, _ = rand.Read(id[:])
	return id
}

func randomTransactionID() string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return string(b[:])
}

// DiscoverPeers finds peers via trackers, supplementing with DHT
func DiscoverPeers(torrentFile TorrentFile, peerId [20]byte, stats *Stats) ([]Peer, error) {
	peers, err := RequestPeers(torrentFile, peerId, stats)
	if err != nil {
		logf("tracker", "%v", err)
		peers = []Peer{}
	}

	dhtPeers, dhtErr := FindPeersDHT(torrentFile.InfoHash)
	if dhtErr != nil {
		logf("dht", "%v", dhtErr)
	} else {
		peers = mergePeers(peers, dhtPeers)
		stats.PeersFound.Store(int64(len(peers)))
	}

	if len(peers) == 0 {
		return nil, fmt.Errorf("no peers found via trackers or DHT")
	}

	return peers, nil
}

// mergePeers unions peer lists, deduplicating by ip:port
func mergePeers(groups ...[]Peer) []Peer {
	seen := map[string]bool{}
	merged := []Peer{}
	for _, group := range groups {
		for _, p := range group {
			key := p.String()
			if !seen[key] {
				seen[key] = true
				merged = append(merged, p)
			}
		}
	}
	return merged
}
