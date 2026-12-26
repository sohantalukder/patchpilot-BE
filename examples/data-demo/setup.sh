#!/usr/bin/env bash
# Sets up the data demos against the LOCAL stack: a demo organization, app and API token, local test keys and
# root, schema demo@1, two resources, revision 1 on production at 100% for Android and iOS, and each demo app's
# PatchPilotData.embedded.json, and a production store release 2.0.0 so the apps' "Update available" banners show
# (for the data demo app and the bare-rn sample app). Safe to run again: it reuses what .local/ remembers and publishes a fresh revision.
#
#   ./setup.sh               everything
#   ./setup.sh --embed-only  stop after writing the embedded files (the apps then show their defaults)
source "$(dirname "$0")/common.sh"

# Sign in as the seeded local customer (infra/docker Keycloak realm, local-dev-only password) the way the console
# does, with curl: start the login on customer-api, post the Keycloak form, finish the callback on customer-api.
session() {
  jar="$state/cookies"; rm -f "$jar"
  local login form callback
  login=$(curl -sf -c "$jar" -b "$jar" -o /dev/null -w '%{redirect_url}' "$API_URL/v1/auth/login?returnTo=/")
  case "$login" in "$KEYCLOAK_URL"/*) ;; *) echo "unexpected sign-in redirect: $login" >&2; exit 1 ;; esac
  form=$(curl -sf -c "$jar" -b "$jar" "$login" | grep -o 'action="[^"]*"' | head -1 | sed 's/^action="//; s/"$//; s/&amp;/\&/g')
  callback=$(curl -s -c "$jar" -b "$jar" -o /dev/null -w '%{redirect_url}' \
    --data-urlencode username=dev-customer --data-urlencode password=dev-customer-local-dev-only "$form")
  case "$callback" in "$CONSOLE_ORIGIN/api/v1/auth/callback?"*) ;; *) echo "Keycloak sign-in failed (got $callback)" >&2; exit 1 ;; esac
  curl -sf -c "$jar" -b "$jar" -o /dev/null "$API_URL/v1/auth/callback?${callback#*\?}"
}

rpc() { # rpc METHOD JSON: a console RPC with the session cookie; prints .data
  curl -sf -b "$state/cookies" -H "Origin: $CONSOLE_ORIGIN" -H 'Content-Type: application/json' \
    -H 'Connect-Protocol-Version: 1' -d "$2" "$API_URL/$1" | jq -c '.data'
}

token_ok() { [ -n "${TOKEN:-}" ] && curl -sf -o /dev/null -H "Authorization: Bearer $TOKEN" "$API_URL/v1/token"; }

sample_org=$(jq -r .organizationId "$examples/bare-rn/patchpilot/android/PatchPilot.embedded.json" 2>/dev/null || true)
sample_app=$(jq -r .appId "$examples/bare-rn/patchpilot.json" 2>/dev/null || true)

if [ -z "${APPROVAL_OFF:-}" ] || ! token_ok || [ -z "${STORE_SCOPE:-}" ] || { [ -n "$sample_org" ] && ! TOKEN=${SAMPLE_TOKEN:-} token_ok; }; then
  session
  stamp=$(date +%s | tail -c 7)
  if [ -z "${APP_ID:-}" ]; then
    org=$(rpc customer.v1.Organizations/CreateOrganization "{\"name\":\"Data demo $stamp\"}")
    save ORG_ID "$(jq -r '.organization.id' <<<"$org")"
    app=$(rpc customer.v1.Apps/CreateApp "$(jq -nc --arg o "$ORG_ID" --arg s "data-demo-$stamp" '{organizationId: $o,
      name: "Data demo", slug: $s, platforms: [{platform: "PLATFORM_ANDROID", storeId: "dev.patchpilot.datademo"},
      {platform: "PLATFORM_IOS", storeId: "dev.patchpilot.datademo"}]}')")
    save APP_ID "$(jq -r '.app.id' <<<"$app")"
    save APP_SLUG "$(jq -r '.app.slug' <<<"$app")"
  fi
  if [ -z "${APPROVAL_OFF:-}" ]; then
    # A demo deploys alone: turn production's two-person approval off (owners only, audited).
    app=$(rpc customer.v1.Apps/GetApp "$(jq -nc --arg o "$ORG_ID" --arg a "$APP_ID" '{organizationId: $o, appId: $a}')")
    channel=$(jq -r '.app.channels[] | select(.name == "production") | .id' <<<"$app")
    rpc customer.v1.Apps/SetChannelApproval "$(jq -nc --arg o "$ORG_ID" --arg a "$APP_ID" --arg c "$channel" \
      '{organizationId: $o, appId: $a, channelId: $c, approvalRequired: false}')" > /dev/null
    save APPROVAL_OFF 1
  fi
  if ! token_ok || [ -z "${STORE_SCOPE:-}" ]; then
    tok=$(rpc customer.v1.ApiTokens/CreateApiToken "$(jq -nc --arg o "$ORG_ID" --arg n "Data demo CLI $stamp" '{organizationId: $o,
      name: $n, scopes: ["apps:read", "roots:write", "data:read", "data:write", "deployments:write", "store:write"], lifetimeDays: 7}')")
    save TOKEN "$(jq -r '.secret' <<<"$tok")"
    save STORE_SCOPE 1
  fi
  # The bare-rn sample lives in its own organization; a store:write token there reports its store release.
  if [ -n "$sample_org" ] && ! TOKEN=${SAMPLE_TOKEN:-} token_ok; then
    tok=$(rpc customer.v1.ApiTokens/CreateApiToken "$(jq -nc --arg o "$sample_org" --arg n "Store demo $stamp" '{organizationId: $o,
      name: $n, scopes: ["apps:read", "store:write"], lifetimeDays: 7}')")
    save SAMPLE_TOKEN "$(jq -r '.secret' <<<"$tok")"
  fi
  rm -f "$state/cookies"
fi
printf '{"appId": "%s", "appSlug": "%s"}\n' "$APP_ID" "$APP_SLUG" > "$project/patchpilot.json"
echo "App $APP_SLUG ($APP_ID) in organization $ORG_ID"

# Local test keys and root v1, made once.
if [ ! -f "$keys/root-v1.signed.json" ]; then
  for k in root content deployment; do "$cli" keys generate --out "$keys/$k.pem"; done
  pp root create --version 1 --root-key "$keys/root.pem.pub" --content-key "$keys/content.pem.pub" \
    --deployment-key "$keys/deployment.pem.pub" --out "$keys/root-v1.json"
  "$cli" sign --type root --key "$keys/root.pem" --in "$keys/root-v1.json" --out "$keys/root-v1.signed.json"
  pp root push "$keys/root-v1.signed.json"
fi

if ! pp data schema list | grep -q '^demo@1 '; then
  cat > "$project/schema.json" <<'EOF'
{"name": "demo", "major": 1, "keys": [
  {"key": "home.title", "type": "string", "default": "Welcome (embedded default)", "maxLength": 80},
  {"key": "banner.enabled", "type": "bool", "default": false},
  {"key": "banner.color", "type": "string", "default": "#9E9E9E"},
  {"key": "maxItems", "type": "int", "default": 3, "min": 0, "max": 100},
  {"key": "ratio", "type": "double", "default": 0.5, "min": 0, "max": 1},
  {"key": "theme", "type": "json", "default": {"accent": "gray", "rounded": false}}
]}
EOF
  pp data schema create --file "$project/schema.json"
fi

# Any numeric ID will do: it only names the page the iOS banner's button opens (the simulator can't load it).
APP_STORE_ID=${APP_STORE_ID:-1234567890}
pp data embed --schema demo@1 --platform android --delivery-url "$DELIVERY_URL" --channel production \
  --out "$state/android.embedded.json"
pp data embed --schema demo@1 --platform ios --delivery-url "$DELIVERY_URL" --channel production \
  --app-store-id "$APP_STORE_ID" --out "$state/ios.embedded.json"
copy() { mkdir -p "$(dirname "$examples/$2")"; cp "$state/$1.embedded.json" "$examples/$2"; echo "  $2"; }
echo "Embedded files:"
copy android android-kotlin/app/src/main/assets/PatchPilotData.embedded.json
copy ios ios-swift/DataDemo/PatchPilotData.embedded.json
copy android kmp/androidApp/src/main/assets/PatchPilotData.embedded.json
copy ios kmp/iosApp/iosApp/PatchPilotData.embedded.json
copy android flutter/android/app/src/main/assets/PatchPilotData.embedded.json
copy ios flutter/ios/Runner/PatchPilotData.embedded.json
copy android bare-rn/patchpilot/android/PatchPilotData.embedded.json
copy ios bare-rn/patchpilot/ios/PatchPilotData.embedded.json

# report_store TOKEN APP_ID: a completed production release 2.0.0 per platform, as `patchpilot store` reports one
# after a real store change. /v1/store/check then answers update_available to the installed 1.0 builds.
report_store() {
  local done_var="STORE_REPORTED_${2//-/_}"
  [ -n "${!done_var:-}" ] && return
  for p in android:production ios:app_store; do
    curl -sf -o /dev/null -H "Authorization: Bearer $1" -H 'Content-Type: application/json' "$API_URL/v1/apps/$2/store/releases" \
      -d "$(jq -nc --arg p "${p%%:*}" --arg t "${p#*:}" '{event: "complete", platform: $p, version: "2.0.0", build: "200",
        track: $t, status: "completed"}')"
  done
  save "$done_var" 1
}
report_store "$TOKEN" "$APP_ID"
if [ -n "$sample_org" ]; then report_store "$SAMPLE_TOKEN" "$sample_app"; fi
echo "Store release 2.0.0 reported (production) for the data demo${sample_org:+ and the bare-rn sample}"
[ "${1:-}" = "--embed-only" ] && exit 0

resource() { pp data resource add "$here/resources/$1" | sed -n 's/.*"artifactId": "\([^"]*\)".*/\1/p'; }
[ -n "${PROMO_ID:-}" ] || save PROMO_ID "$(resource promo.png)"
[ -n "${CATALOG_ID:-}" ] || save CATALOG_ID "$(resource catalog.json)"

publish "Spring sale" "#1E88E5"
echo "Revision deployed. Tap Refresh in the demo apps."
