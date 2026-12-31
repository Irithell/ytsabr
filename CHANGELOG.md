# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.0.0] - 2026-12-31

### Added

- `ytsabr info` describes a video: details, public numbers, formats, audio languages, and subtitles.
- `ytsabr search` finds videos or playlists, with a result limit and a duration limit in seconds.
- `ytsabr playlist` lists the videos of a playlist.
- `ytsabr download` downloads videos up to 4K in H.264, VP9, or AV1 and audio in AAC or Opus, by target or by search text, with selection by height, codec, `itag`, language, and container.
- `ytsabr subtitles` downloads uploaded and automatic subtitles as `srt` or `vtt`. `download` can also store them inside the video.
- Interrupted downloads continue from the last complete segment, also with another session or the account.
- `--reuse` returns existing files, `--stdout` writes one file to the standard output, and `timing` reports the duration of every stage.
- `ytsabr worker` answers JSON requests over `stdin` and `stdout`, with progress events, cancellation, and files in the response.
- Account cookies with the `auto`, `always`, and `never` policies.
- The YouTube clients are embedded data, and `--clients-file` changes them without a new build.
- `ytsabr doctor` checks `ffmpeg`, the cache directory, the cookies, and the clients.
- `ytsabr completions bash|zsh|fish` prints a shell completion script. Flag names come from `ytsabr <command> -h`.
- `ytsabr help <command>` and `ytsabr <command> -h` show the arguments, flags, defaults, and examples of a command.
- Common flags can go before the command: `ytsabr --pretty info <video>` is the same as `ytsabr info --pretty <video>`.
- `ytsabr version` reports the version, the commit, the build time, and the platform.
- `install.sh` installs the latest release after verifying its SHA-256 checksum.
