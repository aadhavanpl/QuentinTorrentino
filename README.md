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

<img width="1103" height="267" alt="Screenshot 2026-12-31 at 7 08 17 PM" src="https://github.com/user-attachments/assets/9e99d7cb-ba32-45e1-86c9-31ddacfbbc2d" />

```bash
make install                              # binary setup
qt                                        # interactive menu
qt file.torrent                           # specific torrent
qt folder                                 # save to a folder
qt -o folder file.torrent

qt -h                                     # show help
qt -debug                                 # show all logs
```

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

## Notes
- In the peer bar, green is connected and red is failed. Most peers failing is normal, since many are offline or unreachable.
- Press Ctrl+C to stop. Run the same command again to resume: existing pieces are verified and only the missing ones are downloaded.
- Colors are turned off if `NO_COLOR` is set. Without a terminal, `qt` prints plain progress lines.
- Not supported: seeding, magnet links, WebSocket (`wss://`) trackers, encrypted connections and IPv6 peer discovery.
