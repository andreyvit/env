.PHONY: help preinstall-mac preinstall-linux mac linux common install-mac install-common
.PHONY: install-brew install-mas install-gopkg install-npm preinstall-env-symlink preinstall-me-symlink preinstall-brew
.PHONY: install-oneleet
.PHONY: install-gocachetrim install-gocachetrim-agent install-oneatatime
.PHONY: install-launch-agents install-folder-cleanup-agent
.PHONY: zshconfig sshconfig gitconfig gemconfig psqlrc tmuxconf emacsconfig agent-skills agent-instructions zedconfig cmuxconfig
.PHONY: xcode sublime-symlink sublime-packages sublime-merge-packages hammerspoon karabiner-elements ulysses
.PHONY: retired-kwm retired-itunes

BREW = HOMEBREW_NO_ASK=1 brew
GOCACHETRIM_PACKAGE = github.com/dotwaffle/gocachetrim@latest

help:
	@echo "make preinstall-mac mac install-mac"
	@echo "make install-oneleet  # Oneleet Agent for work Macs"
	@echo "make install-launch-agents"
	@echo "make preinstall-linux linux"
	@echo "make ulysses  # after launching Ulysses once"
	@echo ""
	@echo "NOTE:"
	@echo ""
	@echo "* Preinstall phases will require manual intervention."
	@echo "* As soon as 1Password is installed, configure it and save ssh key."
	@echo "* See MacSetup.md and manual/ for manual configuration steps."
	@echo ""

preinstall-mac: preinstall-env-symlink preinstall-me-symlink preinstall-brew
preinstall-linux:

mac: common zedconfig cmuxconfig sublime-symlink sublime-packages sublime-merge-packages xcode hammerspoon
linux: common
common: zshconfig sshconfig gitconfig gemconfig psqlrc tmuxconf emacsconfig agent-skills agent-instructions

install-mac: install-brew install-mas install-common install-launch-agents
install-common: install-gopkg install-npm

install-oneleet:
	@set -eu; \
		test "$$(uname -s)" = Darwin || { echo "Oneleet Agent target requires macOS" >&2; exit 1; }; \
		if [ -d /Applications/Oneleet.app ]; then echo "Oneleet Agent is already installed"; exit 0; fi; \
		tmp=$$(mktemp -d -t oneleet); \
		trap 'rm -rf "$$tmp"' EXIT; \
		pkg="$$tmp/Oneleet.pkg"; \
		curl -fLsS --retry 2 -o "$$pkg" https://api.oneleet.com/api/v1/agent/installers/macos; \
		/usr/sbin/spctl --assess --type install "$$pkg"; \
		sudo /usr/sbin/installer -pkg "$$pkg" -target /

preinstall-env-symlink:
	test -d ~/env || ln -s ~/Library/'Mobile Documents/com~apple~CloudDocs/env' ~/

preinstall-me-symlink:
	test -e ~/me || ln -s 'Library/Mobile Documents/com~apple~CloudDocs/Me' ~/me

preinstall-brew:
	which brew || /bin/bash -c "$$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"
	grep /opt/homebrew/bin /etc/paths || { echo "*** Manually prepend /opt/homebrew/bin to /etc/paths (probably after /usr/local/bin but before the rest) ***"; exit 1; }

zshconfig:
	rm -f ~/.zshrc ~/.zshenv
	ln -s ~/env/config/zshenv ~/.zshenv
	ln -s ~/env/config/zshrc ~/.zshrc

sshconfig:
	mkdir -p -m 700 ~/.ssh
	mkdir -p -m 700 ~/.ssh/control
	rm -f ~/.ssh/config
	ln -s ~/env/config/ssh-config ~/.ssh/config

gitconfig:
	rm -f ~/.gitconfig
	ln -s ~/env/config/gitconfig ~/.gitconfig

gemconfig:
	rm -f ~/.gemrc
	ln -s ~/env/config/gemrc ~/.gemrc

psqlrc:
	rm -f ~/.psqlrc
	ln -s ~/env/config/psqlrc ~/.psqlrc

