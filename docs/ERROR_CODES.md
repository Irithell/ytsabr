<h1 align="center">Error Codes</h1>

<p align="center">
  <a href="../README.md"><img src="https://img.shields.io/badge/README-1e1e2e?style=flat-square&logo=github&logoColor=cdd6f4" alt="README" /></a>
  <a href="ARCHITECTURE.md"><img src="https://img.shields.io/badge/Architecture-1e1e2e?style=flat-square&logo=readthedocs&logoColor=89b4fa" alt="Architecture" /></a>
  <a href="ERROR_CODES.md"><img src="https://img.shields.io/badge/Error_Codes-f38ba8?style=flat-square&logo=data:image/svg%2bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHdpZHRoPSIyNCIgaGVpZ2h0PSIyNCIgdmlld0JveD0iMCAwIDI0IDI0IiBmaWxsPSJub25lIiBzdHJva2U9IiMxODE4MjUiIHN0cm9rZS13aWR0aD0iMiIgc3Ryb2tlLWxpbmVjYXA9InJvdW5kIiBzdHJva2UtbGluZWpvaW49InJvdW5kIj48cGF0aCBkPSJNMjIgMTdhMiAyIDAgMCAxLTIgMkg2LjgyOGEyIDIgMCAwIDAtMS40MTQuNTg2bC0yLjIwMiAyLjIwMkEuNzEuNzEgMCAwIDEgMiAyMS4yODZWNWEyIDIgMCAwIDEgMi0yaDE2YTIgMiAwIDAgMSAyIDJ6Ii8+PHBhdGggZD0iTTEyIDE1aC4wMSIvPjxwYXRoIGQ9Ik0xMiA3djQiLz48L3N2Zz4=" alt="Error Codes" /></a>
</p>

---

Every failure is reported as a JSON object with `ok: false` and an `error` object that has a `code` and a `message`. The `code` is stable; the `message` has the details, which can be the text of YouTube in the configured language.

```json
{
  "ok": false,
  "error": {
    "code": "ERR_FORMAT_NOT_FOUND",
    "message": "lowest video format has height 144, above the limit of 100"
  }
}
```

