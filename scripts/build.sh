#!/usr/bin/env bash
set -euo pipefail

cd "$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# Stop any running ytmix processes before rebuilding.
pkill -x ytmix >/dev/null 2>&1 || true

go build -o ytmix ./cmd/ytmix

if [ "$#" -gt 0 ]; then
  exec ./ytmix "$@"
fi
