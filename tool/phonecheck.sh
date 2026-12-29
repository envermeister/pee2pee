#!/bin/bash
# Real bytes through a phone: TestRealTransfer sends a message with a random
# code and receives a 2 MB file, against the croc command line on this machine.
# Needs a croc 11 binary (CROC), a phone target and, for iOS, a booted simulator.
#
#   CROC=~/bin/croc11 tool/phonecheck.sh                       # the only booted iPhone
#   CROC=~/bin/croc11 TARGET=android DEVICE=emulator-5554 tool/phonecheck.sh
set -uo pipefail
cd "$(dirname "$0")/.."
CROC=${CROC:-croc}
TARGET=${TARGET:-ios_simulator}
DEVICE=${DEVICE:-}
W=$(mktemp -d)
trap 'rm -rf "$W"; [ -n "${RELAY_PID:-}" ] && kill $RELAY_PID 2>/dev/null' EXIT
head -c 2000000 /dev/urandom > "$W/payload.bin"
mkdir "$W/in"
"$CROC" relay > "$W/relay.log 2>&1" &
RELAY_PID=$!
sleep 1

args=(-target "$TARGET" -run TestRealTransfer -env "REAL_DIR=$W")
[ -n "$DEVICE" ] && args+=(-device "$DEVICE")
nsgo test "${args[@]}" . > "$W/test.log" 2>&1 &
TP=$!
for _ in $(seq 1 600); do
  [ -s "$W/code" ] && break
  kill -0 $TP 2>/dev/null || break
  sleep 1
done
if [ -s "$W/code" ]; then
  CODE=$(cat "$W/code")
  echo "code: $CODE"
  (cd "$W/in" && CROC_SECRET=$CODE timeout 90 "$CROC" --yes --overwrite --relay 127.0.0.1:9009 > "$W/receive.log" 2>&1)
  echo "receive exit: $?"
  (CROC_SECRET=river-apple-stone timeout 90 "$CROC" --ignore-stdin --disable-clipboard \
    --relay 127.0.0.1:9009 send "$W/payload.bin" > "$W/send.log" 2>&1 &)
else
  echo "no code arrived"
fi
wait $TP
echo "test exit: $?"
grep -v '→' "$W/test.log" | tail -15
