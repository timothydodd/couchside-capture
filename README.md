# couchside-capture

Shows a web page as a live HLS stream, encoding only while someone is
watching. Made for [Couchside](https://github.com/timothydodd/couchside)'s
stream channels, where it turns a WeatherStar 4000 recreation
([ws4kp](https://github.com/netbymatt/ws4kp)) into a 1990s-style weather
channel, but it captures any page.

## How it works

- A headless Chromium opens the page once. Between viewers it's **frozen**
  (its processes are stopped), so it holds its memory but uses no CPU.
- The first request for `/stream.m3u8` wakes it and starts one ffmpeg, which
  encodes the tab's frames to H.264 HLS with your music (or silence) under
  them. The first segment is ready in about three seconds.
- A minute after the last request, ffmpeg stops and the page freezes again. A
  page that slept for more than ten minutes is reloaded on wake, so its data
  is fresh.
- `CAPTURE_MODE=cold` doesn't keep Chromium around at all: nothing runs while
  idle, and the first viewer waits a few seconds longer while it launches.

## Run

```bash
docker run -p 9800:9800 \
  -e CAPTURE_URL='http://ws4kp:8080/?kiosk=true&latLonQuery=Orlando%20International%20Airport%20Orlando%20FL%20USA' \
  ghcr.io/timothydodd/couchside-capture
```

Then play `http://<host>:9800/stream.m3u8`, or add it to Couchside as a
channel: Settings → Live TV → Your channels → New channel → **A stream
address**. `deploy/k3s/weatherstar.yaml` is a ready k3s deployment of ws4kp
plus this.

| Variable | Default | Meaning |
| --- | --- | --- |
| `CAPTURE_URL` | required | The page to show (http or https) |
| `CAPTURE_ADDR` | `:9800` | Listen address |
| `CAPTURE_WIDTH` / `CAPTURE_HEIGHT` | `640` / `480` | Picture size |
| `CAPTURE_FPS` | `10` | Frames per second (1 to 30) |
| `CAPTURE_BITRATE_K` | `1500` | Video bitrate, kbit/s |
| `CAPTURE_PRESET` | `superfast` | x264 preset (`ultrafast` to `medium`): lighter is less CPU for a bigger picture |
| `CAPTURE_QUALITY` | `75` | JPEG quality of the frames Chromium hands over (1-100): lower is less work for it |
| `CAPTURE_HWACCEL` | none | `vaapi` encodes on an Intel or AMD GPU through `/dev/dri` (needs the device in the container); falls back to software if the test encode fails |
| `CAPTURE_VAAPI_DEVICE` | `/dev/dri/renderD128` | The render node for `vaapi` |
| `CAPTURE_MUSIC` | none | Folder of audio files (MP3, M4A, Ogg, FLAC, WAV) looped under the picture, shuffled |
| `CAPTURE_IDLE` | `1m` | Stop encoding this long after the last request |
| `CAPTURE_MODE` | `warm` | `warm` keeps the page loaded and frozen; `cold` launches Chromium per viewer |
| `CAPTURE_RELOAD_AFTER` | `10m` | Reload a page that slept longer than this when it wakes |
| `CAPTURE_START_MAX` | `25s` | How long a playlist request waits for the first segment |
| `CAPTURE_CHROME` | found on PATH | Chromium executable |
| `CAPTURE_FFMPEG` | `ffmpeg` | ffmpeg executable |
| `CAPTURE_DIR` | temp dir | Where segments are written |

`GET /health` answers `{"state": "idle" | "starting" | "streaming"}`.

## Notes

- **Capture only what you may restream.** couchside-capture records whatever
  the page shows. Make sure you have the right to capture and rebroadcast it:
  check the site's terms and the copyright in its text, pictures and sound, and
  keep the stream on your own network unless you're sure. It is meant for pages
  like dashboards, weather and clocks, not for paid or DRM-protected video
  services, and it does nothing to get around access controls.
- **Linux only.** Freezing uses SIGSTOP on Chromium's processes.
- **Music is yours to supply.** Nothing is bundled, and you need the rights to
  any music you loop under the picture.
- **ws4kp** is a separate open-source project by its own authors and uses US
  National Weather Service data, so the forecast is US only. Its name, look
  and data are its own; this project only captures the page.
- **Trademarks.** WeatherStar and The Weather Channel are trademarks of their
  owners. couchside-capture is not affiliated with, endorsed by or sponsored
  by The Weather Channel, The Weather Company or the ws4kp authors; ws4kp is
  an independent fan recreation.
- Chromium runs with `--no-sandbox`, as containers without user namespaces
  need. Point it only at pages you trust.

## CPU

While someone is watching, a 640×480 forecast costs about a third of one core
on an Intel N100: half of it ffmpeg, a third Chromium drawing the page, and
nothing at all while idle. To trim it: `CAPTURE_PRESET=ultrafast` and a lower
`CAPTURE_QUALITY` shave a little; `CAPTURE_FPS=5` halves most of it if the
page has nothing that moves smoothly; `CAPTURE_HWACCEL=vaapi` moves the H.264
encode to the GPU, which needs `/dev/dri` mounted and, on k3s, a privileged
container with the device's groups (see `deploy/k3s/weatherstar.yaml`).

## Build

```bash
go build ./cmd/capture
CAPTURE_URL=https://example.com CAPTURE_CHROME=/usr/bin/google-chrome ./capture
```

Tests: `go test ./...`. The release workflow publishes a multi-arch image on a
`v*` tag. Both that and every push to `main` (`drydock.yml`) also go to Drydock,
the home release server and registry (`registry.dodd.rocks`, LAN only), as
`couchside-capture:<version>` and `couchside-capture:latest`; those jobs run on
the self-hosted `drydock` runner in the home cluster.

## License

MIT. The programs and Go modules it is built from keep their own licenses:
see THIRD_PARTY_NOTICES.txt (also in the image, under
/usr/share/licenses/couchside-capture).
