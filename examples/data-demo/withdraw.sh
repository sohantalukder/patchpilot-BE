#!/usr/bin/env bash
# Withdraws the current data deployment on both platforms; the apps go back to their embedded defaults on Refresh.
source "$(dirname "$0")/common.sh"
for platform in android ios; do
  var="DEPLOYMENT_$platform"
  [ -n "${!var:-}" ] || { echo "no $platform deployment to withdraw; run ./setup.sh first" >&2; exit 1; }
  pp deploy step "${!var}" --withdraw --key "$keys/deployment.pem"
done
echo "Withdrawn. Tap Refresh in the demo apps."
