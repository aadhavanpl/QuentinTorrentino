package torrent

import (
	"encoding/binary"
	"net"
	"time"
)

// Client holds the connection and state for a single peer
type Client struct {
	Conn     net.Conn
	Choked   bool
	Bitfield Bitfield
	peer     Peer
	infoHash [20]byte
	peerID   [20]byte
}

// NewClient dials the peer and completes the handshake
func NewClient(peer Peer, peerID, infoHash [20]byte) (*Client, error) {
	conn, err := net.DialTimeout("tcp", peer.String(), 3*time.Second)
	if err != nil {
		return nil, err
	}

	if _, err := CompleteHandshake(conn, infoHash, peerID); err != nil {
		conn.Close()
		return nil, err
	}

	return &Client{
		Conn:     conn,
		Choked:   true,
		peer:     peer,
		infoHash: infoHash,
		peerID:   peerID,
	}, nil
}

// Read reads a message from the peer
func (c *Client) Read() (*Message, error) {
	return ReadMessage(c.Conn)
}

// send writes a message, giving up on peers that stop reading
func (c *Client) send(msg *Message) error {
	c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := c.Conn.Write(msg.Serialize())
	return err
}

// SendRequest sends a request for a block
func (c *Client) SendRequest(index, begin, length int) error {
	return c.send(ParsePieceRequest(index, begin, length))
}

// SendInterested tells the peer we want pieces from it
func (c *Client) SendInterested() error {
	return c.send(&Message{ID: MsgInterested})
}

// SendNotInterested tells the peer we don't want pieces from it
func (c *Client) SendNotInterested() error {
	return c.send(&Message{ID: MsgNotInterested})
}

// SendUnchoke tells the peer it can request pieces from us
func (c *Client) SendUnchoke() error {
	return c.send(&Message{ID: MsgUnchoke})
}

// SendChoke tells the peer it can't request pieces from us
func (c *Client) SendChoke() error {
	return c.send(&Message{ID: MsgChoke})
}

// SendHave tells the peer we have a piece
func (c *Client) SendHave(index int) error {
	msg := Message{ID: MsgHave, Payload: make([]byte, 4)}
	binary.BigEndian.PutUint32(msg.Payload, uint32(index))
	return c.send(&msg)
}