tmuxconf:
	rm -f ~/.tmux.conf
	ln -s ~/env/config/tmux.conf ~/.tmux.conf

emacsconfig:
	rm -f ~/.emacs
	ln -s ~/env/config/emacs ~/.emacs

agent-skills:
	@set -e; \
		mkdir -p ~/.agents/skills ~/.claude/skills ~/.gemini/config; \
		seen=":"; \
		for root in "$(CURDIR)/skills" "$(CURDIR)"/skills.d/*; do \
			if [ ! -d "$$root" ]; then \
				if [ -L "$$root" ]; then printf 'warning: broken skills root, skipped: %s\n' "$$root" >&2; fi; \
				continue; \
			fi; \
			for skill in "$$root"/*; do \
				[ -f "$$skill/SKILL.md" ] || continue; \
				name=$$(basename "$$skill"); \
				case "$$seen" in *:"$$name":*) continue ;; esac; \
				seen="$$seen$$name:"; \
				for dir in ~/.agents/skills ~/.claude/skills; do \
					dest="$$dir/$$name"; \
					if [ -e "$$dest" ] && [ ! -L "$$dest" ]; then \
						echo "$$dest exists and is not a symlink; move it aside first" >&2; \
						exit 1; \
					fi; \
					ln -sfn "$$skill" "$$dest"; \
				done; \
			done; \
		done; \
		skills_cfg="$(CURDIR)/config/gemini-skills.json"; \
		if [ -e ~/.gemini/config/skills.json ] && [ ! -L ~/.gemini/config/skills.json ]; then \
			echo "~/.gemini/config/skills.json exists and is not a symlink; move it aside first" >&2; \
			exit 1; \
		fi; \
		ln -sfn "$$skills_cfg" ~/.gemini/config/skills.json; \
		[ ! -L ~/.gemini/antigravity/skills ] || rm -f ~/.gemini/antigravity/skills; \
		for provider in ~/.t3/userdata/providers/antigravity/*; do \
			[ -d "$$provider/config" ] || continue; \
			dest="$$provider/config/skills.json"; \
			if [ -e "$$dest" ] && [ ! -L "$$dest" ]; then \
				if [ ! -f "$$dest" ] || ! jq -e --arg path "$$HOME/.gemini/config/skills.json" '. == {inherits: [{path: $$path}]}' "$$dest" >/dev/null 2>&1; then \
					echo "$$dest exists and is not a symlink; move it aside first" >&2; \
					exit 1; \
				fi; \
			else \
				ln -sfn ~/.gemini/config/skills.json "$$dest"; \
			fi; \
			[ ! -L "$$provider/antigravity-acp/skills" ] || rm -f "$$provider/antigravity-acp/skills"; \
		done

agent-instructions:
	@set -e; \
		source="$(CURDIR)/config/USER-LOCAL-AGENTS.md"; \
		set -- ~/.codex/AGENTS.md ~/.claude/CLAUDE.md ~/.grok/AGENTS.md \
			~/.gemini/AGENTS.md ~/.config/opencode/AGENTS.md; \
		for destination do \
			if [ -e "$$destination" ] && [ ! -L "$$destination" ]; then \
				if [ ! -f "$$destination" ] || [ -s "$$destination" ]; then \
					echo "$$destination exists and is not an empty file or symlink; move it aside first" >&2; \
					exit 1; \
				fi; \
			fi; \
		done; \
		for destination do \
			mkdir -p "$${destination%/*}"; \
			ln -sfn "$$source" "$$destination"; \
		done

zedconfig:
	mkdir -p ~/.config
	@test ! -e ~/.config/zed || test -L ~/.config/zed || \
		{ echo "~/.config/zed exists and is not a symlink; move it aside first"; exit 1; }
	ln -sfn ~/env/config/zed ~/.config/zed

cmuxconfig:
	mkdir -p ~/.config
	@test ! -e ~/.config/cmux || test -L ~/.config/cmux || \
		{ echo "~/.config/cmux exists and is not a symlink; move it aside first"; exit 1; }
	ln -sfn ~/env/config/cmux ~/.config/cmux

xcode:
	mkdir -p ~/Library/Developer/Xcode/UserData/

	rm -rf ~/Library/Developer/Xcode/UserData/CodeSnippets
	ln -s ~/env/XcodeUserData/CodeSnippets ~/Library/Developer/Xcode/UserData/

	rm -rf ~/Library/Developer/Xcode/UserData/FontAndColorThemes
	ln -s ~/env/XcodeUserData/FontAndColorThemes ~/Library/Developer/Xcode/UserData/

	rm -rf ~/Library/Developer/Xcode/UserData/KeyBindings
	ln -s ~/env/XcodeUserData/KeyBindings ~/Library/Developer/Xcode/UserData/

sublime-symlink:
	rm -rf ~/env/bin/subl
	ln -s /Applications/Sublime\ Text.app/Contents/SharedSupport/bin/subl ~/env/bin/

sublime-packages:
	mkdir -p ~/"Library/Application Support/Sublime Text/Packages"
	rm -rf ~/"Library/Application Support/Sublime Text/Packages/User"
	ln -s ~/env/Sublime/User ~/"Library/Application Support/Sublime Text/Packages/User"

sublime-merge-packages:
	mkdir -p ~/"Library/Application Support/Sublime Merge/Packages"
	@test ! -e ~/"Library/Application Support/Sublime Merge/Packages/User" || test -L ~/"Library/Application Support/Sublime Merge/Packages/User" || \
		{ echo "Sublime Merge Packages/User exists and is not a symlink; move it aside first"; exit 1; }
	ln -sfn ~/env/SublimeMerge/User ~/"Library/Application Support/Sublime Merge/Packages/User"

hammerspoon:
	rm -rf ~/.hammerspoon
	ln -s ~/env/config/hammerspoon ~/.hammerspoon

karabiner-elements:
	mkdir -p  ~/.config/karabiner/
	rm -f  ~/.config/karabiner/karabiner.json
	ln -s ~/env/config/karabiner.json ~/.config/karabiner/karabiner.json

ulysses:
	@! pgrep -x Ulysses >/dev/null || \
		{ echo "*** Quit Ulysses before configuring it ***"; exit 1; }
	@preferences="$(HOME)/Library/Group Containers/X5AZV975AG.com.soulmen.shared/Ulysses/Settings/LocalPreferences.plist"; \
		test -f "$$preferences" || \
			{ echo "*** Launch Ulysses once before configuring it ***"; exit 1; }; \
		/usr/bin/plutil -replace editor.fontName -string iAWriterDuoS-Regular "$$preferences"; \
		for domain in com.soulmen.ulysses-setapp com.soulmen.ulysses3; do \
			theme_root="$(HOME)/Library/Containers/$$domain/Data/Library/Application Support/Ulysses/Themes"; \
			theme_file=$$(/usr/bin/grep -l 'displayName="Tomorrow"' "$$theme_root"/*/Theme.xml 2>/dev/null | /usr/bin/head -n 1); \
			test -z "$$theme_file" || break; \
		done; \
		test -n "$$theme_file" || \
			{ echo "*** Let Ulysses sync or install the Tomorrow theme first ***"; exit 1; }; \
		theme_id=$$(/usr/bin/basename "$$(/usr/bin/dirname "$$theme_file")" ._ultheme); \
		/usr/bin/defaults write "$$domain" themes -dict currentTheme "$$theme_id"

