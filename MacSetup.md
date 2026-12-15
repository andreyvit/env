# Setting Up A New Mac


## Step 1. Get Started

Start here on a new Mac. First complete the initial macOS setup (connect to the internet and create the local user account); Apple ID sign-in can happen during that setup.

1. Sign in with Apple ID.
2. Install 1Password and sign in.
3. Set up SSH keys and authorize the public key for GitHub access.
4. Install Git by installing Apple's command-line development tools (`xcode-select --install`). Wait for installation to finish.
5. Install Setapp and sign in.
6. Install Homebrew.
7. Clone env into `~/env`:

   ```sh
   git clone git@github.com:andreyvit/env.git ~/env
   ```

8. Install the Codex app and sign in.
9. Install the Claude app and sign in.
10. Install pCloud Drive directly from pCloud and sign in. It is not installed by this repository's Homebrew targets. If migrating, copy the local folders below before adding their pCloud sync pairs.

The Makefile is the source of truth for the remaining app and package installations. The steps below cover migration, running those targets, and manual configuration.

### Migrate data and configure pCloud

When migrating from another Mac, copy `~/Developer` and the local pCloud-synced folders. Review the source Mac's pCloud Sync list for any other permanent folders to migrate.

| Local folder | pCloud folder |
| --- | --- |
| `~/Vault` | `/Vault` |
| `~/Personal` | `/Andrey/Personal` |
| `~/.secrets` | `/Andrey/Secrets` |

`~/Developer` is a separate migration item, not one of the configured pCloud sync pairs. Copy the whole folder to preserve repositories, worktrees, and uncommitted work. Also review the source Mac's Desktop, Documents, Downloads, and other home folders for anything else to keep.

Use `~/env/bin/rditto` from inside each destination folder on the **new Mac**. It copies between matching home-relative paths on the two Macs. Enable Remote Login on the source Mac and authorize the new Mac's SSH public key there first. Install Homebrew's `rsync` (`brew install rsync`, also included in `make install-brew`) and ensure it is on PATH: `rditto` uses `--info=progress2`.

Replace `SOURCE_MAC` with the source Mac's SSH hostname or alias:

```sh
mkdir -p ~/Developer ~/Vault ~/Personal
(cd ~/Developer && ~/env/bin/rditto SOURCE_MAC)
(cd ~/Vault && ~/env/bin/rditto SOURCE_MAC)
(cd ~/Personal && ~/env/bin/rditto SOURCE_MAC)
```

For each invocation, choose **Download** (`d`), review the dry run, then confirm. `rditto` uses `--delete`, so destination-only files will be removed; do not confirm if the destination contains newer work you need to keep. Keep pCloud sync for these destination folders unconfigured or paused while copying.

After copying, add the sync pairs above in pCloud Drive and let it finish reconciling. On a fresh setup without a source Mac, create these local folders and configure the same pairs to download their contents from pCloud. `~/pCloud Drive` is the virtual drive, not a folder to copy with `rditto`.

Keep everything private in `~/.secrets`, including API keys and personal Automation
files in `~/.secrets/Automation/`. On each Mac, configure pCloud to sync
`/Andrey/Secrets` directly to the local folder `~/.secrets`. No symlink is needed.
Keep directories owner-only (0700) and files owner-only (0600). Never commit
private files to this public repository.

## Step 2. Install apps and configure env

Sign in to the Mac App Store, then run:

```sh
cd ~/env
make preinstall-mac mac install-mac
```

Follow any manual instructions printed by the targets. `preinstall-mac` checks Homebrew and its PATH setup; `mac` links the configuration stored in env; `install-mac` installs Homebrew apps and tools, Mac App Store apps, Go tools, and npm packages. It also starts Syncthing through the Homebrew target.

For a partial rerun, use `make install-brew`, `make install-mas`, or `make install-common`. Keep the app inventory in the Makefile rather than maintaining a second list here. The initial installs in Step 1 are the bootstrap exceptions.

