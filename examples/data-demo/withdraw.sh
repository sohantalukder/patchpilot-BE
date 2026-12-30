#!/usr/bin/env bash
# Withdraws DEMO_APP's current data deployment on each of its platforms; the apps go back to their embedded defaults on Refresh.
source "$(dirname "$0")/common.sh"
for platform in $platforms; do
  var="DEPLOYMENT_$platform"
  [ -n "${!var:-}" ] || { echo "no $platform deployment to withdraw; run ./setup.sh first" >&2; exit 1; }
  pp deploy step "${!var}" --withdraw --key "$keys/deployment.pem"
done
echo "Withdrawn. Tap Refresh in the demo apps."
