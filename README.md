<h1 align="center">ytsabr</h1>

<p align="center">
  <a href="https://ffmpeg.org/"><img src="https://img.shields.io/badge/FFmpeg-Stream_copy-007808?style=for-the-badge&logo=ffmpeg&logoColor=white" alt="FFmpeg" /></a>
  <a href="docs/ARCHITECTURE.md#streaming-protocol"><img src="https://img.shields.io/badge/Protocol-SABR_%7C_UMP-4a90e2?style=for-the-badge" alt="SABR and UMP" /></a>
  <a href="#usage"><img src="https://img.shields.io/badge/Interface-CLI_%7C_Worker_JSON-a6e3a1?style=for-the-badge&logo=json&logoColor=181825" alt="CLI and JSON Worker" /></a>
  <a href="#license"><img src="https://img.shields.io/badge/License-MIT-cba6f7?style=for-the-badge" alt="MIT License" /></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Linux-amd64%20%7C%20arm64-1e1e2e?style=flat-square&logo=linux&logoColor=FCC624" alt="Linux" />
  <img src="https://img.shields.io/badge/macOS-arm64%20%7C%20amd64-1e1e2e?style=flat-square&logo=apple&logoColor=white" alt="macOS" />
  <img src="https://img.shields.io/badge/Windows-amd64-1e1e2e?style=flat-square&logo=dotnet&logoColor=0078D6" alt="Windows" />
  <img src="https://img.shields.io/badge/Containers-No_sudo_%7C_Zero_Ports-1e1e2e?style=flat-square&logo=docker&logoColor=2496ED" alt="No sudo containers" />
</p>

<p align="center">
  <b>YouTube search and download CLI and stdio worker over SABR.</b>
</p>

`ytsabr` finds YouTube videos, downloads their video, audio and subtitle tracks, and returns the resulting files and their metadata in JSON.

---

## Table of Contents

<div align="center">