In CLI mode an error makes the process exit with a non-zero status. In worker mode the failing request receives a response with `ok: false`, the same `error` object, and its `id`. See [Worker Protocol](ARCHITECTURE.md#worker-protocol-ytsabr-worker).

---

## Table of Contents

<div align="center">

[![Error Code Reference](https://img.shields.io/badge/Error_Code_Reference-1e1e2e?style=for-the-badge&labelColor=f38ba8&color=181825)](#error-code-reference)
[![Notes on Access Errors](https://img.shields.io/badge/Notes_on_Access_Errors-1e1e2e?style=for-the-badge&labelColor=89b4fa&color=181825)](#notes-on-access-errors)
[![Notes on doctor](https://img.shields.io/badge/Notes_on_doctor-1e1e2e?style=for-the-badge&labelColor=a6e3a1&color=181825)](#notes-on-doctor-precedence)

</div>

---

## Error Code Reference

| Code | Category | Cause | What to Check |
| :--- | :--- | :--- | :--- |
| `ERR_INVALID_CONFIG` | Configuration | A common flag, an environment variable, or the clients file has an invalid value | Compare the values passed through flags and `YTSABR_*` environment variables with the Configuration table in the [README](../README.md#configuration). |
| `ERR_COOKIES_INVALID` | Configuration | The cookies file cannot be read or has no valid YouTube session | Confirm the path in `--cookies`, and that the file is in the Netscape format and was exported while signed in to YouTube. |
| `ERR_INVALID_REQUEST` | Input | Unknown command, flag, `op`, or field, malformed JSON, invalid target, or incompatible options | CLI: run `ytsabr <command> -h`. Worker: compare the fields with [Supported Operations](ARCHITECTURE.md#supported-operations). |
| `ERR_NO_RESULTS` | Input | A search used for a download found no video, or only live streams and videos above `--max-duration-seconds` | Run `ytsabr search` with the same text and limits. |
| `ERR_DURATION_LIMIT` | Input | The video is longer than `--max-duration-seconds` | Compare `duration_seconds` in `ytsabr info` with the limit. |
| `ERR_FORMAT_NOT_FOUND` | Selection | No format matches the `itag`, height, codecs, and container | List the formats with `ytsabr info`. |
| `ERR_LANGUAGE_NOT_FOUND` | Selection | The video has no audio in `--audio-language` | Read `audio_languages` in `ytsabr info`. |
| `ERR_SUBTITLE_NOT_FOUND` | Selection | The video has no subtitle in a requested language, or only an automatic one | Read `subtitles` in `ytsabr info`, and pass `--auto-subtitles` to accept automatic ones. |
| `ERR_LIVE_NOT_SUPPORTED` | Content | The video is a current live stream | Read `is_live` in `ytsabr info`. An ended live stream can be downloaded. |
| `ERR_VIDEO_UNAVAILABLE` | Content | YouTube reports that the video does not exist or was removed | Confirm the identifier. The message is the text of YouTube. |
| `ERR_NOT_PLAYABLE` | Content | YouTube refuses playback, for example by country, because the video is made for children, or because it did not start yet | Read the message, which is the text of YouTube, and configure an [account](../README.md#account) with access. |
| `ERR_PRIVATE_VIDEO` | Content | The video is private | Configure an account with access to the video. |
| `ERR_AGE_RESTRICTED` | Content | The video requires a confirmed age | Configure an account with a confirmed age. |
| `ERR_PLAYLIST_UNAVAILABLE` | Content | The playlist is private, does not exist, or has no videos | Confirm the identifier. `WL` and `LL` are private to each account. |
| `ERR_LOGIN_REQUIRED` | Access | YouTube refused anonymous requests from this network address | Configure an account with `--cookies`, with the `auto` or `always` policy. |
| `ERR_SESSION_REJECTED` | Access | YouTube required attestation for every session that was tried | Configure an account with `--cookies`, and compare the clients in `ytsabr doctor` with [clients.json](../internal/youtube/clients.json). |
| `ERR_ACCOUNT_REJECTED` | Access | YouTube refused the account, or its cookies are no longer valid | Export the cookies file again, and confirm that the account plays the video in a browser. |
| `ERR_RATE_LIMITED` | Access | YouTube returned status 429 | Reduce the frequency of requests. |
| `ERR_NETWORK_FAILED` | Network | A connection failed or was interrupted | Confirm the connection, name resolution, and `HTTPS_PROXY`. The message names the host. |
| `ERR_REQUEST_FAILED` | Network | YouTube returned an unexpected HTTP status | Read the status in the message. |
| `ERR_RESPONSE_INVALID` | Protocol | A response of YouTube does not have the expected content | Confirm that the installed version is the latest release. |
| `ERR_PLAYER_SCRIPT` | Protocol | The player script of YouTube could not be loaded, reduced, or executed | Confirm that the installed version is the latest release. The message names the player version. |
| `ERR_STREAM_FAILED` | Protocol | The transfer failed after its retries, or a track is incomplete | Repeat the download; it continues from the last complete segment. |
| `ERR_DEPENDENCY_MISSING` | Environment | The `ffmpeg` binary was not found | Install `ffmpeg` or set `--ffmpeg`. See [Install](../README.md#install). |
| `ERR_FFMPEG_FAILED` | Processing | `ffmpeg` exited with a non-zero status | Read its output in the message. |
| `ERR_OUTPUT_EXISTS` | Storage | A file of the result exists, and `--overwrite` and `--reuse` are off | Pass `--overwrite` or `--reuse`, or change `--name` or `--output-dir`. |
| `ERR_SIZE_LIMIT` | Storage | The tracks of a download in memory are larger than `--max-memory-mb` | Raise `--max-memory-mb`, lower `--max-height`, or write to a directory. |
| `ERR_FILE_IO` | Storage | A file or directory could not be read, created, or written | Check that the output and cache directories are writable and have free space. |
| `ERR_TIMEOUT` | Processing | The download exceeded `--timeout-ms` | Raise `--timeout-ms` (0 disables the limit). A repeated download continues from the last complete segment. |
| `ERR_CANCELED` | Processing | A `cancel` request stopped the operation, or a signal stopped a CLI command | Send the request again. |
| `ERR_SHUTTING_DOWN` | Processing | The worker received `SIGINT` or `SIGTERM`, and the request did not finish within `--shutdown-timeout-ms` | Resend the request to a running worker. |
| `ERR_INTERNAL` | Processing | A failure without a specific code | Open an issue with the message. |

## Notes on Access Errors

- With cookies and the `auto` policy, `ERR_AGE_RESTRICTED`, `ERR_PRIVATE_VIDEO`, `ERR_LOGIN_REQUIRED`, `ERR_SESSION_REJECTED`, `ERR_NOT_PLAYABLE`, and `ERR_REQUEST_FAILED` are returned only after the account was also tried. The error is the one of the account, except when the account receives `ERR_VIDEO_UNAVAILABLE`: the anonymous error is then returned, because it has the reason.
- `ERR_LOGIN_REQUIRED` depends on the network address, not on the video. Searches, playlists, and `ytsabr doctor` keep working.

## Notes on `doctor` Precedence

`ytsabr doctor` checks the local environment and sends no request. When multiple checks fail, it reports the first applicable code in this order:

1. `ERR_INVALID_CONFIG` when a common flag or environment variable is invalid.
2. `ERR_FILE_IO` when the cache directory cannot be created or its sessions file cannot be read.
3. `ERR_COOKIES_INVALID` when the cookies file is configured and has no valid session.
4. `ERR_INVALID_CONFIG` when the clients file is invalid.
5. `ERR_DEPENDENCY_MISSING` when `ffmpeg` cannot run.
6. `ERR_FILE_IO` when the cache directory does not accept a temporary file.
