# ytsabr

Search and download of YouTube videos, audio and subtitles over SABR, the streaming protocol of the YouTube applications. One static executable for scripts and services: every command prints JSON, and `ytsabr worker` keeps a process open.

- Video up to 4K in H.264, VP9 or AV1. Audio in AAC or Opus. Tracks are never encoded again.
- Dubbed audio by language. Uploaded and automatic subtitles, as files or inside the video.
- Works without an account. Account cookies are used only when a video needs them.
- No Python, Node.js or browser. Requires `ffmpeg`.

## Quick start

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ytsabr ./cmd/ytsabr
./ytsabr doctor
./ytsabr info jNQXAC9IVRw
./ytsabr download --output-dir ./videos jNQXAC9IVRw
```

Requires Go 1.27 or later to build.

## Commands

| Command | Result |
|---|---|
| `info <video>` | Title, author, channel, views, description, keywords, formats, audio languages and subtitles |
| `download <video\|playlist>...` | Video or audio files |
| `subtitles <video\|playlist>...` | Subtitle files |
| `search <text>` | Videos, or playlists with `--playlists` |
| `playlist <playlist>` | Playlist with its videos |
| `worker` | Answers to JSON requests of the standard input |
| `doctor` | State of `ffmpeg`, the cache directory and the cookies |
| `version` | Version and platform |

A target is an identifier or an address. An address with a video and a playlist is the video. Flags go before or after targets, and `ytsabr <command> -h` lists them. Every value after `--` is a target.

```bash
./ytsabr download --max-height 2160 --video-codec av1,vp9 --audio-codec opus aqz-KE-bpKQ
./ytsabr download --audio-only --audio-language pt 0e3GPea1Tyg
./ytsabr download --subtitles en,fr --embed-subtitles --container mkv kXYiU_JCYtU
./ytsabr download --audio-only --search "linkin park numb"
./ytsabr download --audio-only --search "linkin park" --limit 5 --max-duration-seconds 600
./ytsabr download --audio-only --limit 20 "https://www.youtube.com/playlist?list=PL9LkJszkF_Z6bJ82689htd2wch-HVbzCO"
```

### Download flags

| Flag | Default | Description |
|---|---|---|
| `--audio-only` | off | Download only the audio, as `.m4a` or `.opus` |
| `--max-height` | 1080 | Greatest shorter side of the video |
| `--video-codec` | `h264,vp9,av1` | Accepted codecs. Height decides first, then this order |
| `--audio-codec` | `aac,opus` | Accepted codecs in order of preference |
| `--video-itag`, `--audio-itag` | none | Exact formats listed by `info` |
| `--audio-language` | original audio | Language code. `pt` also accepts `pt-BR` |
| `--container` | `auto` | `mp4`, `mkv` or `webm`. `auto` selects by codec |
| `--subtitles` | none | Language codes or `all` |
| `--auto-subtitles` | off | Accept automatic subtitles when there is no uploaded one |
| `--subtitle-format` | `srt` | `srt` or `vtt` |
| `--embed-subtitles` | off | Store subtitles inside the video |
| `--output-dir` | `.` | Directory of the files |
| `--name` | `{title} [{id}]` | File name with `{title}`, `{id}`, `{author}`, `{language}` and `{height}` |
| `--overwrite` | off | Replace existing files |
| `--search` | none | Also use the first videos found by a text, except live streams |
| `--max-duration-seconds` | 0, no limit | Greatest video duration |
| `--limit` | 100, 1 with `--search` | Videos read from each playlist, or found by the search |

`subtitles` accepts the subtitle, output, search, duration and limit flags. `search` also accepts `--max-duration-seconds`: longer videos and live streams are left out of the results. In a download of a known video, a longer duration is the error `ERR_DURATION_LIMIT`. The standard dynamic range is preferred over HDR; an HDR format needs `--video-itag`. Files appear in the output directory only when they are complete.

### Interrupted downloads

A download that fails, reaches its time limit or is stopped keeps its complete segments in a hidden `.ytsabr-partial-*` directory of the output directory. The next download of the same video with the same format flags and output directory continues them, also with another session or the account. When the server does not accept the position, the download starts again in the same operation.

A canceled worker request keeps nothing. Partial content without a new attempt for 24 hours is removed by the next download in the same directory. A process that is killed or loses power keeps nothing to continue.

One video prints one JSON document. More targets, or a playlist, print one line per video in completion order with its `target`, and the exit status is 1 when any of them failed.

### Common configuration

| Flag | Environment variable | Default |
|---|---|---|
| `--cookies` | `YTSABR_COOKIES_PATH` | none |
| `--account` | `YTSABR_ACCOUNT` | `auto` |
| `--cache-dir` | `YTSABR_CACHE_DIR` | `ytsabr` in the user cache directory |
| `--ffmpeg` | `YTSABR_FFMPEG_PATH` | `ffmpeg` |
| `--language`, `--region` | `YTSABR_LANGUAGE`, `YTSABR_REGION` | `en`, `US` |
| `--concurrency` | `YTSABR_MAX_CONCURRENCY` | 4 simultaneous downloads |
| `--timeout-ms` | `YTSABR_TIMEOUT_MS` | 1800000 per download, 0 for none |
| `--shutdown-timeout-ms` | `YTSABR_SHUTDOWN_TIMEOUT_MS` | 10000 |
| `--pretty` | | off, one line per document |

`HTTPS_PROXY` and `NO_PROXY` are accepted.

## Account

`--cookies` reads a Netscape `cookies.txt` file. The file is never changed, the cookies are not saved anywhere else, and they are only sent to `https://www.youtube.com`.

