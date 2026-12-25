# Shared by setup.sh, change.sh and withdraw.sh. Local stack only.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../.." && pwd)
examples=$(cd "$here/.." && pwd)
state="$here/.local"           # git-ignored: test keys, the API token, IDs
project="$state/project"       # the CLI's project dir (patchpilot.json, data files)
keys="$state/keys"

API_URL=${PATCHPILOT_API_URL:-http://127.0.0.1:8080}
DELIVERY_URL=${PATCHPILOT_DELIVERY_URL:-http://127.0.0.1:8082}
KEYCLOAK_URL=${PATCHPILOT_KEYCLOAK_URL:-http://127.0.0.1:58080}
CONSOLE_ORIGIN=${PATCHPILOT_CONSOLE_ORIGIN:-http://127.0.0.1:3000}

for u in "$API_URL" "$DELIVERY_URL" "$KEYCLOAK_URL" "$CONSOLE_ORIGIN"; do
  case "$u" in
    http://127.0.0.1:*|http://localhost:*) ;;
    *) echo "refusing $u: these scripts only talk to the local stack (127.0.0.1 or localhost)" >&2; exit 1 ;;
  esac
done

mkdir -p "$project" "$keys"
chmod 700 "$state" "$keys"
touch "$state/state.env"
# shellcheck disable=SC1091
source "$state/state.env"

save() { # save NAME VALUE: remember a value across runs
  grep -v "^$1=" "$state/state.env" > "$state/state.env.tmp" || true
  printf '%s=%q\n' "$1" "$2" >> "$state/state.env.tmp"
  mv "$state/state.env.tmp" "$state/state.env"
  printf -v "$1" '%s' "$2"
}

cli="$state/patchpilot"
(cd "$repo" && go build -o "$cli" ./cmd/patchpilot)

pp() { PATCHPILOT_API_URL="$API_URL" PATCHPILOT_TOKEN="${TOKEN:-}" "$cli" "$@" --dir "$project"; }

# publish TITLE COLOR: draft, sign and deploy one revision per platform to production at 100%.
publish() {
  for platform in android ios; do
    jq -n --arg p "$platform" --arg title "$1" --arg color "$2" --arg promo "$PROMO_ID" --arg catalog "$CATALOG_ID" '{
      platform: $p, schema: {name: "demo", major: 1},
      values: {"home.title": $title, "banner.enabled": true, "banner.color": $color, maxItems: 12, ratio: 0.75,
               theme: {accent: "blue", rounded: true}},
      flags: [{key: "checkout.v2", default: "off", seed: "checkout-v2-demo-seed",
               variants: {on: {type: "bool", value: true}, off: {type: "bool", value: false}},
               rules: [{conditions: [], split: [{variant: "on", basisPoints: 5000}, {variant: "off", basisPoints: 5000}]}]}],
      resources: [{path: "catalog.json", artifactId: $catalog}, {path: "img/promo.png", artifactId: $promo}]
    }' > "$project/data-$platform.json"
    n=$(pp data push --file "$project/data-$platform.json" | sed -n 's/^Revision #\([0-9]*\) drafted.*/\1/p')
    pp data sign "$n" --key "$keys/content.pem" --file "$project/data-$platform.json"
    dep=$(pp deploy create --track data --revision "$n" --schema demo@1 --channel production --max-percent 100 |
      sed -n 's/^Deployment \([^:]*\):.*/\1/p')
    pp deploy step "$dep" --percent 100 --key "$keys/deployment.pem"
    save "DEPLOYMENT_$platform" "$dep"
  done
}
