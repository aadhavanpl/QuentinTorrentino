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
make install   # puts qt in ~/.local/bin
qt
```

`qt` lists the torrents in the current folder and `~/Downloads`. Pick one with the arrow keys and it downloads into the current folder:

```
Torrent    Sintel   129 MB   11 files
Saving to  ~/Movies/Sintel

Peers      ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━  304 of 304 tried
           32 connected   272 failed

Download   ━━━━━━━━━━━━━━━━━━━━━━━━────────────────  61%
           79 of 129 MB   6.2 MB/s   8s left
```

| Command | |
|---|---|
| `qt file.torrent` | download this torrent |
| `qt folder` | pick from the torrents in this folder |
| `qt -o folder file.torrent` | save to another folder |
| `qt -peer ip:port file.torrent` | skip the trackers and the DHT, and download from a single peer |
| `qt -debug file.torrent` | show all logs above the progress bar |
| `qt -debug file.torrent 2> debug.log` | write the logs to a file instead |
| `qt -h` | show the help |

In the peer bar, green is connected and red is failed. Most peers failing is normal, since many are offline or unreachable.

Press Ctrl+C to stop. Run the same command again to resume: existing pieces are verified and only the missing ones are downloaded.

Colors are turned off if `NO_COLOR` is set. Without a terminal, `qt` prints plain progress lines.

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