`make install-mac` also installs the user LaunchAgents. To set them all up again, run `make install-launch-agents` from your desktop session. It leaves unchanged, loaded agents alone. Add static plists to `config/launch-agents` to include them in this target.

When migrating, preserve any existing app configuration that has not yet been incorporated into env before running the configuration targets. Some targets replace configuration folders; others stop if an existing folder must be moved aside. Open a new terminal after setup so it picks up the shell configuration.

### AJAZZ AKP03

[Stream Dock software updates for macOS](https://ajazz.key123.vip/mac)

### Bluetooth foot pedal

The login agent runs `~/env/bin/apply-foot-pedal-mapping`. It maps the right pedal (Page Down) to F5 for Aqua Voice and the left pedal (Page Up) to F16. Set the pedal to Page Up / Page Down mode.

In Shortcuts, create a Bluetooth automation for **Bluetooth Music Pedal → Is Connected → Run Immediately**. Add a **Run Shell Script** action with `"$HOME/env/bin/apply-foot-pedal-mapping" --wait`. Shortcuts needs **Settings → Advanced → Allow Running Scripts** for this action. The automation restores the mapping when the pedal reconnects. The script waits up to five seconds for macOS to register the keyboard.

### Go build cache

`make install-mac` sets up an hourly `gocachetrim` LaunchAgent for your macOS account. To set it up separately, run `make install-gocachetrim-agent` from your desktop session. Each trim targets 50 GiB and keeps entries whose Go cache timestamps are less than two hours old, so the cache can stay above the target during heavy builds.

To trim now and check the result, run:

```sh
launchctl kickstart "gui/$(id -u)/com.andreyvit.gocachetrim"
tail -f ~/Library/Logs/gocachetrim.log
```

## Step 3. Configure apps

Restore accounts, licenses from 1Password, and existing app settings. Complete the manual setup below after installation and data migration.

### Keyboard Maestro

- Enter the license from 1Password.
- Enable Accessibility access for Keyboard Maestro and its engine.
- Use File → Start Syncing and select the **existing macro sync file** from the migrated/synced files. Check the source Mac for its location; do not create a separate empty sync file for the new Mac.
- Enable launching the engine at login.
- Disable “Include Applications in Status Menu”.
- Verify that macro groups and shortcuts have appeared, and try a familiar macro.

#### Folder cleanup

Preview on macOS 15 or later:

```sh
/opt/homebrew/bin/go run "$HOME/env/bin/folder-cleanup.go" --preview
```

The script archives Desktop screenshots and screen recordings up to 100 MB after 72 hours to `pcloud:Andrey/Screenshots/YYYY-MM`. It matches standard Mac and Simulator filenames. It checks the uploaded size and SHA-1 before moving the local copy to Trash. It also trashes visible, top-level regular files in Downloads after 72 hours if they are smaller than 100 MB. It skips common partial downloads. Keep incomplete torrents in a subfolder if the client writes them without a partial-download suffix.

`make install-mac` installs the folder cleanup agent. To install it on its own, run `make install-folder-cleanup-agent`. Cleanup runs daily at 5 a.m. local time. If the Mac is asleep, launchd runs it when the Mac wakes. The last scheduled run writes to `~/Library/Logs/folder-cleanup-scheduled.log`.

Stop an active run with `launchctl kill SIGTERM "gui/$(id -u)/com.andreyvit.folder-cleanup"`. The next scheduled run remains enabled.

The **Folder Cleanup** macro in Keyboard Maestro runs the preview manually and writes it to `~/Library/Logs/folder-cleanup.log`.

### Browsers and 1Password

- Sign in to Chrome and restore the browser profile.
- Enable the 1Password extensions in Safari and Chrome, and connect them to the desktop app.
- In Safari, show the full website address and enable web developer features.

### Editors and development tools

- Sublime Text and Sublime Merge: enter licenses from 1Password. Their user configuration is linked by `make mac`; enable Package Control in Sublime Text if needed and let packages restore.
- Zed: its configuration is linked by `make mac`; sign in and restore any required service connections.
- Xcode: launch it to complete first-run setup, add developer accounts, and download the platforms/simulators needed for current projects. The Makefile links snippets, themes, and key bindings from env. Enable line numbers and select the preferred synced theme; check editing and behavior preferences against the source Mac.
- Dash: launch at login, set the shortcut to ⌥Space, and download docsets for the tools currently in use.

### Automation and window management

- Hammerspoon: enable Accessibility access and reload the configuration linked from env.
- Rectangle Pro: restore the preferred window layouts and shortcuts, and enable the required Accessibility access.
- Hazel: enter the license from 1Password and restore existing rules from the source Mac. Check their folder paths against the new home folder before enabling them. Disable Hazel notifications.

### Transmit

- Enter the license from 1Password and restore saved connections from the source Mac.
- Set double-click to edit in an external editor.
- Set Sublime Text as the custom editor for `*`.

### Writing and notes

- Evernote: sign in and let notes sync. Restore the preferred note-list layout and shortcuts from the source Mac.
- iA Writer: restore access to the writing folders.
- Ulysses (Setapp; configuration target in the Makefile): launch it once, let its library and Tomorrow theme sync, then quit it and run `make ulysses` from `~/env`. This selects iA Writer Duo S and the Tomorrow theme. If configuring manually, select the same font and theme.

### Accounts and background services

- Sign in to the communication and productivity apps installed by the Makefile, including Telegram, Slack, and Zoom.
- Restore Syncthing device/folder connections if used on the source Mac; review local paths before enabling folder sync.
- Verify pCloud has finished reconciling the folder pairs from Step 1.
- Review login items so the intended automation and sync tools start automatically.

## Step 4. Configure macOS

Use System Settings to restore these preferences. Exact labels can vary by macOS version.

### Keyboard, language, and input

- Remap Caps Lock to Control using the built-in modifier-key settings.
- Set English (US) as the primary language and add Russian with the Russian - PC input source.
- Set region to United States, first day of week to Monday, measurement units to Metric, and short dates to ISO format (`YYYY-MM-DD`).
- Enable keyboard navigation across controls and show input sources in the menu bar.
- Enable spelling for English and Russian; disable smart quotes and dashes.
- Clear system shortcuts that conflict with app shortcuts. Restore Mission Control shortcuts: previous space ⌃⌘,; next space ⌃⌘.; Desktop 1 ⌥D.
- Restore Xcode app shortcuts: “Copy Method and Function Declarations” ⌃C and “Duplicate Lines” ⌘D.

### Desktop, pointing devices, and Finder

- Show scroll bars when scrolling; keep windows when quitting apps.
- Restore the desktop background from migrated files.
- Restore hot corners: bottom left starts the screen saver, bottom right puts the display to sleep, top right disables the screen saver.
- Enable tap to click on the trackpad. For a mouse, enable secondary click, smart zoom, and swiping between pages; disable the Mission Control gesture.
- In Finder, show the status bar, make new windows open the home folder, add the home folder to the sidebar, and search the current folder by default.
- Arrange the Dock around the apps actually in use.

### Accounts, sharing, and updates

- Enable the intended iCloud services; leave iCloud Mail off.
- Add FastMail and current work email/calendar/contact accounts.
- Configure Screen Sharing, File Sharing, and Remote Login for the access needed on this Mac.
- Enable automatic macOS and app updates.

## Step 5. Final checks

- Enable FileVault and the firewall, and require a password shortly after sleep or the screen saver starts.
- Configure Time Machine and verify the first backup completes.
- Adjust notifications after apps have launched: disable FaceTime sounds, Mail badges, Messages and Telegram alerts/sounds, and Hazel notifications.
- Check that migrated repositories and uncommitted work are present in `~/Developer`.
- Verify pCloud sync, Keyboard Maestro macros, editor settings, and SSH access.