| Policy | Use of the account |
|---|---|
| `auto` | After an anonymous failure that an account can solve: age restriction, private or restricted video, blocked address |
| `always` | Every video. Searches and playlists stay anonymous |
| `never` | None |

`used_account` in the result reports the use. Frequent automated use can make YouTube restrict an account.

## Worker

```bash
./ytsabr worker --concurrency 8
```

```json
{"id":1,"op":"download","target":"jNQXAC9IVRw","output_dir":"/tmp","max_height":720}
```

```json
{"id":1,"ok":true,"data":{"video":{"id":"jNQXAC9IVRw","title":"Me at the zoo","duration_seconds":19},"files":[{"type":"video","path":"/tmp/Me at the zoo [jNQXAC9IVRw].mp4","size_bytes":744413}],"used_account":false}}
```

One request per line, one answer per line in completion order. `id` is returned unchanged and can be any JSON value.

| `op` | Fields |
|---|---|
| `info` | `target` |
| `download` | `target` or `query`, `limit`, `audio_only`, `max_height`, `video_codecs`, `audio_codecs`, `video_itag`, `audio_itag`, `audio_language`, `container`, `subtitles`, `auto_subtitles`, `subtitle_format`, `embed_subtitles`, `output_dir`, `name`, `overwrite`, `max_duration_seconds`, `progress` |
| `subtitles` | `target` or `query`, `limit`, `subtitles`, `auto_subtitles`, `subtitle_format`, `output_dir`, `name`, `overwrite`, `max_duration_seconds` |
| `search` | `query`, `playlists`, `limit` (10), `max_duration_seconds` |
| `playlist` | `target`, `limit` (10) |
| `cancel` | `request_id` |
| `version`, `ping` | |

A field that does not exist or has the wrong type is an error. A field of another `op` is ignored. Codecs and subtitles are JSON lists. `playlist` lists the videos of a playlist, and does not download them.

`download` and `subtitles` accept one video in `target`, or a search text in `query`. Live streams are ignored in the search. Without `limit` they use the first video, and the answer is the same as with `target`. With `limit` they use the first videos, and `data` is a list with the `target`, `ok` and `data` or `error` of each one.

### Progress

A download with `"progress":true` also prints lines with an `event` field before its answer, at most every 500 ms:

```json
{"id":1,"event":"progress","target":"jNQXAC9IVRw","data":{"stage":"downloading","downloaded_bytes":4194304,"total_bytes":54324300}}
```

`stage` is `downloading` and then `joining`, while `ffmpeg` writes the final file. A waiting download prints no line. `downloaded_bytes` starts at the size of the kept content when a download continues, and returns to 0 only when it starts again. `total_bytes` is absent when YouTube does not announce the size.

### Cancellation

```json
{"id":2,"op":"cancel","request_id":1}
```

`request_id` is the `id` of any running or waiting request. The answer has `"canceled":true` when the request was found. The canceled request still receives its own answer: `ERR_CANCELED`, or its result when it ended first. Its incomplete files are removed, and the other requests continue.

