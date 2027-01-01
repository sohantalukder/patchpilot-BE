#!/usr/bin/env bash
# Sets up one data demo app (DEMO_APP, see common.sh) against the LOCAL stack, in an existing organization
# (ORG_NAME, default "sohan"): the app and an API token, local test keys and root, schema demo@1, three resources (one a signed UI screen),
# revision 1 on production at 100% for each of its platforms, the demo app's PatchPilotData.embedded.json, and a
# production store release 2.0.0 so its "Update available" banner shows. Safe to run again: it reuses what
# .local/<app>/ remembers and publishes a fresh revision. setup-all.sh runs every app.
#
#   DEMO_APP=kotlin ./setup.sh               everything
#   DEMO_APP=kotlin ./setup.sh --embed-only  stop after writing the embedded files (the app then shows its defaults)
#
# When the local dev-customer account has an authenticator, pass its current code: PATCHPILOT_OTP=123456.
source "$(dirname "$0")/common.sh"
ORG_NAME=${ORG_NAME:-sohan}
cookies="$shared/cookies"

rpc() { # rpc METHOD JSON: a console RPC with the session cookie; prints .data
  curl -sf -b "$cookies" -H "Origin: $CONSOLE_ORIGIN" -H 'Content-Type: application/json' \
    -H 'Connect-Protocol-Version: 1' -d "$2" "$API_URL/$1" | jq -c '.data'
}

