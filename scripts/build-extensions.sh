#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

out="$PWD/build/extensions"
mkdir -p "$out"
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

mac="$stage/Sotto.popclipext"
win="$stage/snipdo"
mkdir "$mac" "$win"
cp clip-extensions/popclip/Config.json clip-extensions/popclip/translate.sh "$mac/"
cp resources/icons/tray/tray-macos-filled.svg "$mac/icon.svg"
cp clip-extensions/snipdo/Sotto.json clip-extensions/snipdo/translate.ps1 "$win/"
cp resources/icons/tray/tray-macos-filled.png "$win/icon.png"
cp resources/icons/tray/tray-windows-filled.png "$win/icon_colored.png"

# PopClip requires a package directory. SnipDo reads the archive root.
(cd "$stage" && zip -Xqr Sotto.popclipextz Sotto.popclipext)
(cd "$win" && zip -Xq ../Sotto.pbar ./*)
mv "$stage/Sotto.popclipextz" "$stage/Sotto.pbar" "$out/"