retired-kwm:
	rm -rf ~/.kwm
	ln -s ~/env/config/kwm ~/.kwm

retired-itunes:
	rm -rf ~/Library/iTunes/Scripts
	mkdir -p ~/Library/iTunes
	ln -s ~/env/iTunesScripts ~/Library/iTunes/Scripts

install-brew:
	# most important
	$(BREW) install rsync
	$(BREW) install syncthing
	$(BREW) services start syncthing
	$(BREW) install --cask 1password-cli
	$(BREW) install mas
	$(BREW) install --cask chatgpt
	$(BREW) install --cask heynote
	$(BREW) install --cask hammerspoon
	$(BREW) install --cask secretive
	$(BREW) install --cask keyboard-maestro
	$(BREW) install --cask sublime-text
	$(BREW) install --cask sublime-merge
	$(BREW) install --cask iterm2
	$(BREW) install --cask rectangle-pro
	$(BREW) install --cask transmit
	$(BREW) install --cask zoom
	$(BREW) install --cask telegram
	$(BREW) install --cask telegram-desktop
	$(BREW) install --cask dash
	$(BREW) install --cask workflowy
	$(BREW) install --cask google-chrome
	$(BREW) install --cask battery
	$(BREW) install --cask zed
	# core dev tools
	$(BREW) install atuin
	$(BREW) install fzf
	$(BREW) install zoxide
	$(BREW) install mosh
	$(BREW) install go
	$(BREW) install node
	$(BREW) install deno
	$(BREW) install anomalyco/tap/opencode
	$(BREW) install can1357/tap/omp
	$(BREW) install uv
	$(BREW) install direnv
	$(BREW) install pt
	$(BREW) install watch
	$(BREW) install cmake
	$(BREW) install graphviz
	$(BREW) install xcodegen
	$(BREW) install tailwindcss
	# various tools
	$(BREW) install asciinema
	$(BREW) install wget
	$(BREW) install autojump
	$(BREW) install figlet
	$(BREW) install up
	$(BREW) install cloc
	$(BREW) install rlwrap
	$(BREW) install icdiff
	$(BREW) install s3cmd
	$(BREW) install tree
	$(BREW) install awscli
	$(BREW) install ffmpeg
	$(BREW) install rclone
	$(BREW) install restic
	$(BREW) install glow
	$(BREW) install qsv
	$(BREW) install xsv
	$(BREW) install virtualenv
	$(BREW) install cocoapods
	# $(BREW) install jq
	# $(BREW) install hub
	# $(BREW) install swiftlint
	# $(BREW) install heroku
	# casks
	$(BREW) install --cask aqua-voice
	$(BREW) install --cask asana
	$(BREW) install --cask carbon-copy-cloner
	$(BREW) install --cask daisydisk
	$(BREW) install --cask keyboard-cleaner
	$(BREW) install --cask hex-fiend
	# $(BREW) install --cask visual-studio-code
	$(BREW) install --cask hazel
	$(BREW) install --cask ngrok
	$(BREW) install --cask sf-symbols
	$(BREW) install --cask transmission
	$(BREW) install --cask optimage
	$(BREW) install --cask trezor-suite
	$(BREW) install --cask omnioutliner
	$(BREW) install --cask prismlauncher
	# $(BREW) install --cask krisp

	# fonts
	$(BREW) install --cask font-jetbrains-mono
	$(BREW) install --cask font-victor-mono
	$(BREW) install --cask font-ia-writer-duo
	$(BREW) install --cask font-ia-writer-mono
	$(BREW) install --cask font-ia-writer-quattro

	# large downloads
	# $(BREW) install --cask android-studio

	$(BREW) tap tinygo-org/tools
	$(BREW) trust --formula tinygo-org/tools/tinygo
	$(BREW) install tinygo-org/tools/tinygo

