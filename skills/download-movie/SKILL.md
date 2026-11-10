---
name: download-movie
description: Find movie or TV torrents, download through Transmission, prioritize unwatched episodes, name files for Plex, and upload to the user's pCloud Cinema library. Use when asked to download a movie, show, season, or episodes.
---

Complete the chain: find → download → verify → name → upload → verify. Prompt overrides defaults. Write terse updates.

## User preferences — verbatim

Here's my preference for future torrent then, in priority order:

1. Top prio is good quality and either original audio with English subs, or English language audio (unless prompt says otherwise)
2. Reasonable file size, around 2-4 GB range probably for a movie, and maybe 1-1.5 GB per episode for TV shows. I try not to go for those 8+ GB movie releases, and try to avoid 500 MB low-quality rips either (again this is all for feature film durations and typical 40 min TV show episodes).
3. 1080p better than 720p, and usually not worth it to go for 4K.
4. Prefer codecs that Apple devices play natively - H.265 preferred, H.264 second.
5. Good source (I think WEB-DL usually better than BDRip maybe, because I trust streaming platforms to encode better than those authoring the torrent releases)
6. Well-known good release team.

When downloading a TV show, prioritize the next few unwatched episodes. Transmission has file priorities feature. You'd assign high to episode 1, normal to 2 and 3, and low to others. But if say I tell you I'll watch from episode 4 onwards, you'd do high for 4, normal 5 and 6, low others. Etc.

## Scope and library

- Resolve title, year, season, episode range, language, starting episode. Ask only for material ambiguity. Don't download every season when scope is unclear.
- Check existing files first: `rclone lsf 'pcloud:Cinema/Movies'` or `rclone lsf 'pcloud:Cinema/TV Shows'`. Inspect matching folders. If present, report the existing copy; clarify replacement only if intent is unclear.
- Remote: `pcloud:`. Movies: `pcloud:Cinema/Movies`. TV: `pcloud:Cinema/TV Shows`. Other folders: `Kids`, `Specials`, `Temp`; use only when appropriate to the request.
- Check rclone access and local/cloud free space. Allow room for download and staging. Never print config tokens. Missing auth: set up sign-in with the user.
- Download requests authorize the normal chain, including pCloud upload. Don't delete local data, remove torrents, overwrite different cloud files, or change global Transmission settings without authorization.

## Find a release

- Start with EXT.to. Use its search UI; inspect a matching release. If unavailable, use another working index. Verify domains; avoid clones posing as closed sites.
- Compare promising releases using the preference order above. Verify actual audio/subtitle tracks, source, codec, resolution, size, runtime, release group, seed count and its timestamp. Mark unknowns; don't infer language from title alone.
- Prefer real WEB-DL/BluRay sources; avoid CAM/TS, upscales, samples, and mislabeled releases. Source labels aren't quality guarantees. Preserve the user's WEB-DL preference; judge the actual encode.
- Apple playback depends on container, audio and codec profile too. Prefer compatible releases; don't promise native playback from `x265` alone. Don't transcode by default.
- Original non-English audio requires usable English subtitles. Check included tracks or obtain matching subtitles; verify sync after download. English audio satisfies the language preference; subtitles remain useful.
- Select a healthy torrent. Report the chosen release and material compromises briefly; no routine confirmation.
- Copy the actual magnet URI. EXT.to: **Copy Magnet Link**; dismiss ads if they intercept clicks. If that fails, **Technical → View Hash** exposes the info hash. Build `magnet:?xt=urn:btih:<verified hash>`; append only observed trackers if useful. Never invent a hash.
- Follow browser confirmation rules for CAPTCHAs. Hand off blocked sign-in or verification to the user when needed.

## Transmission

