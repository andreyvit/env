---
name: bring-config-into-env
description: Move an app's config into the ~/env repo and symlink it back. Use when asked to add, track, or bring some tool's config into env.
---

1. Find live config. Prefer whole dir (e.g. `~/.config/<app>`) over single file; app may replace files on save and break file symlinks.
2. `mv` it to `~/env/config/<app>` (Mac app support dirs: `~/env/<App>/`). Nothing there yet → create minimal one.
3. Makefile: add `<app>config` target, copy `zedconfig` pattern (refuse to clobber non-symlink, then `ln -sfn`). Add to `.PHONY` and to `mac:` or `common:`.
4. Run `make <app>config`. Check `ls -la` shows symlink and app still reads config (reload or relaunch).
5. Don't commit unless asked.
