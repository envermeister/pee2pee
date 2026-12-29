#!/bin/bash
# Makes docs/walkthrough.gif from the app itself. Needs macOS and ffmpeg.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/frames"

WALKTHROUGH="$work" nsgo test -target macos -run TestWalkthrough .
go run ./tool/walkthrough .nsgo/test/screenshots/macos/tour "$work" "$work/frames"
ffmpeg -v error -y -framerate 12.5 -i "$work/frames/%03d.png" -filter_complex \
  "split[a][b];[a]palettegen=max_colors=160:stats_mode=full[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" \
  docs/walkthrough.gif
ls -l docs/walkthrough.gif