### Shutdown

The end of the input lets every request finish. `SIGINT` or `SIGTERM` stops reading and gives running requests the shutdown time; a second signal cancels them. Canceled requests receive `ERR_SHUTTING_DOWN`.

Several processes can share one cache directory.

## Errors

```json
{"ok":false,"error":{"code":"ERR_AGE_RESTRICTED","message":"Sign in to confirm your age"}}
```

| Code | Cause |
|---|---|
| `ERR_INVALID_REQUEST`, `ERR_INVALID_CONFIG` | Invalid command, field, flag or environment variable |
| `ERR_DEPENDENCY_MISSING` | `ffmpeg` was not found. Checked before a download starts |
| `ERR_COOKIES_INVALID` | Cookies file cannot be read or has no YouTube session |
| `ERR_ACCOUNT_REJECTED` | YouTube refused the account for this video, or the cookies ended |
| `ERR_LOGIN_REQUIRED` | YouTube blocked anonymous requests from this address |
| `ERR_PRIVATE_VIDEO` | Video is private |
| `ERR_SESSION_REJECTED` | YouTube requires attestation for every tried session |
| `ERR_AGE_RESTRICTED` | Video requires an account with confirmed age |
| `ERR_NOT_PLAYABLE`, `ERR_VIDEO_UNAVAILABLE` | YouTube refused the content, with its text |
| `ERR_PLAYLIST_UNAVAILABLE` | YouTube refused the playlist, or it has no videos |
| `ERR_LIVE_NOT_SUPPORTED` | Video is a live stream |
| `ERR_DURATION_LIMIT` | Video is longer than `--max-duration-seconds` |
| `ERR_NO_RESULTS` | Search for a download found no video, or none within the limits |
| `ERR_FORMAT_NOT_FOUND`, `ERR_LANGUAGE_NOT_FOUND`, `ERR_SUBTITLE_NOT_FOUND` | Video does not offer the requested track |
| `ERR_OUTPUT_EXISTS` | File exists and `--overwrite` is off |
| `ERR_RATE_LIMITED` | YouTube returned status 429 |
| `ERR_NETWORK_FAILED`, `ERR_REQUEST_FAILED` | Connection failed, or unexpected HTTP status |
| `ERR_RESPONSE_INVALID`, `ERR_PLAYER_SCRIPT` | YouTube changed a response or its player script |
| `ERR_STREAM_FAILED` | Stream failed after the retries |
| `ERR_FFMPEG_FAILED`, `ERR_FILE_IO` | Local failure |
| `ERR_TIMEOUT` | Time limit reached |
| `ERR_CANCELED`, `ERR_SHUTTING_DOWN` | Request canceled, or process stopped |
| `ERR_INTERNAL` | Other failure |

## Architecture

| Package | Responsibility |
|---|---|
| `cmd/ytsabr` | Commands, batch and worker |
| `internal/engine` | Choice of session, address family and account; downloads |
| `internal/youtube` | Requests to YouTube, account signature, search and playlists |
| `internal/sabr` | Streaming protocol, UMP and Protocol Buffers |
| `internal/playerjs` | Extraction and execution of the address function of the player, in a JavaScript engine without access to files or network |
| `internal/media` | Format selection, file names and `ffmpeg` |
| `internal/session` | Saved sessions, shared between processes |
| `internal/config`, `internal/errors` | Options and error codes |

Anonymous requests use a client that needs no player script. Account requests use the mobile web client: its streaming address has an `n` parameter that the player script computes. The script is downloaded once per version, reduced to the needed function and saved in the cache directory.

YouTube limits anonymous requests by address and trusts sessions with previous use more. Up to 3 accepted sessions are saved and reused, IPv6 is tried first, and a blocked session is tried once over the other address family. When every attempt is blocked, the `auto` policy uses the account at once; without an account the operation fails at once. A block never delays or refuses the next operation.

A new session needs some use before YouTube accepts it from a blocked address, and it cannot get it during the block. On hosts with IPv6, the worker therefore prepares its sessions in the background when it starts: it downloads a public video of 19 seconds with each session, without writing it, 3 times in 10 minutes. Sessions that already pass over IPv4 only cost one request each. Requests never wait for the preparation, and `--account always` turns it off.

## Tests

```bash
go vet ./... && go test -race ./...
```

The tests send no request to YouTube.