- Prefer the enabled local RPC interface or `transmission-remote`; inspect available settings/help and API version. Handle RPC session-ID negotiation. Use credentials privately; don't log them or put them in command arguments.
- Check existing transfers by info hash before adding. Reuse matching transfers; don't duplicate.
- Add the magnet with a known download directory, normally `~/Downloads`. Record hash, torrent ID, release URL, source name, destination and requested scope.
- UI fallback: **File → Open Torrent Address…** → paste magnet → **Open** → select Downloads if prompted → leave **Start when added** checked → **Add**. Verify it appears in the transfer list.
- Wait for metadata before mapping files. Verify title/year, episode numbers, sizes and tracks. A hash-only transfer is waiting for metadata, not downloading the movie yet.
- TV packs: map real file IDs to episodes, including paired episodes. Set next unwatched episode high, following two normal, remaining requested episodes low. Default start: episode 1 unless watch progress is known. Priorities aren't strict sequential download guarantees.
- Unselect files outside requested scope, samples and unrelated extras. Keep matching subtitles. Don't infer watched status from file presence. If a request starts at episode 4, prioritize 4/5/6; exclude 1–3 only if the scope excludes them.
- Verify priorities after applying. Advance them as episodes finish: next unfinished requested episode high, following two normal, remaining low. Completed episodes can upload while later episodes download.

## Wait and verify

- Track this torrent, not global transfer totals. Poll at sensible intervals, roughly 30–60 seconds during active work; use tool waits when available. Give brief meaningful progress; avoid unchanged chatter.
- For waits across turns, use the app's thread heartbeat automation. Save hash, paths, priorities, requested files, naming/upload plan and completed work. Resume this chain; stay quiet on unchanged state. Notify on completion, failure or required input. Pause/delete the monitor when done. Don't promise background work without an actual monitor.
- Check errors, free space, metadata progress, peers and byte progress. After repeated unchanged checks, diagnose. Stop and report persistent failure instead of retrying forever or silently adding another release.
- Ready means every wanted file is complete, no outstanding check/error, and files exist at expected sizes. Skipped extras needn't finish. Never upload partial files or `.part` files.
- Inspect media with `ffprobe` when available: duration, resolution, video/audio codecs, language and subtitle tracks. Check suspected corruption or mismatched content before upload. Correct a poor match before declaring success.

## Plex names and upload

- Prefer `rclone copyto` from each completed episode's unchanged local path to its correctly named Plex destination. No local rename needed.
- Never rename or move Transmission-managed files in place: Transmission can treat them as missing and redownload them. Keep originals intact for seeding. If an accidental rename triggers a redownload, pause the affected transfer immediately, restore its expected path or repair its file mapping, then verify before resuming.
- If staging is needed, use copies or same-volume hard links outside Transmission's download tree. Don't edit hard-linked content; use real copies if remuxing or modifying files.
- Movies: `Movies/Title (Year)/Title (Year).ext`.
- TV: `TV Shows/Show (Year)/Season 01/Show (Year) - S01E01 - Episode Title.ext`. Omit unknown episode titles. Use the existing show's folder name when present.
- Preserve correct episode ordering. Verify specials/multi-episode numbering against the show's Plex metadata source; don't guess. Specials normally use `Season 00` and `S00E##`.
- Keep real extensions. Sidecars share the video basename, e.g. `Title (Year).en.srt`, `.en.forced.srt`. Keep embedded subtitles. Include useful subtitles/audio; omit ads, samples, release notes and unrequested extras.
- Inspect the exact destination before writing. Same content: skip. Different content at the same path: don't overwrite silently.
- Use `rclone copy` for a staged folder or `rclone copyto` for one file, with `--immutable` to reject changed existing files. Copy, never sync/move. Example:

  ```sh
  rclone copy '/absolute/staging/Title (Year)' 'pcloud:Cinema/Movies/Title (Year)' --immutable
  rclone check '/absolute/staging/Title (Year)' 'pcloud:Cinema/Movies/Title (Year)' --one-way
  ```

- Verify successful exit, destination names, sizes and shared checksums. If no common hash exists, use `rclone check --download --one-way` for content verification. Report limitations honestly.
- Retry transient failures with bounds; preserve state for resumption. Don't delete originals or staging automatically.
- Finish with title/episodes, quality, uploaded size, pCloud path and verification result. Mention missing subtitles, incomplete episodes or other unresolved issues. Added ≠ downloaded; downloaded ≠ uploaded.