[![Overview](https://img.shields.io/badge/Overview-1e1e2e?style=for-the-badge&labelColor=89b4fa&color=181825)](#overview)
[![Concepts](https://img.shields.io/badge/Concepts-1e1e2e?style=for-the-badge&labelColor=b4befe&color=181825)](#concepts)
[![Quick Start](https://img.shields.io/badge/Quick_Start-1e1e2e?style=for-the-badge&labelColor=cba6f7&color=181825)](#quick-start)
[![Install](https://img.shields.io/badge/Install-1e1e2e?style=for-the-badge&labelColor=a6e3a1&color=181825)](#install)
[![Usage](https://img.shields.io/badge/Usage-1e1e2e?style=for-the-badge&labelColor=f9e2af&color=181825)](#usage)
[![Reading the Results](https://img.shields.io/badge/Reading_the_Results-1e1e2e?style=for-the-badge&labelColor=fab387&color=181825)](#reading-the-results)
[![Output Reference](https://img.shields.io/badge/Output_Reference-1e1e2e?style=for-the-badge&labelColor=f38ba8&color=181825)](#output-reference)
[![Documentation](https://img.shields.io/badge/Documentation-1e1e2e?style=for-the-badge&labelColor=74c7ec&color=181825)](#documentation)
[![Contributing](https://img.shields.io/badge/Contributing-1e1e2e?style=for-the-badge&labelColor=94e2d5&color=181825)](#contributing)
[![License](https://img.shields.io/badge/License-1e1e2e?style=for-the-badge&labelColor=cdd6f4&color=181825)](#license)

</div>

---

## Overview

`ytsabr` requests the playback data of a video, selects one video and one audio format, receives their segments over SABR, and joins them with `ffmpeg` without encoding them again. Every command prints JSON, so it can be called from scripts or kept running as a stdio worker.

Typical uses:

- Downloading a song or a video from a search text, an identifier, or an address.
- Reading the formats, audio languages, subtitles, and public numbers of a video.
- Serving searches and downloads to another process through one persistent worker, with progress and cancellation.

## Concepts

| Term | Meaning |
| :--- | :--- |
| Target | A video or playlist, given as an identifier or an address. An address with both, such as a video opened from a playlist, is the video. |
| Format | One encoded version of a track, identified by its `itag`. |
| Track | The video, the audio, or one subtitle of a video. |
| Segment | A complete part of a track. Downloads continue from the last complete segment. |
| Height | The shorter side of the video, so a vertical video of 720x1280 has height 720. |
| Session | An anonymous visitor identifier that YouTube accepted. Up to 3 are saved in the cache directory. |
| Account | The YouTube cookies given with `--cookies`. |
| Client | The YouTube application that a request identifies itself as. |

## Quick Start

Linux and macOS:

```bash
curl -fsSL https://github.com/Irithell/ytsabr/releases/latest/download/install.sh | bash
ytsabr doctor
ytsabr info jNQXAC9IVRw
ytsabr download --output-dir ./videos jNQXAC9IVRw
```

1. The installer detects your OS and architecture, verifies the SHA-256 checksum, and installs `ytsabr` into `/usr/local/bin` or `~/.local/bin`. Set `YTSABR_INSTALL_DIR` to select another directory. Windows and manual builds are under [Install](#install).
2. `doctor` checks `ffmpeg` and the cache directory. `"ok": true` means that the environment is ready; `ERR_DEPENDENCY_MISSING` means that `ffmpeg` is not in `PATH` ([Prerequisites](#prerequisites)).
3. `info` describes the video: its details, formats, audio languages, and subtitles.
4. `download` writes one file with video and audio, and prints its path in `data.files`. [Reading the Results](#reading-the-results) explains the response.

---

## Install

### Prerequisites

`ffmpeg` in `PATH` or configured via `--ffmpeg` / `YTSABR_FFMPEG_PATH`:

| Platform | Command |
| :--- | :--- |
| ![Debian](https://img.shields.io/badge/Debian%20%2F%20Ubuntu-A81D33?style=flat-square&logo=debian&logoColor=white) | `sudo apt install ffmpeg` |
| ![Arch](https://img.shields.io/badge/Arch_Linux-1793D1?style=flat-square&logo=archlinux&logoColor=white) | `sudo pacman -S ffmpeg` |
| ![Fedora](https://img.shields.io/badge/Fedora-51A2DA?style=flat-square&logo=fedora&logoColor=white) | `sudo dnf install ffmpeg-free` |
| ![Alpine](https://img.shields.io/badge/Alpine_Linux-0D597F?style=flat-square&logo=alpinelinux&logoColor=white) | `apk add --no-cache ffmpeg` |
| ![macOS](https://img.shields.io/badge/macOS-000000?style=flat-square&logo=apple&logoColor=white) | `brew install ffmpeg` |
| ![Windows](https://img.shields.io/badge/Windows-0078D6?style=flat-square&logo=dotnet&logoColor=white) | `winget install Gyan.FFmpeg` |
| ![Container](https://img.shields.io/badge/No_sudo_Container-2496ED?style=flat-square&logo=docker&logoColor=white) | Place a static `ffmpeg` in `./bin/` and pass `--ffmpeg ./bin/ffmpeg` |

### Release Assets

| Platform | Asset |
| :--- | :--- |
| Linux amd64 | `ytsabr-linux-amd64` |
| Linux arm64 | `ytsabr-linux-arm64` |
| macOS arm64 | `ytsabr-darwin-arm64` |
| macOS amd64 | `ytsabr-darwin-amd64` |
| Windows amd64 | `ytsabr-windows-amd64.exe` |

Every release has a `checksums.sha256` file with the SHA-256 checksum of each asset.

### Build

Native build:

```bash
CGO_ENABLED=0 go build -trimpath -o bin/ytsabr ./cmd/ytsabr
```

Build with embedded release metadata (`version`, `commit`, `built_at`):

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=v1.0.0 -X main.commit=$(git rev-parse --short HEAD) -X main.builtAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" -o bin/ytsabr ./cmd/ytsabr
```

Static cross-compilation targets:

```bash
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -o bin/ytsabr-linux-amd64 ./cmd/ytsabr
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -o bin/ytsabr-linux-arm64 ./cmd/ytsabr
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -o bin/ytsabr-darwin-arm64 ./cmd/ytsabr
CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -o bin/ytsabr-darwin-amd64 ./cmd/ytsabr
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o bin/ytsabr-windows-amd64.exe ./cmd/ytsabr
```

---

## Usage

### Synopsis

```text
ytsabr info      [flags] <video>
ytsabr download  [flags] [--search <text>] [<video | playlist>...]
ytsabr subtitles [flags] --subtitles <codes | all> [--search <text>] [<video | playlist>...]
ytsabr search    [flags] [--playlists] [--limit 10] [--max-duration-seconds <n>] <text>
ytsabr playlist  [flags] [--limit 100] <playlist>
ytsabr worker    [flags]
ytsabr doctor    [flags]
ytsabr completions bash|zsh|fish
ytsabr version
ytsabr --version
ytsabr help      [<command>]
```

`ytsabr <command> -h` and `ytsabr help <command>` show the arguments, flags, and examples of a command. Flags go before, between, or after the targets, and every value after `--` is a target. Common flags can also go before the command: `ytsabr --pretty info jNQXAC9IVRw` is the same as `ytsabr info --pretty jNQXAC9IVRw`.

Accepted targets:

| Form | Example |
| :--- | :--- |
| Video identifier | `jNQXAC9IVRw` |
| Video address | `https://www.youtube.com/watch?v=jNQXAC9IVRw`, `https://youtu.be/jNQXAC9IVRw` |
| Short, live, or embedded address | `https://www.youtube.com/shorts/<id>`, `/live/<id>`, `/embed/<id>` |
| Playlist identifier | `PL9LkJszkF_Z6bJ82689htd2wch-HVbzCO` |
| Playlist address | `https://www.youtube.com/playlist?list=PL9LkJszkF_Z6bJ82689htd2wch-HVbzCO` |
| List of a channel | `UU...` (uploads), `UUSH...` (shorts), `UULV...` (live streams) |

Accepted content:

| Content | Commands |
| :--- | :--- |
| Videos, shorts, 360° videos, HDR videos, ended live streams | `info`, `download`, `subtitles` |
| Videos made for children, age-restricted and private videos | `info`, `download`, `subtitles` with an [account](#account) that has access |
| Current live streams | `info` |

### Shell Completions

`ytsabr completions` prints a completion script for commands, flag names, and file paths. Flag names are read from `ytsabr <command> -h` while you type, so they always match the installed version.

```bash
# bash (~/.bashrc)
source <(ytsabr completions bash)
# zsh (~/.zshrc, after compinit)
source <(ytsabr completions zsh)
# fish
ytsabr completions fish > ~/.config/fish/completions/ytsabr.fish
```

### Configuration

Common flags of every command. A flag replaces its environment variable, and the variable replaces the default. `HTTPS_PROXY` and `NO_PROXY` are honored.

| Flag | Environment Variable | Default | Description |
| :--- | :--- | :--- | :--- |
| `--cookies` | `YTSABR_COOKIES_PATH` | — | Path of a Netscape `cookies.txt` file of a YouTube account |
| `--account` | `YTSABR_ACCOUNT` | `auto` | Use of the account: `auto`, `always`, or `never` (see [Account](#account)) |
| `--cache-dir` | `YTSABR_CACHE_DIR` | `ytsabr` in the user cache directory | Directory of the saved sessions and player scripts. Several processes can share it |
| `--clients-file` | `YTSABR_CLIENTS_PATH` | — | JSON file with changes of the YouTube clients (see [YouTube Clients](#youtube-clients)) |
| `--ffmpeg` | `YTSABR_FFMPEG_PATH` | `ffmpeg` | Path of the `ffmpeg` binary |
| `--language` | `YTSABR_LANGUAGE` | `en` | Language of titles and YouTube messages |
| `--region` | `YTSABR_REGION` | `US` | Country of search results |
| `--concurrency` | `YTSABR_MAX_CONCURRENCY` | 4 | Simultaneous downloads. Other downloads wait for a free slot |
| `--max-memory-mb` | `YTSABR_MAX_MEMORY_MB` | 64 | Greatest size in MiB of each download kept in memory |
| `--timeout-ms` | `YTSABR_TIMEOUT_MS` | 1800000 | Time limit of one download after its wait for a slot; 0 disables the limit |
| `--shutdown-timeout-ms` | `YTSABR_SHUTDOWN_TIMEOUT_MS` | 10000 | Time that running worker requests have after `SIGINT` or `SIGTERM`; 0 cancels them at once |
| `--pretty` | — | false | Indent the JSON output, with short objects in one line; ignored in `worker` mode and in outputs with several results |

### Describe a Video

```bash
ytsabr info --pretty jNQXAC9IVRw
```

```json
{
  "ok": true,
  "data": {
    "id": "jNQXAC9IVRw",
    "url": "https://www.youtube.com/watch?v=jNQXAC9IVRw",
    "title": "Me at the zoo",
    "author": "jawed",
    "duration_seconds": 19,
    "thumbnail": "https://i.ytimg.com/vi/jNQXAC9IVRw/mqdefault.jpg",
    "is_live": false,
    "view_count": 453289089,
    "channel_id": "UC4QobU6STFB0P71PMvOGN5A",
    "description": "...",
    "keywords": ["me at the zoo", "jawed karim", "first youtube video"],
    "like_count": 20220209,
    "hype_points": null,
    "comment_count": 10000000,
    "subscriber_count": 6780000,
    "viewer_count": null,
    "published_date": "2005-04-23",
    "formats": [
      {"itag": 133, "type": "video", "codec": "h264", "width": 320, "height": 240, "fps": 15, "bitrate": 183848, "size_bytes": 433081},
      {"itag": 140, "type": "audio", "codec": "aac", "channels": 2, "original": true, "bitrate": 130171, "size_bytes": 309288}
    ],
    "audio_languages": [],
    "subtitles": [
      {"language": "en", "name": "English", "automatic": false},
      {"language": "de", "name": "German", "automatic": false}
    ],
    "used_account": false
  }
}
```

The example is shortened to two formats. `info` requests the playback data and the public numbers at the same time. When only the numbers fail, the video is still described and they are `null`. Every field is in [Output Reference](#output-reference).

### Search

```bash
ytsabr search --limit 1 --max-duration-seconds 600 linkin park numb
ytsabr search --playlists --limit 5 "linkin park"
```

```json
{
  "ok": true,
  "data": [
    {
      "id": "kXYiU_JCYtU",
      "url": "https://www.youtube.com/watch?v=kXYiU_JCYtU",
      "title": "Numb (Official Music Video) [4K UPGRADE] – Linkin Park",
      "author": "Linkin Park",
      "duration_seconds": 188,
      "thumbnail": "https://i.ytimg.com/vi/kXYiU_JCYtU/hq720.jpg",
      "is_live": false,
      "view_count": 2864091357,
      "published_text": "19 years ago"
    }
  ]
}
```

`--limit` is the number of results (default 10); further result pages are requested until it is reached. With `--max-duration-seconds`, longer videos and live streams are left out and do not count toward the limit. `--playlists` returns playlists with `id`, `url`, `title`, `author`, and `thumbnail`. A search without results returns an empty list.

### List a Playlist

```bash
ytsabr playlist --limit 50 PL9LkJszkF_Z6bJ82689htd2wch-HVbzCO
```

`playlist` returns `id`, `url`, `title`, `author`, `thumbnail`, and `videos`, with up to `--limit` videos (default 100). Each entry of `videos` has the fields of a search result; `view_count` is `null`, and `duration_seconds` is 0 for shorts.

### Download

```bash
ytsabr download --max-height 720 --output-dir ./videos jNQXAC9IVRw
ytsabr download --max-height 2160 --video-codec av1,vp9 --audio-codec opus aqz-KE-bpKQ
ytsabr download --audio-only --audio-language pt 0e3GPea1Tyg
ytsabr download --subtitles en,fr --embed-subtitles --container mkv kXYiU_JCYtU
```

```json
{
  "ok": true,
  "data": {
    "video": {
      "id": "jNQXAC9IVRw",
      "url": "https://www.youtube.com/watch?v=jNQXAC9IVRw",
      "title": "Me at the zoo",
      "author": "jawed",
      "duration_seconds": 19,
      "thumbnail": "https://i.ytimg.com/vi/jNQXAC9IVRw/mqdefault.jpg",
      "is_live": false,
      "view_count": 453289089
    },
    "files": [
      {"type": "video", "path": "videos/Me at the zoo [jNQXAC9IVRw].mp4", "size_bytes": 744413}
    ],
    "formats": [
      {"itag": 133, "type": "video", "codec": "h264", "width": 320, "height": 240, "fps": 15, "bitrate": 183848, "size_bytes": 433081},
      {"itag": 140, "type": "audio", "codec": "aac", "channels": 2, "original": true, "bitrate": 130171, "size_bytes": 309288}
    ],
    "used_account": false,
    "timing": {"search_ms": 0, "waiting_ms": 0, "access_ms": 231, "download_ms": 484, "joining_ms": 233, "total_ms": 948}
  }
}
```

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--audio-only` | false | Download only the audio, as `.m4a` (AAC) or `.opus` |
| `--max-height` | 1080 | Greatest height of the video |
| `--video-codec` | `h264,vp9,av1` | Accepted video codecs in order of preference |
| `--audio-codec` | `aac,opus` | Accepted audio codecs in order of preference |
| `--video-itag`, `--audio-itag` | — | Exact formats listed by `info`; they replace the height and codec flags |
| `--audio-language` | original audio | Language code of the audio. `pt` also accepts `pt-BR` |
| `--container` | `auto` | Container of the video: `auto`, `mp4`, `mkv`, or `webm` |
| `--subtitles` | — | Comma-separated language codes, or `all` |
| `--auto-subtitles` | false | Accept automatic subtitles for the languages without an uploaded one |
| `--subtitle-format` | `srt` | Format of the subtitle files: `srt` or `vtt` |
| `--embed-subtitles` | false | Store the subtitles inside the video instead of separate files |
| `--output-dir` | `.` | Directory of the files; created when missing |
| `--name` | `{title} [{id}]` | File name without extension (see [File Names](#file-names)) |
| `--overwrite` | false | Replace existing files |
| `--reuse` | false | Return existing files instead of `ERR_OUTPUT_EXISTS` |
| `--stdout` | false | Write the file of one video to `stdout` and the JSON to `stderr` |
| `--search` | — | Also download the first videos found by a text |
| `--limit` | 100; 1 with `--search` | Videos read from each playlist, or found by `--search` |
| `--max-duration-seconds` | 0 | Greatest duration of the videos; 0 disables the limit |

#### Format Selection

The video format is the one with the greatest height up to `--max-height`; equal heights are decided by standard over high dynamic range, the order of `--video-codec`, the frame rate, and the bitrate, in this sequence. The audio format is decided by an exact language match, unprocessed over dynamic-range-compressed audio, the order of `--audio-codec`, and the bitrate.

`--container` restricts the codecs:

| Container | Video Codecs | Audio Codecs | Selected by `auto` |
| :--- | :--- | :--- | :--- |
| `mp4` | `h264`, `vp9`, `av1` | `aac`, `opus` | `h264` or `av1` with `aac` |
| `webm` | `vp9`, `av1` | `opus` | `vp9` or `av1` with `opus` |
| `mkv` | `h264`, `vp9`, `av1` | `aac`, `opus` | Other combinations |

#### File Names

| Placeholder | Expands to |
| :--- | :--- |
| `{title}` | Title of the video |
| `{id}` | Identifier of the video |
| `{author}` | Name of the channel |
| `{language}` | Language code of the audio; empty when the video has a single audio |
| `{height}` | Height of the video; empty for audio and for the `subtitles` command |

The characters `/ \ : * ? " < > |` become `_`, control characters are removed, and the name is limited to 200 bytes. Subtitle files add the language code before the extension, such as `Numb [kXYiU_JCYtU].en.srt`.

| Pattern | Possible Name |
| :--- | :--- |
| `{title} [{id}]` (default) | `Me at the zoo [jNQXAC9IVRw].mp4` |
| `{author} - {title}` | `jawed - Me at the zoo.mp4` |
| `{id}-{height}p` | `jNQXAC9IVRw-240p.mp4` |

#### Download by Search

```bash
ytsabr download --audio-only --search "linkin park numb"
ytsabr download --audio-only --search "linkin park" --limit 5 --max-duration-seconds 600
```

`--search` uses the first result, or the first `--limit` results. Live streams and videos longer than `--max-duration-seconds` are left out of the results. For a video given as a target, a longer duration returns `ERR_DURATION_LIMIT`.

#### Several Videos

```bash
ytsabr download --audio-only --limit 20 PL9LkJszkF_Z6bJ82689htd2wch-HVbzCO kXYiU_JCYtU
```

```text
{"ok":true,"target":"kXYiU_JCYtU","data":{...}}
{"ok":false,"target":"eVTXPUF4Oz4","error":{"code":"ERR_OUTPUT_EXISTS","message":"..."}}
```

With more than one target, or a playlist, the videos are downloaded with `--concurrency` simultaneous downloads and the output is JSON Lines: one line per video, in completion order, with its `target`. `data` is the same object a single download returns. A failed video gets an `error` line and the batch continues; the exit code is 1 if any video failed.

#### Existing Files

Without `--overwrite` or `--reuse`, a file that exists returns `ERR_OUTPUT_EXISTS` before the transfer. `--reuse` returns it with `"reused":true` and downloads only the missing files of the video. Files are matched by path; `{height}` in `--name` separates the qualities of one video. `formats` is empty when the main file is reused.

#### Interrupted Downloads

Files appear in the output directory only when they are complete. A download that fails, reaches `--timeout-ms`, or is stopped by a signal keeps its complete segments in a hidden `.ytsabr-partial-*` directory of the output directory. The next download of the same video with the same format flags and output directory continues them. Content without a new attempt for 24 hours is removed by the next download in the same directory.

#### Standard Output

```bash
ytsabr download --stdout --audio-only kXYiU_JCYtU > song.m4a
```

`--stdout` accepts one video, and subtitles only with `--embed-subtitles`. The file stays in memory on Linux and in a removed temporary file on other systems. A file above `--max-memory-mb` returns `ERR_SIZE_LIMIT` before the transfer.

### Download Subtitles

```bash
ytsabr subtitles --subtitles en,pt --auto-subtitles --output-dir ./subtitles kXYiU_JCYtU
ytsabr subtitles --subtitles all --subtitle-format vtt kXYiU_JCYtU
```

```json
{
  "ok": true,
  "data": {
    "video": {"id": "kXYiU_JCYtU", "title": "Numb (Official Music Video) [4K UPGRADE] – Linkin Park"},
    "files": [
      {"type": "subtitle", "path": "subtitles/Numb [kXYiU_JCYtU].en.srt", "size_bytes": 2762, "language": "en"}
    ],
    "formats": [],
    "used_account": false
  }
}
```

The example is shortened. `subtitles` accepts `--subtitles`, `--auto-subtitles`, `--subtitle-format`, `--output-dir`, `--name`, `--overwrite`, `--reuse`, `--search`, `--limit`, and `--max-duration-seconds`. A requested language that the video does not offer returns `ERR_SUBTITLE_NOT_FOUND`. This command does not use `ffmpeg`.

### Account

```bash
ytsabr download --cookies ./cookies.txt --account always jNQXAC9IVRw
```

`--cookies` reads a Netscape `cookies.txt` file exported from a browser session. The file is only read, its cookies stay in memory, and they are only sent to `https://www.youtube.com`.

| Policy | Use of the Account |
| :--- | :--- |
| `auto` | After an anonymous attempt fails with `ERR_AGE_RESTRICTED`, `ERR_PRIVATE_VIDEO`, `ERR_LOGIN_REQUIRED`, `ERR_SESSION_REJECTED`, `ERR_NOT_PLAYABLE`, or `ERR_REQUEST_FAILED` |
| `always` | Every video |
| `never` | None |

Searches, playlists, and public numbers are always anonymous. `used_account` in a result reports the use.

### YouTube Clients

Three clients, described in [clients.json](internal/youtube/clients.json), identify the requests:

| Role | Use |
| :--- | :--- |
| `anonymous` | Playback data without an account |
| `account` | Playback data with the account |
| `catalog` | Searches, playlists, and public numbers |

`--clients-file` changes them without a new build. The file has the same structure, and a missing field keeps its value:

```json
{"anonymous": {"version": "1.03"}}
```

| Field | Description |
| :--- | :--- |
| `name`, `id`, `version` | Identity of the client in YouTube requests; required |
| `user_agent` | `User-Agent` header; required |
| `platform`, `os_name`, `os_version`, `device_make`, `device_model` | Device of the client |
| `player_script` | `true` when the streaming address needs the player script |
| `context` | Object with additional fields for the client context of every request |

`ytsabr doctor` shows the name and version of the clients in use.

### Persistent Worker Mode

```bash
ytsabr worker --concurrency 8
```

```json
{"id":"req-1","op":"download","query":"linkin park numb","audio_only":true,"output_dir":"./songs"}
```

The worker reads one JSON request per line from `stdin` and writes one JSON response per line to `stdout`, in completion order. Lines longer than 1 MiB receive an `ERR_INVALID_REQUEST` response and the worker keeps reading. Supported operations are `info`, `download`, `subtitles`, `search`, `playlist`, `cancel`, `version`, and `ping`. Send a unique `id` with every request and match responses by `id`.

- `"progress": true` prints `progress` events before the response of a download.
- `"inline": true` returns the files in the response as Base64 instead of writing them.
- `{"op":"cancel","request_id":<id>}` stops a running or waiting request.

On `stdin` EOF the worker stops reading, finishes all already-read requests without applying `--shutdown-timeout-ms`, and exits 0. On the first `SIGINT` or `SIGTERM` it stops reading immediately and lets running requests finish up to `--shutdown-timeout-ms`; the remaining requests receive `ERR_SHUTTING_DOWN`. A second signal cancels them immediately.

See [Architecture and Protocol](docs/ARCHITECTURE.md#worker-protocol-ytsabr-worker) for every operation, its fields, and more examples.

### Environment Check (`doctor`)

```bash
ytsabr doctor
```

```json
{
  "ok": true,
  "data": {
    "version": "v1.0.0",
    "ffmpeg": "ffmpeg version 9.1",
    "cache_dir": "/home/user/.cache/ytsabr",
    "account": "auto",
    "cookies": false,
    "clients": {"account": "MWEB 2.20260205.04.01", "anonymous": "VISIONOS 1.02", "catalog": "WEB 2.20261222.00.00"}
  }
}
```

`doctor` sends no request. Each field of `data` reports:

| Field | Meaning |
| :--- | :--- |
| `version` | Version of `ytsabr` |
| `ffmpeg` | First line of `ffmpeg -version` |
| `cache_dir` | Cache directory, created when missing and checked with a temporary file |
| `account` | Account policy in use |
| `cookies` | `true` when a valid cookies file was read and the policy is not `never` |
| `clients` | Name and version of the client of each role |

### Error Output

```json
{
  "ok": false,
  "error": {
    "code": "ERR_AGE_RESTRICTED",
    "message": "Sign in to confirm your age"
  }
}
```

In CLI mode an error makes the process exit with a non-zero status. In worker mode the failing request receives a response with `ok: false` and the same `error` object, together with its `id`. See [Error Codes](docs/ERROR_CODES.md) for every code and what to check.

---

## Reading the Results

Check the fields of a `download` response in this order:

1. `ok`: if `false`, `error.code` identifies the failure and `error.message` has its details.
2. `data.files`: the finished files. The first entry is the video or the audio, and each subtitle file follows in the order of `--subtitles`.
3. `data.files[].path`: the location of the file. In memory, `name` and `content` take its place.
4. `data.files[].reused`: `true` for a file that existed before the download.
5. `data.formats`: the formats that were received. Compare `height`, `codec`, and `language` with the requested ones, because `--max-height` and the codec lists are limits and preferences.
6. `data.used_account`: `true` when the account requested the video.
7. `data.timing`: the duration of every stage.

Example: the `download` response above has one file with video and audio, in `h264` with height 240, which is the greatest height that this video offers up to `--max-height 720`.

---

## Output Reference

### Video Fields

Fields of `info`, of `data.video` in `download` and `subtitles`, and of each entry in `search` and `playlist`:

| Field | Type | Description |
| :--- | :--- | :--- |
| `id` | `string` | Identifier of the video |
| `url` | `string` | Address of the video |
| `title` | `string` | Title in the configured language |
| `author` | `string` | Name of the channel |
| `duration_seconds` | `int` | Duration; 0 for live streams and for shorts in a playlist |
| `thumbnail` | `string` | Address of the largest announced thumbnail |
| `is_live` | `bool` | `true` for a current live stream |
| `view_count` | `int \| null` | Views. For a live stream, the total since its start |
| `published_text` | `string` | Relative date in the configured language, such as `2 days ago`; only in `search` |

### `info` Fields

| Field | Type | Description |
| :--- | :--- | :--- |
| `channel_id` | `string` | Identifier of the channel |
| `description` | `string` | Description of the video |
| `keywords` | `string[]` | Keywords set by the channel |
| `like_count` | `int \| null` | Likes |
| `hype_points` | `int \| null` | Points of the hype ranking, while the video takes part in it |
| `comment_count` | `int \| null` | Comments, with the rounding of the video page |
| `subscriber_count` | `int \| null` | Subscribers of the channel, with the rounding of the video page |
| `viewer_count` | `int \| null` | Current viewers of a live stream |
| `published_date` | `string \| null` | Publication date as `YYYY-MM-DD` |
| `formats` | `array` | Every format of the video |
| `audio_languages` | `string[]` | Language codes of the audio formats; empty when the video has a single audio |
| `subtitles` | `array` | Available subtitles, with `language`, `name`, and `automatic` |
| `used_account` | `bool` | `true` when the account requested the video |

A number that YouTube does not show is `null`.

### `formats` Fields

| Field | Type | Description |
| :--- | :--- | :--- |
| `itag` | `int` | Identifier accepted by `--video-itag` and `--audio-itag` |
| `type` | `string` | `video` or `audio` |
| `codec` | `string` | `h264`, `vp9`, `av1`, `aac`, or `opus` |
| `width`, `height` | `int` | Size of the video in pixels |
| `fps` | `int` | Frames per second of the video |
| `hdr` | `bool` | `true` for a high dynamic range; omitted otherwise |
| `channels` | `int` | Audio channels |
| `language` | `string` | Language code of the audio; omitted when the video has a single audio |
| `original` | `bool` | `true` for the original audio; omitted otherwise |
| `drc` | `bool` | `true` for audio with dynamic range compression; omitted otherwise |
| `bitrate` | `int` | Bits per second |
| `size_bytes` | `int` | Size of the track; 0 when YouTube does not announce it |

### `files` Fields

| Field | Type | Description |
| :--- | :--- | :--- |
| `type` | `string` | `video`, `audio`, or `subtitle` |
| `path` | `string` | Path of the file; omitted for a file in memory |
| `name` | `string` | Name of a file in memory |
| `content` | `string` | Content of a worker file in memory, as Base64 |
| `size_bytes` | `int` | Size of the file |
| `language` | `string` | Language code of the audio or the subtitle; omitted when unknown |
| `reused` | `bool` | `true` for a file that existed; omitted otherwise |

### `timing` Fields

Durations in milliseconds. The stages add up to `total_ms`. `subtitles` has no `timing`.

| Field | Type | Description |
| :--- | :--- | :--- |
| `search_ms` | `int` | Search for the video; 0 when the target is known |
| `waiting_ms` | `int` | Wait for a free slot under `--concurrency` |
| `access_ms` | `int` | Sessions, account, playback data, and subtitles, including refused attempts |
| `download_ms` | `int` | Transfer of the tracks, including the waits requested by the media server |
| `joining_ms` | `int` | `ffmpeg` and the final files |
| `total_ms` | `int` | Whole operation |

### `version` Fields

| Field | Type | Description |
| :--- | :--- | :--- |
| `version` | `string` | Release tag, or `dev` for a local build |
| `commit` | `string` | Commit of the build, or `unknown` |
| `built_at` | `string` | UTC RFC 3339 build time, or `unknown` |
| `os`, `arch` | `string` | Platform of the executable |

---

## Documentation

| Document | Scope |
| :--- | :--- |
| [![Architecture and Protocol](https://img.shields.io/badge/Architecture_and_Protocol-1e1e2e?style=flat-square&logo=readthedocs&logoColor=89b4fa)](docs/ARCHITECTURE.md) | Package layout, download pipeline, sessions, streaming protocol, worker protocol |
| [![Error Codes](https://img.shields.io/badge/Error_Codes-1e1e2e?style=flat-square&logo=data:image/svg%2bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHdpZHRoPSIyNCIgaGVpZ2h0PSIyNCIgdmlld0JveD0iMCAwIDI0IDI0IiBmaWxsPSJub25lIiBzdHJva2U9IiNmMzhiYTgiIHN0cm9rZS13aWR0aD0iMiIgc3Ryb2tlLWxpbmVjYXA9InJvdW5kIiBzdHJva2UtbGluZWpvaW49InJvdW5kIj48cGF0aCBkPSJNMjIgMTdhMiAyIDAgMCAxLTIgMkg2LjgyOGEyIDIgMCAwIDAtMS40MTQuNTg2bC0yLjIwMiAyLjIwMkEuNzEuNzEgMCAwIDEgMiAyMS4yODZWNWEyIDIgMCAwIDEgMi0yaDE2YTIgMiAwIDAgMSAyIDJ6Ii8+PHBhdGggZD0iTTEyIDE1aC4wMSIvPjxwYXRoIGQ9Ik0xMiA3djQiLz48L3N2Zz4=)](docs/ERROR_CODES.md) | Every error code, its cause, and what to check |
| [![Changelog](https://img.shields.io/badge/Changelog-1e1e2e?style=flat-square&logo=readthedocs&logoColor=94e2d5)](CHANGELOG.md) | Release notes |

## Contributing

1. Run `gofmt -w .` and `go vet ./...`.
2. Run the tests with the race detector: `go test -race ./...`. The tests send no request to YouTube and do not require `ffmpeg`.
3. Run `scripts/test_install.sh` after a change of `install.sh`. It tests the installer offline against stubbed fixtures.
4. Open an issue or pull request describing the change and test coverage.

## License

MIT
