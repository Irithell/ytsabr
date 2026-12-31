<h1 align="center">Architecture and Protocol</h1>

<p align="center">
  <a href="../README.md"><img src="https://img.shields.io/badge/README-1e1e2e?style=flat-square&logo=github&logoColor=cdd6f4" alt="README" /></a>
  <a href="ARCHITECTURE.md"><img src="https://img.shields.io/badge/Architecture-89b4fa?style=flat-square&logo=readthedocs&logoColor=181825" alt="Architecture" /></a>
  <a href="ERROR_CODES.md"><img src="https://img.shields.io/badge/Error_Codes-1e1e2e?style=flat-square&logo=data:image/svg%2bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHdpZHRoPSIyNCIgaGVpZ2h0PSIyNCIgdmlld0JveD0iMCAwIDI0IDI0IiBmaWxsPSJub25lIiBzdHJva2U9IiNmMzhiYTgiIHN0cm9rZS13aWR0aD0iMiIgc3Ryb2tlLWxpbmVjYXA9InJvdW5kIiBzdHJva2UtbGluZWpvaW49InJvdW5kIj48cGF0aCBkPSJNMjIgMTdhMiAyIDAgMCAxLTIgMkg2LjgyOGEyIDIgMCAwIDAtMS40MTQuNTg2bC0yLjIwMiAyLjIwMkEuNzEuNzEgMCAwIDEgMiAyMS4yODZWNWEyIDIgMCAwIDEgMi0yaDE2YTIgMiAwIDAgMSAyIDJ6Ii8+PHBhdGggZD0iTTEyIDE1aC4wMSIvPjxwYXRoIGQ9Ik0xMiA3djQiLz48L3N2Zz4=" alt="Error Codes" /></a>
</p>

---

## Table of Contents

<div align="center">

