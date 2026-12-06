#!/bin/sh
# Written by tenon ci init: runs the pipeline of tenon ci, as CI does.
set -eu
git fetch --tags --quiet 2>/dev/null || true
exec go tool tenon ci "$@"