install-mas:
	mas install 803453959      # Slack
	mas install 406056744      # Evernote
	mas install 1388020431     # DevCleaner
	mas install 1006087419     # SnippetsLab
	mas install 775737590      # iA Writer
	mas install 488764545      # The Clock
	mas install 412155298      # Nag

	mas install 425424353      # The Unarchiver
	mas install 1475387142     # Tailscale
	mas install 987045856      # FTPServer

	mas install 1365531024     # 1Blocker
	mas install 1188020834     # OverPicture
	mas install 1160374471     # PiPifier
	-mas install 1376402589    # StopTheMadness (legacy)
	mas install 1569813296     # 1Password for Safari
	mas install 1622835804     # Kagi Search
	mas install 1549370672     # Save to Raindrop.io
	mas install 1136220934     # Infuse

	mas install 1489816366     # Mic Drop — mute
	mas install 1508732804     # Soulver 3
	mas install 1499198946     # Structured
	mas install 6747497179     # Marked
	mas install 6739505345     # Hyperspace
	mas install 920404675      # Monodraw

	# mas install 1278508951     # Trello
	# mas install 904280696      # Things
	# mas install 961632517      # Be Focused Pro
	## apple
	mas install 497799835      # Xcode
	mas install 1289583905     # Pixelmator Pro
	mas install 361309726      # Pages
	mas install 361304891      # Numbers
	# mas install 361285480      # Keynote
	# mas install 408981434      # iMovie
	# mas install 682658836      # GarageBand
	# mas install 634148309      # Logic Pro X
	## microsoft
	# mas install 823766827      # OneDrive
	mas install 1295203466     # Windows App
	# mas install 462054704      # Microsoft Word
	# mas install 462058435      # Microsoft Excel
	# mas install 462062816      # Microsoft PowerPoint
	# mas install 784801555      # Microsoft OneNote
	## development
	mas install 899247664      # TestFlight
	mas install 6476452351     # DevHub
	## games/entertainment
	# mas install 1141323850     # C. Anatomy 2021
	# mas install 1464649839     # Butter Royale
	# mas install 1489275350     # Crossy Road Castle
	mas install 1541482816     # PSWD
	-mas install 482898991     # LiveReload (legacy)
	-mas install 1057705278    # ColorSquid — mix colors (legacy)
	-mas install 960391457     # BayIcons (legacy)
	-mas install 1296180121    # Iris (legacy)
	# mas install 1176895641     # Spark
	mas install 556381974      # IconFly
	mas install 867814185      # Acana QR Code Generator
	mas install 1485436674     # A Companion for SwiftUI
	mas install 640199958      # Developer
	mas install 929960914      # Timer RH
	# mas install 1380446739     # InjectionIII
	-mas install 452840086     # Receigen (legacy)
	-mas install 539188678     # Unique Code Generator (legacy)
	mas install 1091189122     # Bear
	mas install 1153157709     # Speedtest
	mas install 905953485      # NordVPN
	mas install 1663047912     # Screens 5
	mas install 6740315592     # Spokenly

