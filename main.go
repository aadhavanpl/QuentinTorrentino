package main

import (
	"flag"
	"log"

	"github.com/aadhavanpl/quentin-torrentino/torrent"
)

func main() {
	peerAddr := flag.String("peer", "", "Skip tracker discovery and connect directly to this peer (ip:port)")
	flag.Parse()

	args := flag.Args()
	if len(args) < 2 {
		log.Fatal("Usage: quentin-torrentino [-peer ip:port] <torrent-file> <output-path>")
	}
	torrentFilePath := args[0]
	outputPath := args[1]

	torrentFile, err := torrent.ParseTorrentFile(torrentFilePath)
	if err != nil {
		log.Fatal(err)
	}

	peerId, err := torrent.GeneratePeerId()
	if err != nil {
		log.Fatal(err)
	}

	var peers []torrent.Peer
	if *peerAddr != "" {
		peer, err := torrent.ParsePeer(*peerAddr)
		if err != nil {
			log.Fatal(err)
		}
		peers = []torrent.Peer{peer}
		log.Printf("Using peer %s (skipping tracker)\n", peer)
	} else {
		peers, err = torrent.DiscoverPeers(torrentFile, peerId)
		if err != nil {
			log.Fatal(err)
		}
	}

	err = torrent.DownloadFile(torrentFile, peers, peerId, outputPath)
	if err != nil {
		log.Fatal(err)
	}
}
