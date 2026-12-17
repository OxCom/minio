#!/usr/bin/env bash
# Build KES (the MinIO key encryption service) at a pinned release, for the
# test scripts that run MinIO against a KES server in --dev mode.
#
# minio/kes is archived, so the scripts no longer download
# releases/latest from it: they build the fork aursu/minio-kes, pinned by
# tag and commit, the way its release builds it (.goreleaser.yml: ./cmd/kes,
# CGO_ENABLED=0, -trimpath, -ldflags "-s -w") (fork/notes/176-kes-from-fork.md).
#
# Usage: install-kes.sh <kes-destination>
#
# A test that needs another KES on purpose sets KES_RELEASE_TAG and
# KES_COMMIT together.
set -euo pipefail

readonly DEFAULT_RELEASE_TAG="2025-03-12T09-35-18Z"
readonly DEFAULT_COMMIT="3516828509b215fe55dde6676f219f79f101aea8"

KES_GIT_URL="${KES_GIT_URL:-https://github.com/aursu/minio-kes}"
KES_RELEASE_TAG="${KES_RELEASE_TAG:-}"
KES_COMMIT="${KES_COMMIT:-}"

SOURCE_DIR=""
cleanup() { [[ -z $SOURCE_DIR ]] || rm -rf "$SOURCE_DIR"; }
trap cleanup EXIT

die() {
	printf 'install-kes: %s\n' "$1" >&2
	exit 1
}

# Creates the parent directory, as callers install into e.g. $GOPATH/bin.
absolute_path() {
	local parent
	mkdir -p -- "$(dirname -- "$1")"
	parent="$(cd -- "$(dirname -- "$1")" && pwd)" || die "cannot enter $(dirname -- "$1")"
	printf '%s/%s\n' "$parent" "$(basename -- "$1")"
}

main() {
	[[ $# -eq 1 ]] || die "usage: install-kes.sh <kes-destination>"
	local kes_destination
	kes_destination="$(absolute_path "$1")"

	if [[ -z $KES_RELEASE_TAG && -z $KES_COMMIT ]]; then
		KES_RELEASE_TAG="$DEFAULT_RELEASE_TAG"
		KES_COMMIT="$DEFAULT_COMMIT"
	elif [[ -z $KES_RELEASE_TAG || -z $KES_COMMIT ]]; then
		die "set KES_RELEASE_TAG and KES_COMMIT together"
	fi

	SOURCE_DIR="$(mktemp -d)"
	git -C "$SOURCE_DIR" init --quiet
	git -C "$SOURCE_DIR" fetch --quiet --depth 1 "$KES_GIT_URL" "$KES_COMMIT" ||
		die "cannot fetch $KES_COMMIT from $KES_GIT_URL"
	git -C "$SOURCE_DIR" checkout --quiet FETCH_HEAD

	# Build to a temporary name, so a failed build never leaves a file the
	# callers' "[ -f ./kes ]" check would take for an installed binary.
	(cd "$SOURCE_DIR" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$SOURCE_DIR/kes.bin" ./cmd/kes) ||
		die "cannot build kes $KES_RELEASE_TAG ($KES_COMMIT)"
	mv -f -- "$SOURCE_DIR/kes.bin" "$kes_destination"

	printf 'install-kes: kes %s (%s) -> %s\n' "$KES_RELEASE_TAG" "${KES_COMMIT:0:12}" "$kes_destination"
}

main "$@"
