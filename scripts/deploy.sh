#!/usr/bin/env bash
# Build the bot locally (alwaysdata kills compiles) and upload it.
# Requires Docker and the "notify-me-bot" host in ~/.ssh/config.
set -euo pipefail
cd "$(dirname "$0")/.."

docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOCACHE=/tmp/cache -e GOMODCACHE=/tmp/mod \
  -e CGO_ENABLED=0 -e GOOS=linux -e GOARCH=amd64 -e GOFLAGS=-buildvcs=false \
  -v "$PWD":/src -w /src golang:1.26-alpine \
  go build -trimpath -ldflags="-s -w" -o dist/notify-me .

ssh notify-me-bot 'cd ~/notify-me-bot && git pull -q --ff-only'
scp -q dist/notify-me notify-me-bot:notify-me-bot/notify-me.new
ssh notify-me-bot 'cd ~/notify-me-bot && chmod 755 notify-me.new && mv notify-me.new notify-me'

echo "Uploaded. Restart the 'notify-me-bot' service in the alwaysdata panel (Advanced → Services)."
