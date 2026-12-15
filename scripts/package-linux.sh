#!/usr/bin/env bash
# Builds .deb and .rpm packages from the Linux archives in dist/, and adds
# them to dist/SHA256SUMS.txt.
# Usage: VERSION=1.2.3 scripts/package-linux.sh  (run scripts/release-binaries.sh first)
# Needs nfpm: go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.41.3
set -euo pipefail
: "${VERSION:?set VERSION, e.g. 1.2.3}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
command -v nfpm >/dev/null || { echo "nfpm is required: go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.41.3" >&2; exit 1; }

# A pre-release such as 1.2.0-beta.1 is 1.2.0~beta.1, which apt and dnf sort
# before 1.2.0. sed, not ${VERSION/-/~}: bash tilde-expands that "~".
PKG_VERSION="$(printf '%s' "$VERSION" | sed 's/-/~/')"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# The game runner and emulators, built once by the "Game emulators" and
# "Arcade emulator" workflows. A release fails without them
# (REQUIRE_GAMES=1); other builds, such as a pull request's before its
# emulators are published, leave games out and say so.
games_tag="$(sh games/cores-tag.sh games)"
mame_v="$(sed -n 's/^version=//p' games/mame.txt)"
mame_c="$(sed -n 's/^commit=//p' games/mame.txt | cut -c1-7)"
mame_b="$(sed -n 's/^build=//p' games/mame.txt)"
mame_tag="mame-core-$mame_v-$mame_c${mame_b:+-$mame_b}"
releases="https://github.com/yeixio/matinee/releases/download"
# fetch_games ARCH DIR: the emulators for ARCH (amd64, arm64, arm) into DIR.
fetch_games() {
  local arch=$1 dir=$2 f="matinee-games-linux-$1.tar.xz"
  mkdir -p "$dir"
  if ! curl -fsSL -o "$work/$f" "$releases/$games_tag/$f" ||
    ! curl -fsSL -o "$work/games-SHA256SUMS" "$releases/$games_tag/SHA256SUMS"; then
    return 1
  fi
  (cd "$work" && grep " $f\$" games-SHA256SUMS | sha256sum -c -) >/dev/null
  tar -xJf "$work/$f" -C "$dir"
  case $arch in amd64 | arm64)
    local m="mame_libretro-$arch.so.xz"
    if curl -fsSL -o "$work/$m" "$releases/$mame_tag/$m" &&
      curl -fsSL -o "$work/mame-SHA256SUMS" "$releases/$mame_tag/SHA256SUMS"; then
      (cd "$work" && grep " $m\$" mame-SHA256SUMS | sha256sum -c -) >/dev/null
      xz -d -c "$work/$m" > "$dir/cores/mame_libretro.so"
      curl -fsSL -o "$dir/licenses/mame.txt" "$releases/$mame_tag/mame-COPYING.txt"
    elif [ -n "${REQUIRE_GAMES:-}" ]; then
      echo "no $mame_tag release: the arcade emulator is missing" >&2
      exit 1
    fi
    ;;
  esac
}

# archive arch, deb arch, rpm arch (empty: no rpm), emulators' arch
targets=(
  "amd64 amd64 x86_64 amd64"
  "arm64 arm64 aarch64 arm64"
  # Fedora and RHEL dropped 32-bit ARM, so armv7 is deb only.
  "armv7 armhf - arm"
)
built=0
for t in "${targets[@]}"; do
  read -r arch debarch rpmarch gamesarch <<<"$t"
  name="matinee_${VERSION}_linux_${arch}"
  if [ ! -f "dist/$name.tar.gz" ]; then
    echo "skipping linux/$arch: no dist/$name.tar.gz"
    continue
  fi
  tar -C "$work" -xzf "dist/$name.tar.gz"
  games=""
  if fetch_games "$gamesarch" "$work/games-$arch"; then
    games="  - src: $work/games-$arch
    dst: /usr/lib/matinee/games
    type: tree"
  elif [ -n "${REQUIRE_GAMES:-}" ]; then
    echo "no $games_tag release: the game emulators for $arch are missing" >&2
    exit 1
  else
    echo "no $games_tag release: linux/$arch packaged without games"
  fi
  cfg="$work/$arch.yaml"
  cat > "$cfg" <<YAML
name: matinee
arch: ${debarch}
platform: linux
version: "${PKG_VERSION}"
maintainer: YEIXIO LLC <hello@yeix.io>
description: |-
  Self-hosted media server for movies, TV and music
  A fast, free and open source, self-hosted media server for your movies, TV
  and music. Runs as matinee.service on port 7171, with its data in
  /var/lib/matinee.
homepage: https://matinee.yeix.io
license: AGPL-3.0-or-later
section: video
contents:
  - src: ${work}/${name}/matinee
    dst: /usr/bin/matinee
    file_info:
      mode: 0755
  - src: ${ROOT}/packaging/linux/matinee.service
    dst: /usr/lib/systemd/system/matinee.service
  - src: ${ROOT}/packaging/linux/matinee-update.path
    dst: /usr/lib/systemd/system/matinee-update.path
  - src: ${ROOT}/packaging/linux/matinee-update.service
    dst: /usr/lib/systemd/system/matinee-update.service
  - src: ${ROOT}/packaging/linux/update.sh
    dst: /usr/lib/matinee/update.sh
    file_info:
      mode: 0755
  - src: ${ROOT}/packaging/linux/matinee.env
    dst: /etc/matinee/matinee.env
    type: config|noreplace
    file_info:
      mode: 0640
  - src: ${ROOT}/LICENSE
    dst: /usr/share/doc/matinee/LICENSE
  - src: ${ROOT}/README.md
    dst: /usr/share/doc/matinee/README.md
${games}
scripts:
  postinstall: ${ROOT}/packaging/linux/postinstall.sh
  preremove: ${ROOT}/packaging/linux/preremove.sh
overrides:
  deb:
    depends: [ffmpeg]
  rpm:
    # Fedora's ffmpeg-free and RPM Fusion's ffmpeg both provide these.
    depends: [/usr/bin/ffmpeg, /usr/bin/ffprobe, shadow-utils]
# xz, not nfpm's default gzip: the games' MAME core alone is 240 MB, and
# a gzip package passed GitHub's 100 MB file limit on the packages branch
# (0.2.15). xz makes them about a third smaller.
deb:
  compression: xz
YAML
  if [ "$rpmarch" != - ]; then
    printf 'rpm:\n  arch: %s\n  compression: xz\n' "$rpmarch" >> "$cfg"
  fi
  nfpm package -p deb -f "$cfg" -t "dist/matinee_${VERSION}_${debarch}.deb"
  if [ "$rpmarch" != - ]; then
    nfpm package -p rpm -f "$cfg" -t "dist/matinee-${VERSION}-1.${rpmarch}.rpm"
  fi
  built=$((built + 1))
done
[ "$built" -gt 0 ] || { echo "no Linux archives in dist/" >&2; exit 1; }

(cd dist && shopt -s nullglob && sha256sum *.tar.gz *.zip *.deb *.rpm > SHA256SUMS.txt)
ls -l dist/*.deb dist/*.rpm
