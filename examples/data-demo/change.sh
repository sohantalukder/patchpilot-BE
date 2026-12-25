#!/usr/bin/env bash
# Publishes a second revision on production at 100% that changes home.title and banner.color. Run setup.sh first.
source "$(dirname "$0")/common.sh"
[ -n "${PROMO_ID:-}" ] || { echo "run ./setup.sh first" >&2; exit 1; }
publish "Summer sale" "#E53935"
echo "New revision deployed. Tap Refresh in the demo apps."