# Signs in as the seeded local customer (infra/docker Keycloak realm, local-dev-only password) the way the console
# does, with curl: start the login on customer-api, post the Keycloak form (and the one-time code, when the account
# has an authenticator), finish the callback on customer-api. Reuses a session that still works.
session() {
  rpc customer.v1.Organizations/ListOrganizations '{"pageSize":1}' > /dev/null 2>&1 && return
  rm -f "$cookies"
  local login form callback page="$shared/kc-page.html"
  login=$(curl -sf -c "$cookies" -b "$cookies" -o /dev/null -w '%{redirect_url}' "$API_URL/v1/auth/login?returnTo=/")
  case "$login" in "$KEYCLOAK_URL"/*) ;; *) echo "unexpected sign-in redirect: $login" >&2; exit 1 ;; esac
  form=$(curl -sf -c "$cookies" -b "$cookies" "$login" | grep -o 'action="[^"]*"' | head -1 | sed 's/^action="//; s/"$//; s/&amp;/\&/g')
  callback=$(curl -s -c "$cookies" -b "$cookies" -o "$page" -w '%{redirect_url}' \
    --data-urlencode username=dev-customer --data-urlencode password=dev-customer-local-dev-only "$form")
  if [ -z "$callback" ] && grep -q 'name="otp"' "$page"; then
    [ -n "${PATCHPILOT_OTP:-}" ] || { rm -f "$page"; echo "dev-customer has an authenticator: run again with PATCHPILOT_OTP=<current code>" >&2; exit 1; }
    form=$(grep -o 'action="[^"]*"' "$page" | head -1 | sed 's/^action="//; s/"$//; s/&amp;/\&/g')
    callback=$(curl -s -c "$cookies" -b "$cookies" -o /dev/null -w '%{redirect_url}' --data-urlencode "otp=$PATCHPILOT_OTP" "$form")
  fi
  rm -f "$page"
  case "$callback" in "$CONSOLE_ORIGIN/api/v1/auth/callback?"*) ;; *) echo "Keycloak sign-in failed (got $callback)" >&2; exit 1 ;; esac
  curl -sf -c "$cookies" -b "$cookies" -o /dev/null "$API_URL/v1/auth/callback?${callback#*\?}"
}

token_ok() { [ -n "${TOKEN:-}" ] && curl -sf -o /dev/null -H "Authorization: Bearer $TOKEN" "$API_URL/v1/token"; }

if [ -z "${APP_ID:-}" ] || [ -z "${APPROVAL_OFF:-}" ] || ! token_ok; then
  session
  stamp=$(date +%s | tail -c 7)
  if [ -z "${ORG_ID:-}" ]; then
    org=$(rpc customer.v1.Organizations/ListOrganizations '{"pageSize":200}' |
      jq -r --arg n "$ORG_NAME" '[.organizations[] | select(.name == $n and (.deleteTime // "") == "")][0].id // empty')
    [ -n "$org" ] || { echo "no organization named $ORG_NAME" >&2; exit 1; }
    save ORG_ID "$org"
  fi
  if [ -z "${APP_ID:-}" ]; then
    if [ "$DEMO_APP" = rn ]; then
      save APP_ID "$(jq -r .appId "$examples/bare-rn/patchpilot.json")"
      save APP_SLUG "$(jq -r .appSlug "$examples/bare-rn/patchpilot.json")"
    else
      app=$(rpc customer.v1.Apps/CreateApp "$(jq -nc --arg o "$ORG_ID" --arg n "$app_name" --arg s "$DEMO_APP-demo-$stamp" \
        --arg f "$app_framework" --arg a "${store_android:-}" --arg i "${store_ios:-}" '{organizationId: $o, name: $n, slug: $s,
        framework: $f, platforms: ([if $a != "" then {platform: "PLATFORM_ANDROID", storeId: $a} else empty end] +
                                   [if $i != "" then {platform: "PLATFORM_IOS", storeId: $i} else empty end])}')")
      save APP_ID "$(jq -r '.app.id' <<<"$app")"
      save APP_SLUG "$(jq -r '.app.slug' <<<"$app")"
    fi
  fi
  if [ -z "${APPROVAL_OFF:-}" ]; then
    # A demo deploys alone: turn production's two-person approval off (owners only, audited).
    app=$(rpc customer.v1.Apps/GetApp "$(jq -nc --arg o "$ORG_ID" --arg a "$APP_ID" '{organizationId: $o, appId: $a}')")
    channel=$(jq -r '.app.channels[] | select(.name == "production") | .id' <<<"$app")
    rpc customer.v1.Apps/SetChannelApproval "$(jq -nc --arg o "$ORG_ID" --arg a "$APP_ID" --arg c "$channel" \
      '{organizationId: $o, appId: $a, channelId: $c, approvalRequired: false}')" > /dev/null
    save APPROVAL_OFF 1
  fi
  if ! token_ok; then
    tok=$(rpc customer.v1.ApiTokens/CreateApiToken "$(jq -nc --arg o "$ORG_ID" --arg n "$app_name demo CLI $stamp" '{organizationId: $o,
      name: $n, scopes: ["apps:read", "roots:write", "data:read", "data:write", "deployments:write", "store:write"], lifetimeDays: 7}')")
    save TOKEN "$(jq -r '.secret' <<<"$tok")"
  fi
fi
printf '{"appId": "%s", "appSlug": "%s"}\n' "$APP_ID" "$APP_SLUG" > "$project/patchpilot.json"
echo "$app_name: app $APP_SLUG ($APP_ID) in organization $ORG_ID"

# Local test keys and root v1, made once (bare-rn's root is pushed by its own walkthrough).
if [ "$DEMO_APP" != rn ] && [ ! -f "$keys/root-v1.signed.json" ]; then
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
target() { # target APP.PLATFORM: where that build reads its embedded file (bash 3.2: no associative arrays)
  case "$1" in
    kotlin.android) echo android-kotlin/app/src/main/assets ;;   swift.ios) echo ios-swift/DataDemo ;;
    kmp.android) echo kmp/androidApp/src/main/assets ;;          kmp.ios) echo kmp/iosApp/iosApp ;;
    flutter.android) echo flutter/android/app/src/main/assets ;; flutter.ios) echo flutter/ios/Runner ;;
    rn.android) echo bare-rn/patchpilot/android ;;               rn.ios) echo bare-rn/patchpilot/ios ;;
  esac
}
echo "Embedded files:"
for p in $platforms; do
  extra=(--channel production); [ "$p" = ios ] && extra+=(--app-store-id "$APP_STORE_ID")
  dest="$examples/$(target "$DEMO_APP.$p")/PatchPilotData.embedded.json"
  mkdir -p "$(dirname "$dest")"
  pp data embed --schema demo@1 --platform "$p" --delivery-url "$DELIVERY_URL" "${extra[@]}" --out "$dest"
  echo "  ${dest#"$examples"/}"
done

# A completed production release 2.0.0 per platform, as `patchpilot store` reports one after a real store change.
# /v1/store/check then answers update_available to the installed 1.0 builds.
if [ -z "${STORE_REPORTED:-}" ]; then
  for p in $platforms; do
    track=production; [ "$p" = ios ] && track=app_store
    curl -sf -o /dev/null -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' "$API_URL/v1/apps/$APP_ID/store/releases" \
      -d "$(jq -nc --arg p "$p" --arg t "$track" '{event: "complete", platform: $p, version: "2.0.0", build: "200",
        track: $t, status: "completed"}')"
  done
  save STORE_REPORTED 1
  echo "Store release 2.0.0 reported (production)"
fi
[ "${1:-}" = "--embed-only" ] && exit 0

resource() { pp data resource add "$here/resources/$1" | sed -n 's/.*"artifactId": "\([^"]*\)".*/\1/p'; }
[ -n "${PROMO_ID:-}" ] || save PROMO_ID "$(resource promo.png)"
[ -n "${CATALOG_ID:-}" ] || save CATALOG_ID "$(resource catalog.json)"
# A signed UI screen (ADR-0035); the CLI checks it against ui-v1 before it uploads.
[ -n "${SCREEN_ID:-}" ] || save SCREEN_ID "$(resource ui/promo.json)"

publish "Spring sale" "#1E88E5"
echo "Revision deployed. Tap Refresh in the $app_name demo."