[![Package Layout](https://img.shields.io/badge/Package_Layout-1e1e2e?style=for-the-badge&labelColor=89b4fa&color=181825)](#package-layout)
[![Download Pipeline](https://img.shields.io/badge/Download_Pipeline-1e1e2e?style=for-the-badge&labelColor=b4befe&color=181825)](#processing-pipeline-download)
[![Access](https://img.shields.io/badge/Access-1e1e2e?style=for-the-badge&labelColor=cba6f7&color=181825)](#access)
[![Streaming Protocol](https://img.shields.io/badge/Streaming_Protocol-1e1e2e?style=for-the-badge&labelColor=a6e3a1&color=181825)](#streaming-protocol)
[![Algorithmic Details](https://img.shields.io/badge/Algorithmic_Details-1e1e2e?style=for-the-badge&labelColor=f9e2af&color=181825)](#algorithmic-details)
[![Cache Directory](https://img.shields.io/badge/Cache_Directory-1e1e2e?style=for-the-badge&labelColor=fab387&color=181825)](#cache-directory)
[![Worker Protocol](https://img.shields.io/badge/Worker_Protocol-1e1e2e?style=for-the-badge&labelColor=f38ba8&color=181825)](#worker-protocol-ytsabr-worker)

</div>

---

Terms such as target, format, segment, session, and client are defined in [Concepts](../README.md#concepts).

## Package Layout

```text
cmd/ytsabr/main.go               CLI command dispatch, flags, batches, and JSON output
cmd/ytsabr/help.go               Command list, general help, and help of each command
cmd/ytsabr/worker.go             Concurrent stdio worker loop, cancellation, and shutdown
cmd/ytsabr/completions.go        Shell completion scripts
internal/config/config.go        Flag/environment loading and limit validation
internal/errors/errors.go        Typed error catalog
internal/engine/engine.go        Session and account selection, info, subtitle selection
internal/engine/download.go      Download and subtitle orchestration, output files
internal/engine/partial.go       Kept segments of interrupted downloads
internal/engine/prepare.go       Background preparation of sessions in the worker
internal/engine/progress.go      Progress reports
internal/engine/timing.go        Stage durations
internal/engine/workspace.go     Working files in a directory or in memory
internal/engine/memory_linux.go  Anonymous memory files (//go:build linux)
internal/engine/memory_other.go  Temporary files (//go:build !linux)
internal/youtube/client.go       HTTP connections, address families, and request encoding
internal/youtube/clients.go      Client data and the changes of --clients-file
internal/youtube/clients.json    Embedded client data
internal/youtube/player.go       Playback data, formats, and subtitles
internal/youtube/account.go      Cookies file and request authorization
internal/youtube/catalog.go      Targets, searches, and playlists
internal/youtube/statistics.go   Public numbers of a video page
internal/youtube/tree.go         Navigation of undocumented JSON responses
internal/sabr/stream.go          Streaming requests, server parts, and segments
internal/sabr/wire.go            Protocol Buffers and UMP encoding
internal/playerjs/extract.go     Extraction of one function from the player script
internal/playerjs/solver.go      Execution of the extracted function
internal/media/choose.go         Format and container selection
internal/media/name.go           File name templates
internal/media/mux.go            Joining of tracks with ffmpeg
internal/session/store.go        Saved sessions with atomic replacement
internal/session/lock_unix.go    Unix flock implementation (//go:build unix)
internal/session/lock_windows.go Windows LockFileEx implementation (//go:build windows)
```

## Processing Pipeline (`download`)

```text
[target or search text]
        │
        ▼  flag validation + ffmpeg lookup + slot (--concurrency)
[saved session | new session | account]
        │
        ▼  playback data: status, details, formats, subtitles, streaming address
[duration limit] ──► [format selection] ──► [subtitle selection] ──► [existing files]
        │
        ├──► [subtitle files]
        │
        ▼  streaming address, rewritten by the player script when the client needs it
[SABR requests] ──► [UMP parts] ──► [segments in order]
        │                                 │
        │                                 ├──► video track
        │                                 └──► audio track
        ▼  size of every track compared with the announced size
[ffmpeg -c copy]
        │
        ▼
[atomic rename to --output-dir | content in memory] ──► [result JSON]
```

Every check that depends only on the request runs before the first request to YouTube. Every check that depends on the video runs before the transfer. When the main file is reused, the streaming and `ffmpeg` stages are omitted.

Batch mode (several targets or a playlist) reuses one `Engine`, so sessions, connections, and the player script are loaded once. `--concurrency` goroutines download the videos, and results are written as JSON Lines in completion order.

## Processing Pipeline (`info`)

`info` sends two requests at the same time: the playback data, through the access described below, and the video page, through the `catalog` client in English. The page provides likes, hype points, comments, subscribers, viewers, and the publication date. Numbers shown as text, such as `25.6M`, are converted to integers.

## Access

`Engine` runs each operation with an access: an anonymous session over one address family, or the account.

```text
[saved session] ──accepted──► result
        │
        ├── ERR_SESSION_REJECTED ──► session discarded ──► next saved or new session
        │
        └── ERR_LOGIN_REQUIRED ──► same session over the other address family
                                        │
                                        └── ERR_LOGIN_REQUIRED ──► next saved session
                                                                        │
                                                                        ▼  none left
                                                      [account by policy] or ERR_LOGIN_REQUIRED
```

1. **Saved sessions:** consecutive operations rotate the saved sessions. A new visitor identifier is requested when no saved session is left to try and none was blocked. One operation tries up to 5 sessions.
2. **Address families:** connections use the IPv6 addresses of a host first, with 250 ms for each one, and then the default route. YouTube limits each address separately, so a blocked saved session is tried once over the other family, and the family that worked is used by the next operations.
3. **No waiting:** a block moves the operation to the next access at once. It does not delay or refuse later operations.
4. **Account:** with the `auto` policy, the account runs the operation after one of the errors listed in [Account](../README.md#account). With `always`, no session is used.
5. **Preparation:** when the worker starts on a host with IPv6 and the policy is not `always`, a background task prepares up to 3 sessions. Each cycle checks every session with one request over IPv4, and downloads a public video of 19 seconds, without writing it, with the sessions that were refused. The task ends when 3 sessions are accepted or after 5 cycles with 5 minutes between them. Requests do not wait for it.

### Account Requests

The cookies file is read once. Lines of other domains and expired cookies are ignored, and at least one of `SAPISID`, `__Secure-1PAPISID`, and `__Secure-3PAPISID` is required. Each request to `https://www.youtube.com` carries the cookies and an `Authorization` header with one SHA-1 signature per available cookie, computed from the time, the cookie, and the origin. A signed request to another host fails with `ERR_RESPONSE_INVALID` before it is sent.

### Player Script

The streaming address of a client with `player_script` has an `n` parameter that the player script of YouTube transforms. `playerjs` parses the script, finds the function that builds the address, and keeps only the statements that this function needs. The result is saved in the cache directory by player version and runs in an embedded interpreter without access to files or to the network, with a limit of 10 seconds. A new player version is looked for every 6 hours; a failed check keeps the loaded version.

## Streaming Protocol

SABR (server adaptive bitrate) receives all tracks through one address. The client sends `POST` requests with a Protocol Buffers message that contains the selected formats, the ranges already received, and the player state. The server answers with UMP, a sequence of typed parts:

| Part | Content | Handling |
| :--- | :--- | :--- |
| 20 | Media header | Opens a segment of the track with the same `itag` and tags |
| 21 | Media | Appends content to an open segment |
| 22 | Media end | Compares the size with the header and writes the segment |
| 35 | Next request policy | Saves the playback cookie and the wait before the next request |
| 42 | Format initialization | Provides the format identifier and the number of the last segment |
| 43 | Redirect | Replaces the streaming address |
| 44 | Error | Ends the request with `ERR_STREAM_FAILED` |
| 46 | Player reload | Requests new playback data with the token of the part |
| 57, 59 | Context update and sending policy | Stores the contexts that the next requests repeat |
| 58 | Protection status | Ends the download with `ERR_SESSION_REJECTED` when attestation is required |

Other parts are skipped. Requests repeat until every track has its last segment.

| Limit | Value |
| :--- | :--- |
| Duration of one streaming request | 30 s |
| Consecutive failed requests | 3 retries, after 500, 1000, and 1500 ms |
| Consecutive responses without a new segment | 10 |
| New playback data in one download | 3 |
| Size of one UMP part | 64 MiB |

A new segment resets the counts of failed requests and of responses without segments.

## Algorithmic Details

1. **Segment order:** a segment is written only when it is complete, has the announced size, and follows the last written one. Repeated segments are ignored, and a gap returns `ERR_STREAM_FAILED`, which the next request recovers from the last written segment.
2. **Resume:** the position of each track is its last complete segment, the received range, and the number of bytes. Within an operation, another session or the account continues from it. After a failure, the tracks and a `state.json` file move to `.ytsabr-partial-<id>-<key>`, where the key is a hash of the format flags. The next operation takes the directory with a rename, so one process receives it, and cuts each file to its saved position. A track whose selected format changed starts again. When the server does not accept the position, the tracks start again in the same operation.
3. **Declared capabilities:** the request declares the codec, size, frame rate, bitrate, and dynamic range of the selected video format, so the server offers exactly this format, including the standard range of an HDR video.
4. **Joining without encoding:** `ffmpeg` receives the tracks with `-c copy` and writes the language of each audio and subtitle track. Embedded subtitles are converted to the subtitle format of the container. `mp4` and `m4a` files have their index at the start.
5. **Atomic output:** working files stay in a hidden directory inside the output directory, and each finished file reaches its final path through `os.Rename`.
6. **Files in memory:** on Linux, working files are anonymous memory files that `ffmpeg` opens through `/proc/<pid>/fd`. Other systems use temporary files that are removed at the end. The announced size of the tracks is compared with `--max-memory-mb` before the transfer.
7. **Concurrency limit:** `--concurrency` limits simultaneous downloads with a semaphore, and `timing.waiting_ms` is the time spent waiting for it. In the worker, the other operations share a separate limit of 16, so searches do not wait for downloads.
8. **Error privacy:** network errors name the host without the rest of the address, which can hold session data.

## Cache Directory

| File | Content |
| :--- | :--- |
| `sessions.json` | Up to 3 accepted visitor identifiers |
| `sessions.json.lock` | Lock file for changes of the sessions |
| `player-<version>.json` | Extracted function and signature timestamp of one player version |

The directory is created with mode `0700` and its files with mode `0600`. Changes of the sessions acquire an exclusive lock (`flock` on Unix, `LockFileEx` on Windows), read the file again, write a temporary file, and swap it with `os.Rename`. Every operation reads the current file, so several processes share the sessions. Account cookies are not written to this directory.

## Worker Protocol (`ytsabr worker`)

Line-delimited JSON over `stdin` and `stdout` with a line limit of 1 MiB. Each request runs in its own goroutine, bounded by `--concurrency` for downloads and by 16 for the other operations, with `stdout` writes serialized via a mutex. Responses are written in completion order.

On `stdin` EOF, the worker finishes every already-read request without applying `--shutdown-timeout-ms` and exits 0. On the first `SIGINT` or `SIGTERM`, it stops reading while running requests continue up to `--shutdown-timeout-ms`; a second signal ends this time immediately. Requests that did not finish receive `ERR_SHUTTING_DOWN`, and interrupted downloads keep their complete segments. The exit code is 1 when `stdin` could not be read or `stdout` could not be written, and 0 otherwise.

### Supported Operations

| `op` | Required Fields | Optional Fields |
| :--- | :--- | :--- |
| `info` | `target` | `id` |
| `download` | `target` or `query` | `id`, `limit`, `audio_only`, `max_height`, `video_codecs` (`[]string`), `audio_codecs` (`[]string`), `video_itag`, `audio_itag`, `audio_language`, `container`, `subtitles` (`[]string`), `auto_subtitles`, `subtitle_format`, `embed_subtitles`, `output_dir`, `name`, `overwrite`, `reuse`, `inline`, `max_duration_seconds`, `progress` |
| `subtitles` | `subtitles` (`[]string`) and `target` or `query` | `id`, `limit`, `auto_subtitles`, `subtitle_format`, `output_dir`, `name`, `overwrite`, `reuse`, `inline`, `max_duration_seconds` |
| `search` | `query` | `id`, `playlists`, `limit` (10), `max_duration_seconds` |
| `playlist` | `target` | `id`, `limit` (10) |
| `cancel` | `request_id` | `id` |
| `version` | — | `id` |
| `ping` | — | `id` |

`id` is optional and accepts any JSON value. When present, it is copied unchanged into the response. Each field has the meaning and the default of the CLI flag with the same name. A field that does not exist or has the wrong type produces an `ERR_INVALID_REQUEST` response.

`target` in `download` and `subtitles` is one video. `query` uses the first video of a search that is not a live stream and respects `max_duration_seconds`. With `limit`, `query` uses the first `limit` videos, and `data` is a list with the `target`, `ok`, and `data` or `error` of each one.

### Request and Response Examples

Response examples show a subset of the returned fields.

```json
{"id":"42","op":"search","query":"linkin park numb","limit":3}
{"id":"42","ok":true,"data":[{"id":"kXYiU_JCYtU","title":"Numb (Official Music Video) [4K UPGRADE] – Linkin Park","duration_seconds":188}]}
```

```json
{"id":"43","op":"download","target":"jNQXAC9IVRw","max_height":720,"output_dir":"./videos"}
{"id":"43","ok":true,"data":{"files":[{"type":"video","path":"videos/Me at the zoo [jNQXAC9IVRw].mp4","size_bytes":744413}],"used_account":false}}
```

```json
{"id":"44","op":"download","query":"linkin park","limit":2,"audio_only":true}
{"id":"44","ok":true,"data":[{"ok":true,"target":"kXYiU_JCYtU","data":{}},{"ok":false,"target":"eVTXPUF4Oz4","error":{"code":"ERR_OUTPUT_EXISTS","message":"..."}}]}
```

```json
{"id":"45","op":"info","target":"https://example.com"}
{"id":"45","ok":false,"error":{"code":"ERR_INVALID_REQUEST","message":"target is not a YouTube video or playlist"}}
```

### Files in the Response

```json
{"id":"46","op":"download","target":"kXYiU_JCYtU","audio_only":true,"inline":true}
{"id":"46","ok":true,"data":{"files":[{"type":"audio","name":"Numb [kXYiU_JCYtU].m4a","size_bytes":3028304,"content":"<base64-encoded file>"}]}}
```

`content` is standard Base64 with padding. `inline` cannot be combined with `overwrite` or `reuse`.

### Progress Events

```json
{"id":"47","op":"download","target":"jNQXAC9IVRw","progress":true}
{"id":"47","event":"progress","target":"jNQXAC9IVRw","data":{"stage":"downloading","downloaded_bytes":262144,"total_bytes":742369}}
{"id":"47","event":"progress","target":"jNQXAC9IVRw","data":{"stage":"joining","downloaded_bytes":742369,"total_bytes":742369}}
{"id":"47","ok":true,"data":{}}
```

Lines with an `event` field precede the response of the request, at most one every 500 ms in each stage. `stage` is `downloading` and then `joining`. `downloaded_bytes` starts at the size of the kept segments when a download continues, and returns to 0 only when it starts again. `total_bytes` is omitted when YouTube does not announce the sizes. A download that waits for a slot sends no event.

### Cancellation

```json
{"id":"48","op":"cancel","request_id":"47"}
{"id":"48","ok":true,"data":{"canceled":true}}
{"id":"47","ok":false,"error":{"code":"ERR_CANCELED","message":"operation canceled"}}
```

`canceled` is `true` when a running or waiting request had this `id`, and `false` otherwise. The canceled request still receives its own response: `ERR_CANCELED`, or its result when it finished first. The two responses can arrive in any order. The incomplete files of a canceled download are removed.
