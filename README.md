# QuentinTorrentino

[![Version](https://img.shields.io/github/v/release/aadhavanpl/QuentinTorrentino?logo=github&logoColor=white&label=version&color=AA5CC3)](https://github.com/aadhavanpl/QuentinTorrentino/releases/latest)
[![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Linux-00A4DC?logo=gnubash&logoColor=white)](#installation)
[![Go](https://img.shields.io/github/go-mod/go-version/aadhavanpl/QuentinTorrentino?logo=go&logoColor=white&label=go&color=00ADD8)](go.mod)
[![License](https://img.shields.io/github/license/aadhavanpl/QuentinTorrentino?color=E9573F)](LICENSE)

<img width="5120" height="1424" alt="banner" src="https://github.com/user-attachments/assets/9d127b82-3e0f-4288-a8ba-a2fd918469e7" />

<br>
<br>

> A (very) simple BitTorrent client built using GO

## Installation

Works on macOS 13 or newer and Linux, on both Intel and ARM.

**Install via Homebrew**

```bash
brew install aadhavanpl/tap/quentin-torrentino
```

**Or via script**

```bash
curl -fsSL https://raw.githubusercontent.com/aadhavanpl/QuentinTorrentino/master/install.sh | bash
```

**With an AI agent**

Tell your agent:

> Install QuentinTorrentino for me by reading https://github.com/aadhavanpl/QuentinTorrentino/blob/master/README.md

**Manual installation**

```bash
git clone https://github.com/aadhavanpl/QuentinTorrentino.git
cd QuentinTorrentino
make install
```

## Usage
<img width="1103" height="267" alt="Screenshot 2026-12-31 at 7 08 17 PM" src="https://github.com/user-attachments/assets/9e99d7cb-ba32-45e1-86c9-31ddacfbbc2d" />

```bash
qt                                        # interactive menu
qt file.torrent                           # specific torrent
qt folder                                 # pick from the torrents in a folder
qt -o folder file.torrent                 # save to a folder

qt -h                                     # show help
qt -debug                                 # show all logs
```

## Idea
- Parse the `.torrent` file and extract the metadata & `info_hash`.
- Send an "announce" request with the `info_hash` to the HTTP and UDP trackers to receive a list of peers, and look for more in the DHT.
- Establish a TCP connection and perform the BitTorrent handshake with peers.
- Request file "pieces" from peers (seeding not supported yet).
- Verify each received piece using its SHA-1 hash.
- Write each verified piece to its place in the output file(s).

tl;dr: parse -> connect -> download -> verify -> assemble

### `.torrent` file structure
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

### BitTorrent specification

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

## License
[MIT](LICENSE)
