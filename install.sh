#!/usr/bin/env bash

REPO='sub0xdai/gocal-tui'
INSTALL_DIR="${GOCAL_INSTALL_DIR:-$HOME/.local/bin}"

die() {
	printf 'gocal install error: %s\n' "$1" >&2
	exit 1
}

detect_os() {
	local raw
	raw=$(uname -s) || die 'failed to detect OS'
	case "$raw" in
		Linux) printf 'linux' ;;
		Darwin) printf 'darwin' ;;
		*) die "unsupported OS: $raw" ;;
	esac
}

detect_arch() {
	local raw
	raw=$(uname -m) || die 'failed to detect architecture'
	case "$raw" in
		x86_64|amd64) printf 'amd64' ;;
		aarch64|arm64) printf 'arm64' ;;
		*) die "unsupported architecture: $raw" ;;
	esac
}

fetch() {
	local url="$1" dest="$2"
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL "$url" -o "$dest" || return 1
		return 0
	fi
	if command -v wget >/dev/null 2>&1; then
		wget -qO "$dest" "$url" || return 1
		return 0
	fi
	die 'curl or wget is required'
}

resolve_version() {
	if [[ -n "${GOCAL_VERSION:-}" ]]; then
		printf '%s' "$GOCAL_VERSION"
		return 0
	fi
	local api_url="https://api.github.com/repos/$REPO/releases/latest"
	local tmp="$1"
	fetch "$api_url" "$tmp" || die 'failed to query latest GitHub release'
	local line tag=''
	while IFS= read -r line; do
		if [[ "$line" == *'"tag_name"'* ]]; then
			tag="${line#*\"tag_name\"*: \"}"
			tag="${tag%%\"*}"
			break
		fi
	done < "$tmp"
	if [[ -z "$tag" ]]; then
		die 'no release tag found (set GOCAL_VERSION=vX.Y.Z)'
	fi
	printf '%s' "$tag"
}

sha256_file() {
	local path="$1"
	local out
	if command -v sha256sum >/dev/null 2>&1; then
		out=$(sha256sum "$path") || return 1
	elif command -v shasum >/dev/null 2>&1; then
		out=$(shasum -a 256 "$path") || return 1
	else
		die 'sha256sum or shasum is required'
	fi
	printf '%s' "${out%% *}"
}

verify_checksum() {
	local sums_file="$1" archive="$2" archive_path="$3"
	local expected='' sum name
	while IFS=' ' read -r sum name; do
		name="${name#\*}"
		if [[ "$name" == "$archive" ]]; then
			expected="$sum"
			break
		fi
	done < "$sums_file"
	if [[ -z "$expected" ]]; then
		die "checksum entry missing for $archive"
	fi
	local actual
	actual=$(sha256_file "$archive_path") || die 'checksum calculation failed'
	if [[ "$actual" != "$expected" ]]; then
		die "checksum mismatch for $archive"
	fi
}

main() {
	local os arch tmp version archive base_url
	os=$(detect_os) || exit 1
	arch=$(detect_arch) || exit 1
	tmp=$(mktemp -d) || die 'failed to create temp directory'
	trap 'rm -rf "$tmp"' EXIT

	version=$(resolve_version "$tmp/release.json") || exit 1
	archive="gocal_${os}_${arch}.tar.gz"
	base_url="https://github.com/$REPO/releases/download/$version"

	printf 'Downloading gocal %s (%s/%s)...\n' "$version" "$os" "$arch"
	fetch "$base_url/$archive" "$tmp/$archive" || die "download failed: $archive"
	fetch "$base_url/checksums.txt" "$tmp/checksums.txt" ||
		die 'download failed: checksums.txt'

	verify_checksum "$tmp/checksums.txt" "$archive" "$tmp/$archive" || exit 1

	tar -xzf "$tmp/$archive" -C "$tmp" || die "failed to extract $archive"
	mkdir -p "$INSTALL_DIR" || die "failed to create $INSTALL_DIR"
	install -m 755 "$tmp/gocal" "$INSTALL_DIR/gocal" ||
		die "failed to install to $INSTALL_DIR/gocal"

	printf 'Installed gocal %s to %s/gocal\n' "$version" "$INSTALL_DIR"
	case ":$PATH:" in
		*":$INSTALL_DIR:"*) ;;
		*) printf 'Add %s to your PATH to run gocal.\n' "$INSTALL_DIR" ;;
	esac
}

main "$@"
