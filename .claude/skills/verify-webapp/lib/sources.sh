#!/usr/bin/env bash
# Prints a hash of the web app sources the harness binary embeds.
repo="$(cd "$(dirname "$0")/../../../.." && pwd)"
cd "$repo/internal/websrv" && find . -type f ! -name '*_test.go' -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -c1-16
