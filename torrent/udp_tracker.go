package torrent

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"net/url"
	"time"
)

const (
	udpProtocolID            = 0x41727101980
	udpActionConnect         = 0
	udpActionAnnounce        = 1
	udpNumWant        uint32 = 0xFFFFFFFF // -1: ask for the default number of peers
)

// RequestPeersUDP announces to a UDP tracker (BEP 15) and parses the peer list
func RequestPeersUDP(trackerUrl string, infoHash, peerID [20]byte, left int) ([]Peer, error) {
	u, err := url.Parse(trackerUrl)
	if err != nil {
		return nil, err
	}

	conn, err := net.DialTimeout("udp", u.Host, 3*time.Second)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	connectionID, err := udpConnect(conn)
	if err != nil {
		return nil, err
	}

	return udpAnnounce(conn, connectionID, infoHash, peerID, left)
}

// udpConnect performs the connect handshake and returns the connection ID
func udpConnect(conn net.Conn) (uint64, error) {
	transactionID := randomUint32()

	req := make([]byte, 16)
	binary.BigEndian.PutUint64(req[0:8], udpProtocolID)
	binary.BigEndian.PutUint32(req[8:12], udpActionConnect)
	binary.BigEndian.PutUint32(req[12:16], transactionID)

	if err := sendUDPMessage(conn, req); err != nil {
		return 0, err
	}

	res, err := recvUDPMessage(conn)
	if err != nil {
		return 0, err
	}

	if len(res) < 16 {
		return 0, fmt.Errorf("Malformed connect response")
	}
	if action := binary.BigEndian.Uint32(res[0:4]); action != udpActionConnect {
		return 0, fmt.Errorf("Unexpected action %d in connect response", action)
	}
	if tx := binary.BigEndian.Uint32(res[4:8]); tx != transactionID {
		return 0, fmt.Errorf("Transaction ID mismatch in connect response")
	}

	return binary.BigEndian.Uint64(res[8:16]), nil
}

// udpAnnounce requests the peer list for the torrent
func udpAnnounce(conn net.Conn, connectionID uint64, infoHash, peerID [20]byte, left int) ([]Peer, error) {
	transactionID := randomUint32()

	req := make([]byte, 98)
	binary.BigEndian.PutUint64(req[0:8], connectionID)
	binary.BigEndian.PutUint32(req[8:12], udpActionAnnounce)
	binary.BigEndian.PutUint32(req[12:16], transactionID)
	copy(req[16:36], infoHash[:])
	copy(req[36:56], peerID[:])
	binary.BigEndian.PutUint64(req[56:64], 0)              // downloaded
	binary.BigEndian.PutUint64(req[64:72], uint64(left))   // left
	binary.BigEndian.PutUint64(req[72:80], 0)              // uploaded
	binary.BigEndian.PutUint32(req[80:84], 1)              // event: started
	binary.BigEndian.PutUint32(req[84:88], 0)              // IP address: default
	binary.BigEndian.PutUint32(req[88:92], randomUint32()) // key
	binary.BigEndian.PutUint32(req[92:96], udpNumWant)     // num_want: default
	binary.BigEndian.PutUint16(req[96:98], uint16(PORT))   // port

	if err := sendUDPMessage(conn, req); err != nil {
		return nil, err
	}

	res, err := recvUDPMessage(conn)
	if err != nil {
		return nil, err
	}

	if len(res) < 20 {
		return nil, fmt.Errorf("Malformed announce response")
	}
	if action := binary.BigEndian.Uint32(res[0:4]); action != udpActionAnnounce {
		return nil, fmt.Errorf("Unexpected action %d in announce response", action)
	}
	if tx := binary.BigEndian.Uint32(res[4:8]); tx != transactionID {
		return nil, fmt.Errorf("Transaction ID mismatch in announce response")
	}

	interval := binary.BigEndian.Uint32(res[8:12])
	leechers := binary.BigEndian.Uint32(res[12:16])
	seeders := binary.BigEndian.Uint32(res[16:20])

	peers, err := ParseTrackerResponse(res[20:])
	if err != nil {
		return nil, err
	}
	log.Printf("Tracker returned %d peers (%d seeders, %d leechers, %d interval)\n", len(peers), seeders, leechers, interval)

	return peers, nil
}

func randomUint32() uint32 {
	var buf [4]byte
	_, _ = rand.Read(buf[:])
	return binary.BigEndian.Uint32(buf[:])
}

func sendUDPMessage(conn net.Conn, msg []byte) error {
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, err := conn.Write(msg)
	return err
}

func recvUDPMessage(conn net.Conn) ([]byte, error) {
	buf := make([]byte, 65536)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}
