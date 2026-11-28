#!/usr/bin/env bash
set -euo pipefail
umask 077

# Run on the machine with the source checkouts, using a private output folder.
out=${1:?Usage: build.sh OUTPUT_DIRECTORY [blog|ynabexpenseform|vdemir|libroai|buddyd|all]}
app=${2:-all}
mkdir -p "$out/bin"
out=$(cd "$out" && pwd)
dev=${PERSONAL_SOURCES:-$HOME/Developer}
tmp=$(mktemp -d)
mkdir "$tmp/bin"
trap 'rm -rf "$tmp"' EXIT

archive() {
    local repo=$1 revision=$2 dest=$3
    mkdir -p "$dest"
    git -C "$repo" archive "$revision" | tar -xf - -C "$dest"
}

build_app() {
    local name=$1 dir=$2 entry=$3 mode=${4:-readonly}
    (cd "$dir" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
        go build -mod="$mode" -trimpath -o "$tmp/bin/$name" "$entry")
    install -m700 "$tmp/bin/$name" "$out/bin/$name"
}

case $app in
    blog|ynabexpenseform|vdemir|libroai|buddyd|all) ;;
    *) echo "Unknown app: $app" >&2; exit 1 ;;
esac

if [[ $app == all || $app == blog ]]; then
    archive "$dev/pub/tarantsov" HEAD "$tmp/blog"
    (cd "$tmp/blog" && go run . -w)
    mkdir -p "$out/blog"
    rsync -a --delete "$tmp/blog/public/" "$out/blog/"
fi
if [[ $app == all || $app == ynabexpenseform ]]; then
    build_app ynabexpenseform "$dev/andreyvit/ynabexpenseform" ./cmd/ynabexpenseform
fi
if [[ $app == all || $app == vdemir ]]; then
    archive "$dev/lifehack/virtual-demir" 329aa138b406a219029cb19e4cc7be5f447ab54d "$tmp/vdemir"
    build_app vdemir "$tmp/vdemir" ./cmd/vdemir
fi
if [[ $app == all || $app == libroai ]]; then
    archive "$dev/andreyvit/buddyd" 3c9d58764bd8704e9ca63474ba7a5fca660bfa03 "$tmp/libroai"
    while read -r dep rev; do
        archive "$dev/andreyvit/$dep" "$rev" "$tmp/libroai/deps/$dep"
        (cd "$tmp/libroai" && go mod edit "-replace=github.com/andreyvit/$dep=./deps/$dep")
    done <<'DEPS'
edb e60d4942e4231e806b05a4232361f6ec1c895ea9
mvp a23d448a589445b1f736e387a21f6ddb8ff1e781
minicomponents 946a6c3bbb0389ec314e393b5b3cf65864a69e20
openai 0d564bd851dc850945eaabd5edceea714093f76d
httpform 2c42e22bdda143391e10586bbbd2980a8cda4d22
DEPS
    build_app libroai "$tmp/libroai" . mod
fi
if [[ $app == all || $app == buddyd ]]; then
    archive "$dev/andreyvit/buddyd" 1cf410e3e98756d0f794ea5fd9379fef6aa9afc5 "$tmp/buddyd"
    build_app buddyd "$tmp/buddyd" .
fi
