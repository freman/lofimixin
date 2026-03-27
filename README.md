# lofimixin

A self-hosted lofi ambient mixer. Play a shuffled library of local MP3s and layer in one live ambient audio stream from any HTTP source - all mixed in the browser with independent volume controls, a sleep timer, and a live stats page.

![lofimixin UI](main.jpg)

## Background

This has been a couple of years coming. The inspiration was [lofiatc](https://lofiatc.com) - mixing lofi music with live air traffic control audio is a surprisingly good combination. But it turns out the way they were using the ATC media was somewhat abusive. lofimixin is the self-hosted answer: point it at any HTTP audio stream you have legitimate access to, and it handles the rest.

The core idea is the same - but I've gone with proxying a limited number of outbound connections so that 100 people could listen to the same channel but at most only 4 (this is configurable) channels can be opened to upstreams.

This isn't intended to be hosted as a public service, more for just something on the network, mostly because I find it shockingly easy to sleep to it.

## Features

- Shuffled local MP3 playback with smooth cross-fades
- Proxy any number of HTTP audio streams (one upstream connection shared across all clients)
- Independent volume control for lofi tracks and the mix-in channel
- Real-time channel status via SSE; the UI shows which streams are currently live
- Sleep timer with configurable durations and a gentle fade-out; suspends audio and stops streams when done
- Stop button - fades out and suspends playback; click anywhere to resume
- Live stats page at `/stats` showing active channels, client counts, bandwidth, and uptime
- Cap on simultaneous upstream connections (`max_upstreams`) to avoid hammering sources
- Optional forwarding of browser headers to upstreams that require a browser-like User-Agent
- Volume preferences saved in the browser (localStorage, fails gracefully if unavailable)
- Single self-contained binary; no JavaScript build toolchain

## Requirements

- Go 1.26+
- A directory of `.mp3` files
- Access to one or more HTTP audio streams

## Quick start

```bash
cp config.example.yaml config.yaml
# edit config.yaml - set tracks_dir and add your channels
mkdir -p data/tracks
# drop some .mp3 files into data/tracks/
go run ./cmd/server
# open http://localhost:8080
```

## Building

```bash
go build -o lofimixin ./cmd/server
./lofimixin --config config.yaml
```

## Docker

```bash
docker build -t lofimixin .
docker run -p 8080:8080 \
  -v /path/to/config.yaml:/app/config.yaml \
  -v /path/to/tracks:/data/tracks \
  lofimixin
```

## Configuration

Copy `config.example.yaml` and edit to taste. All fields have sensible defaults except `tracks_dir` and at least one channel.

### Server options

| Key | Default | Description |
|---|---|---|
| `listen` | `:8080` | Address to listen on |
| `tracks_dir` | - | Directory of `.mp3` files (required) |
| `client_buffer_bytes` | `524288` | Per-client receive buffer; slow clients beyond this are disconnected |
| `upstream_dial_timeout` | `15s` | Timeout when opening an upstream connection |
| `upstream_idle_timeout` | `30s` | Drop upstream if no data received for this long |
| `log_level` | `info` | `debug`, `info`, `warn`, or `error` |
| `pass_through_headers` | `true` | Forward browser headers (User-Agent, Referer, etc.) to upstreams |
| `max_upstreams` | `4` | Maximum simultaneous upstream connections |
| `headers` | - | Headers sent to every upstream (overrides pass-through, overridden by per-channel headers) |

### Channel options

| Key | Required | Description |
|---|---|---|
| `id` | yes | URL-safe identifier `[a-z0-9_-]`, max 64 chars |
| `name` | yes | Display name shown in the UI |
| `description` | no | Optional tooltip text |
| `upstream_url` | yes | Absolute `http://` or `https://` URL of the audio stream |
| `headers` | no | Fixed headers always sent to this upstream (e.g. auth tokens) |
| `pass_through_headers` | no | Override the global setting for this channel (`true`/`false`) |

Header priority from lowest to highest: browser pass-through headers, global `headers`, per-channel `headers`. A key set at a higher level always wins.

### Example

```yaml
server:
  listen: ":8080"
  tracks_dir: "./data/tracks"
  max_upstreams: 4
  pass_through_headers: true

channels:
  - id: "rain"
    name: "Rain"
    description: "Gentle rain sounds"
    upstream_url: "https://streams.example.org/rain.mp3"

  - id: "private"
    name: "Private feed"
    upstream_url: "http://intranet.example.com/stream.mp3"
    pass_through_headers: false
    headers:
      Authorization: "Bearer secret"
```

## API

| Method | Path | Description |
|---|---|---|
| `GET` | `/` | Frontend UI (mixer) |
| `GET` | `/stats` | Live stats page |
| `GET` | `/tracks` | List available lofi tracks |
| `GET` | `/tracks/:id` | Serve a track (supports range requests) |
| `GET` | `/channels` | List configured channels |
| `GET` | `/stream/:id` | Proxy a channel's upstream stream |
| `GET` | `/events` | SSE stream of channel and stats events |

### SSE events

The `/events` endpoint is used by both the mixer and the stats page. New clients receive current state immediately on connect.

**`channel`** - emitted when an upstream connection opens or closes:

```
event: channel
data: {"id":"rain","active":true}
```

**`stats`** - emitted every 2 seconds while any channel is active:

```
event: stats
data: {"channels":[{"id":"rain","name":"Rain","clients":3,"bytes_received":204800,"bytes_per_sec":4096.0,"connected_secs":42}]}
```

## Credits

The polish that turned this from my original proof-of-concept, eh it works well enough for me, into something releasable was done with [Claude](https://claude.ai) (Anthropic) - thanks for helping with the bits I hate (mostly UI, and a huge refactor)