install-gopkg: install-gocachetrim install-oneatatime
	go install github.com/cortesi/modd/cmd/modd@latest
	go install golang.org/x/tools/gopls@latest

install-oneatatime:
	GOBIN="$(HOME)/go/bin" go install ./bin/oneatatime.go

install-gocachetrim:
	go install $(GOCACHETRIM_PACKAGE)

install-launch-agents: install-gocachetrim-agent
	@set -e; \
		for plist in config/launch-agents/*.plist; do \
			[ -f "$$plist" ] || continue; \
			bin/install-launch-agent "$$plist"; \
		done

install-folder-cleanup-agent:
	bin/install-launch-agent config/launch-agents/com.andreyvit.folder-cleanup.plist

install-gocachetrim-agent:
	@set -eu; \
		go_bin=$$(go env GOBIN); \
		if [ -z "$$go_bin" ]; then go_path=$$(go env GOPATH); go_bin="$${go_path%%:*}/bin"; fi; \
		if [ ! -x "$$go_bin/gocachetrim" ]; then go install $(GOCACHETRIM_PACKAGE); fi; \
		go_cache=$$(go env GOCACHE); \
		tmp=$$(mktemp -t gocachetrim-agent); \
		trap 'rm -f "$$tmp"' EXIT; \
		cp config/gocachetrim/com.andreyvit.gocachetrim.plist.in "$$tmp"; \
		plutil -insert ProgramArguments.0 -string "$$go_bin/gocachetrim" "$$tmp"; \
		plutil -insert ProgramArguments.2 -string "$$go_cache" "$$tmp"; \
		plutil -replace StandardErrorPath -string "$$HOME/Library/Logs/gocachetrim.log" "$$tmp"; \
		bin/install-launch-agent "$$tmp"

install-npm:
	npm install -g linearis
