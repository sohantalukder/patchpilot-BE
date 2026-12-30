#!/usr/bin/env bash
# Runs setup.sh for every demo app (Kotlin, Swift, KMP, Flutter, React Native), signing in once.
#   PATCHPILOT_OTP=123456 ./setup-all.sh [--embed-only]
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
(cd "$here/../.." && go build -o "$here/.local/patchpilot" ./cmd/patchpilot)
for app in kotlin swift kmp flutter rn; do
  DEMO_APP=$app PP_CLI_BUILT=1 "$here/setup.sh" "$@"
done
