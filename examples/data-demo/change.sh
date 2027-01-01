#!/usr/bin/env bash
# Publishes DEMO_APP's second revision on production at 100% that changes home.title and banner.color. Run setup.sh first.
source "$(dirname "$0")/common.sh"
[ -n "${SCREEN_ID:-}" ] || { echo "run DEMO_APP=$DEMO_APP ./setup.sh first" >&2; exit 1; }
publish "Summer sale" "#E53935"
echo "New revision deployed. Tap Refresh in the demo apps."
