#!/bin/sh
# Installs the latest aviator release into ~/.local/bin, puts it on PATH, and checks that new shells
# (including the ones coding agents start) find it. Run it again to upgrade.
# AVIATOR_RELEASE_CHANNEL=nightly installs the newest nightly instead.
set -eu

repo="https://github.com/aviator-co/aviator-cli"
dir="$HOME/.local/bin"
marker="# added by the aviator installer"

download() {
	os=$(uname -s | tr '[:upper:]' '[:lower:]')
	case "$os" in
	darwin | linux) ;;
	*)
		echo "aviator: unsupported OS $os; download a release from $repo/releases" >&2
		exit 1
		;;
	esac
	case "$(uname -m)" in
	x86_64 | amd64) arch=x86_64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*)
		echo "aviator: unsupported architecture $(uname -m)" >&2
		exit 1
		;;
	esac

	case "${AVIATOR_RELEASE_CHANNEL:-stable}" in
	stable)
		tag=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$repo/releases/latest")
		tag=${tag##*/}
		;;
	nightly)
		tag=$(curl -fsSL "$repo/releases.atom" | sed -n 's|.*/releases/tag/\([^"]*-nightly\)".*|\1|p' | head -n 1)
		if [ -z "$tag" ]; then
			echo "aviator: couldn't find the newest nightly on GitHub" >&2
			exit 1
		fi
		;;
	*)
		echo "aviator: AVIATOR_RELEASE_CHANNEL must be stable or nightly" >&2
		exit 1
		;;
	esac
	archive="aviator-cli_${tag#v}_${os}_${arch}.tar.gz"

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	curl -fsSL -o "$tmp/$archive" "$repo/releases/download/$tag/$archive"
	curl -fsSL -o "$tmp/checksums.txt" "$repo/releases/download/$tag/checksums.txt"

	expected=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
	if command -v sha256sum >/dev/null 2>&1; then
		actual=$(sha256sum "$tmp/$archive")
	else
		actual=$(shasum -a 256 "$tmp/$archive")
	fi
	if [ -z "$expected" ] || [ "${actual%% *}" != "$expected" ]; then
		echo "aviator: checksum mismatch for $archive" >&2
		exit 1
	fi

	tar -xzf "$tmp/$archive" -C "$tmp" aviator
	mkdir -p "$dir"
	cp "$tmp/aviator" "$dir/.aviator.new"
	chmod 755 "$dir/.aviator.new"
	mv -f "$dir/.aviator.new" "$dir/aviator"
	echo "Installed aviator $tag to $dir/aviator"
}

user_shell() {
	if [ -n "${SHELL:-}" ] && [ -x "$SHELL" ]; then
		echo "$SHELL"
	else
		echo /bin/sh
	fi
}

# found_by prints what `aviator` resolves to in a fresh shell started with the given flags,
# from a clean environment so this installer's own PATH can't hide a problem.
found_by() {
	env -i HOME="$HOME" USER="${USER:-}" TERM=dumb PATH=/usr/bin:/bin:/usr/sbin:/sbin ${XDG_CONFIG_HOME:+XDG_CONFIG_HOME="$XDG_CONFIG_HOME"} \
		"$(user_shell)" "$1" -c 'command -v aviator' </dev/null 2>/dev/null | tail -n 1 || true
}

missing_modes() {
	modes="login interactive"
	case "$(basename "$(user_shell)")" in
	zsh | bash | fish) ;;
	*) modes=login ;;
	esac
	for mode in $modes; do
		found=$(found_by "-$(echo "$mode" | cut -c1)")
		[ "$found" = "$dir/aviator" ] || echo "$mode:${found:-nothing}"
	done
}

append_once() {
	if [ -f "$1" ] && grep -qF "$marker" "$1"; then
		return
	fi
	mkdir -p "$(dirname "$1")"
	printf '\n%s\n%s\n' "$marker" "$2" >>"$1"
	echo "Added $dir to PATH in $1"
}

add_to_path() {
	# shellcheck disable=SC2016
	line='case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) export PATH="$HOME/.local/bin:$PATH" ;; esac'
	case "$(basename "$(user_shell)")" in
	zsh)
		append_once "$HOME/.zshenv" "$line"
		# login shells: path_helper (macOS) reorders and /etc/zsh/zprofile (Alpine) resets PATH after .zshenv
		# shellcheck disable=SC2016
		append_once "${ZDOTDIR:-$HOME}/.zprofile" 'export PATH="$HOME/.local/bin:$PATH"'
		;;
	bash)
		append_once "$HOME/.bashrc" "$line"
		append_once "$HOME/.profile" "$line"
		if [ -f "$HOME/.bash_profile" ]; then
			append_once "$HOME/.bash_profile" "$line"
		fi
		;;
	fish)
		# shellcheck disable=SC2016
		append_once "${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d/aviator.fish" \
			'contains "$HOME/.local/bin" $PATH; or set -gx PATH "$HOME/.local/bin" $PATH'
		;;
	*) append_once "$HOME/.profile" "$line" ;;
	esac
}

known_shell() {
	case "$(basename "$(user_shell)")" in
	zsh | bash | fish | sh | dash | ash | ksh | mksh) return 0 ;;
	esac
	return 1
}

next_step() {
	[ -z "$upgrade" ] || return 0
	case ":$PATH:" in
	*":$dir:"*) echo "Next, run \`aviator init\` to set up your coding agents and sign in." ;;
	*) echo "Next, open a new terminal and run \`aviator init\` to set up your coding agents and sign in." ;;
	esac
}

main() {
	upgrade=
	[ ! -e "$dir/aviator" ] || upgrade=1
	download
	if ! known_shell; then
		case ":$PATH:" in
		*":$dir:"*) ;;
		*) echo "aviator: put $dir on PATH in your $(basename "$(user_shell)") startup file, then restart any running coding agents." >&2 ;;
		esac
		next_step
		return
	fi
	if [ -n "$(missing_modes)" ]; then
		add_to_path
		echo "Restart any running Claude Code, Codex or Cursor sessions so they pick up the new PATH."
	fi
	missing=$(missing_modes)
	if [ -n "$missing" ]; then
		echo "aviator: new $(basename "$(user_shell)") shells won't run $dir/aviator, so coding agents won't either:" >&2
		echo "$missing" | while IFS=: read -r mode found; do
			echo "  $mode shell: aviator is $found" >&2
		done
		echo "Put $dir first on PATH in your shell's startup file, then open a new terminal." >&2
		next_step
		exit 1
	fi
	echo "New shells, including the ones Claude Code, Codex and Cursor start, find aviator at $dir/aviator."
	next_step
}

main
