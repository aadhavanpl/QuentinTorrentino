# Quentin Torrentino

<img width="5120" height="1424" alt="banner" src="https://github.com/user-attachments/assets/9d127b82-3e0f-4288-a8ba-a2fd918469e7" />

<br>
<br>

> A (very) simple BitTorrent client built using GO

## Idea
- Parse the `.torrent` file and extract the metadata & `info_hash`.
- Send an "announce" request with the `info_hash` to the HTTP and UDP trackers to receive a list of peers, and look for more in the DHT.
- Establish a TCP connection and perform the BitTorrent handshake with peers.
- Request file "pieces" from peers (seeding not supported yet).
- Verify each received piece using its SHA-1 hash.
- Write each verified piece to its place in the output file(s).

tl;dr: parse -> connect -> download -> verify -> assemble

## Usage

```bash
make build
./quentin-torrentino <torrent-file> <output-path>
```

- `<output-path>` is the file to write, or the directory to write into if the torrent has multiple files.
- If a download is interrupted, run the same command again to resume. Existing pieces are verified and only the missing ones are downloaded.
- Use `-peer ip:port` to skip the trackers and the DHT, and download from a single peer.

Run the tests with `go test ./...`. Set `DHT_NETWORK_TEST=1` to include the live DHT test, which expects `/tmp/sintel.torrent`.

Not supported: seeding, magnet links, WebSocket (`wss://`) trackers, encrypted connections and IPv6 peer discovery.

## `.torrent` file structure
> Contains the torrent metadata and the information to connect to the trackers, encoded in **Bencode**

### Bencode format

- Strings
  - \<string_len>:\<string>
  - eg. 7:comment
- Integers
  - i\<number>e
  - eg. i2e
- Array
  - l\<items>e
  - eg. l5:helloi3ee -> ["hello", 3]
- Dict
  - d\<items>e
  - eg. d3:byei57ee -> {"bye": 57}

The important contents of the `.torrent` file are the announce url (tracker), and a big binary blob which holds the SHA-1 hashes of all pieces. 

This project uses a [pre-built parser](https://github.com/jackpal/bencode-go).

## BitTorrent specification

- [BEP 3](https://www.bittorrent.org/beps/bep_0003.html): the core protocol
- [BEP 5](https://www.bittorrent.org/beps/bep_0005.html): DHT
- [BEP 15](https://www.bittorrent.org/beps/bep_0015.html): UDP trackers

## Inspiration
[Jesse Li](https://blog.jse.li/)
