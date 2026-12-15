#!/bin/bash
set -eu

# Don't leave the selection in the environment of a resident app.
text=${POPCLIP_TEXT:?}
unset "${!POPCLIP_@}"

app=/Applications/Sotto.app
if [ ! -x "$app/Contents/MacOS/Sotto" ]; then
    app=$(/usr/bin/osascript -l JavaScript -e '
        ObjC.import("AppKit")
        $.NSWorkspace.sharedWorkspace.URLForApplicationWithBundleIdentifier("app.sotto").path.js
    ')
fi
bin="$app/Contents/MacOS/Sotto"
[ -x "$bin" ] || exit 1

# A cold launch stays alive after PopClip finishes the action.
printf '%s' "$text" | "$bin" --translate-stdin >/dev/null 2>&1 &
