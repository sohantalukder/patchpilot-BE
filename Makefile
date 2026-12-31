# Local development and CI entry points. Every target runs real commands.
SHELL := /bin/bash
.DEFAULT_GOAL := help

GOBIN    := $(shell go env GOPATH)/bin
COMPOSE  := docker compose -f infra/docker/compose.yaml
# Single-unit deployment (ADR-0011). DEPLOY_ENV names the env file; local.env is for local verification.
DEPLOY_ENV ?= infra/deploy/local.env
UNIT     := docker compose -f infra/deploy/compose.yaml --env-file $(DEPLOY_ENV)
PSQL_SU  := $(COMPOSE) exec -T postgres psql -v ON_ERROR_STOP=1 -U postgres
PG       := 127.0.0.1:55432
DEV_DB   := postgres://pp_owner:pp_owner-local-dev-only@$(PG)/patchpilot?sslmode=disable
TEST_DB  := patchpilot_test
role_url  = postgres://$(1):$(1)-local-dev-only@$(PG)/$(2)?sslmode=disable
BUF       := $(GOBIN)/buf
SQLC      := $(GOBIN)/sqlc
BINARIES  := customer-api admin-api delivery-api ingest-api worker migrate
IDP_URL   := http://127.0.0.1:58080
IMAGE_TAG ?= dev
IMAGE_SPECS := customer-api:8080 admin-api:8081 delivery-api:8082 ingest-api:8084 worker:8083 migrate:
GENERATED := internal/transport internal/cli/apiclient internal/gen internal/store sdk/ts/src/gen

.PHONY: help dev down migrate run-all run-customer run-admin run-delivery run-ingest run-worker vectors sdk-test sdk-data-test sdk-monitor-test dev-staff-otp deploy-config deploy-up local-ca drills load deploy-check partitions deploy-down host-check test race lint security build integration node-deps generate check-generated api-lint proto-lint sdk sbom images image-scan image-check ci

help: ## List targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "%-14s %s\n", $$1, $$2}'

dev: ## Start local Postgres, Valkey, Keycloak and SeaweedFS, wait until healthy, create the buckets
	$(COMPOSE) up -d --wait
	$(COMPOSE) exec -T seaweedfs sh -c 'printf "s3.bucket.create -name pp-staging\ns3.bucket.create -name pp-verified\ns3.bucket.create -name pp-backups\ns3.bucket.create -name pp-monitor\nfs.configure -locationPrefix=/buckets/pp-monitor/attachments/ -ttl=15d -apply\n" | weed shell >/dev/null 2>&1; echo s3.bucket.list | weed shell 2>/dev/null' \
	  | grep -c 'pp-staging\|pp-verified\|pp-backups\|pp-monitor' | grep -qx 4 || { echo "SeaweedFS buckets missing"; exit 1; }

down: ## Stop local services (keeps data volume)
	$(COMPOSE) down

migrate: ## Apply migrations to the local dev database and create the monitoring day partitions
	APP_ENV=development MIGRATION_DATABASE_URL='$(DEV_DB)' go run ./cmd/migrate up
	APP_ENV=development MIGRATION_DATABASE_URL='$(DEV_DB)' go run ./cmd/migrate partitions >/dev/null

# Local-only settings matching infra/docker (every secret is a local-dev-only placeholder).
LOCAL_VALKEY := redis://:valkey-local-dev-only@127.0.0.1:56379/0
# Seals alert webhook secrets (ADR-0026); customer-api and the worker share it.
LOCAL_WEBHOOK_KEY := webhook-secrets-key-local-dev-only-0001
LOCAL_IDP_TOKEN_KEY := idp-refresh-token-key-local-dev-only-01
# Seals saved store keys (ADR-0031); customer-api and the worker share it.
LOCAL_STORE_KEY := store-credentials-key-local-dev-only-0001
# Keys the contact form's client address HMAC (ADR-0033); customer-api only.
LOCAL_CONTACT_KEY := contact-ip-hash-key-local-dev-only-0001
# One SeaweedFS identity per service (infra/docker/seaweedfs/s3.json).
local_s3 = S3_ENDPOINT=http://127.0.0.1:58333 S3_ACCESS_KEY_ID=$(1) S3_SECRET_ACCESS_KEY=$(1)-local-dev-only \
	S3_STAGING_BUCKET=pp-staging S3_VERIFIED_BUCKET=pp-verified

# STEPUP_2FA=true makes approvals and other step-up actions need two-factor, as in production.
STEPUP_2FA ?= false
# Every sign-in without an authenticator app finishes with a code emailed to Mailpit
# (http://127.0.0.1:58025), as in production. EMAIL_CODE=false turns it off locally.
EMAIL_CODE ?= true

run-customer: ## Run customer-api on :8080 against the local stack (needs make dev migrate)
	APP_ENV=development DATABASE_URL='$(call role_url,pp_customer_api,patchpilot)' \
	OIDC_ISSUER_URL=$(IDP_URL)/realms/patchpilot-customer OIDC_CLIENT_ID=patchpilot-customer-api \
	OIDC_CLIENT_SECRET=patchpilot-customer-api-local-dev-only \
	OIDC_REDIRECT_URL=http://127.0.0.1:3000/api/v1/auth/callback PUBLIC_ORIGIN=http://127.0.0.1:3000 \
	OIDC_STEPUP_ACR=mfa OIDC_PROFILE_PARAMS=kc_action=UPDATE_PROFILE OIDC_EMAIL_PARAMS=kc_action=UPDATE_EMAIL OIDC_PASSWORD_PARAMS=kc_action=UPDATE_PASSWORD OIDC_ACCOUNT_SECURITY_URL=$(IDP_URL)/realms/patchpilot-customer/account/account-security/signing-in OIDC_PROFILE_API_URL=$(IDP_URL)/realms/patchpilot-customer/account IDP_TOKEN_KEY=$(LOCAL_IDP_TOKEN_KEY) \
	OIDC_STEPUP_REQUIRE_2FA=$(STEPUP_2FA) EMAIL_CODE_REQUIRED=$(EMAIL_CODE) SMTP_URL=smtp://127.0.0.1:51025 MAIL_FROM='PatchPilot <no-reply@patchpilot.localhost>' \
	PUBLIC_SITE_ORIGIN=http://localhost:3002 CONTACT_IP_HASH_KEY=$(LOCAL_CONTACT_KEY) \
	VALKEY_URL='$(LOCAL_VALKEY)' WEBHOOK_SECRET_KEY=$(LOCAL_WEBHOOK_KEY) STORE_CREDENTIAL_KEY=$(LOCAL_STORE_KEY) $(call local_s3,pp-customer-api) \
	S3_MONITOR_ACCESS_KEY_ID=pp-monitor-read S3_MONITOR_SECRET_ACCESS_KEY=pp-monitor-read-local-dev-only S3_MONITOR_BUCKET=pp-monitor go run ./cmd/customer-api

run-delivery: ## Run delivery-api on :8082 against the local stack (needs make dev migrate)
	APP_ENV=development DATABASE_URL='$(call role_url,pp_delivery_api,patchpilot)' VALKEY_URL='$(LOCAL_VALKEY)' \
	$(call local_s3,pp-delivery-api) go run ./cmd/delivery-api

# Keys ingest-api's tokens and hashes (ADR-0036); ingest-api only.
LOCAL_MONITOR_KEY := monitor-key-local-dev-only-000000000001

run-ingest: ## Run ingest-api on :8084 against the local stack (needs make dev migrate)
	APP_ENV=development DATABASE_URL='$(call role_url,pp_ingest_api,patchpilot)' VALKEY_URL='$(LOCAL_VALKEY)' \
	MONITOR_KEY=$(LOCAL_MONITOR_KEY) go run ./cmd/ingest-api

run-worker: ## Run the worker on :8083 against the local stack (needs make dev migrate)
	APP_ENV=development DATABASE_URL='$(call role_url,pp_worker,patchpilot)' WEBHOOK_SECRET_KEY=$(LOCAL_WEBHOOK_KEY) STORE_CREDENTIAL_KEY=$(LOCAL_STORE_KEY) \
	CONTACT_CONFIRM_URL=http://127.0.0.1:8080/v1/contact/confirm CONTACT_REPLY_TO='PatchPilot support <support@patchpilot.localhost>' \
	SMTP_URL=smtp://127.0.0.1:51025 MAIL_FROM='PatchPilot <no-reply@patchpilot.localhost>' CUSTOMER_CONSOLE_URL=http://127.0.0.1:3000 $(call local_s3,pp-worker) \
	S3_MONITOR_ACCESS_KEY_ID=pp-monitor S3_MONITOR_SECRET_ACCESS_KEY=pp-monitor-local-dev-only S3_MONITOR_BUCKET=pp-monitor go run ./cmd/worker

run-admin: ## Run admin-api on :8081 against the local stack (needs make dev migrate)
	APP_ENV=development DATABASE_URL='$(call role_url,pp_admin_api,patchpilot)' \
	OIDC_ISSUER_URL=$(IDP_URL)/realms/patchpilot-staff OIDC_CLIENT_ID=patchpilot-admin-api \
	OIDC_CLIENT_SECRET=patchpilot-admin-api-local-dev-only OIDC_REQUIRED_ACR=mfa \
	OIDC_REDIRECT_URL=http://127.0.0.1:3001/api/v1/auth/callback PUBLIC_ORIGIN=http://127.0.0.1:3001 \
	VALKEY_URL='$(LOCAL_VALKEY)' $(call local_s3,pp-admin-api) go run ./cmd/admin-api

# Email codes stay off here so local sign-in needs no Mailpit round trip; run
# make run-customer on its own for the production-like flow.
run-all: ## Start the local stack, migrate, then run customer-api, admin-api, delivery-api, ingest-api and the worker together (email sign-in codes off)
	$(MAKE) dev migrate
	$(MAKE) -j5 run-customer run-admin run-delivery run-ingest run-worker EMAIL_CODE=false

dev-staff-otp: ## Print the current one-time code for the local dev-staff user (seeded secret, local Keycloak only)
	@python3 -I -c 'import hmac,hashlib,struct,time; s=b"patchpilot-staff-totp-local-dev-only"; t=int(time.time()); m=hmac.new(s,struct.pack(">Q",t//30),hashlib.sha256).digest(); o=m[-1]&15; print("%06d (valid %ds more)" % ((struct.unpack(">I",m[o:o+4])[0]&0x7fffffff)%1000000, 30-t%30))'

# -count=1: archtest shells out to `go list`, which the test cache cannot see,
# so a cached pass could hide a new forbidden import (CI restores the cache).
test: ## Unit tests
	go test -count=1 ./...

race: ## Unit tests with the race detector
	go test -race -count=1 ./...

lint: ## gofmt, go vet, staticcheck
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }
	go vet ./...
	$(GOBIN)/staticcheck ./...

security: ## Vulnerabilities (govulncheck, osv-scanner on Go + npm lockfiles) and secrets in git history (gitleaks)
	$(GOBIN)/govulncheck ./...
	$(GOBIN)/osv-scanner scan source --lockfile go.mod --lockfile api/package-lock.json --lockfile sdk/ts/package-lock.json
	$(GOBIN)/gitleaks git --redact --no-banner .

images: ## Build a distroless, non-root image per binary (patchpilot/<binary>:$(IMAGE_TAG))
	set -e; for spec in $(IMAGE_SPECS); do b=$${spec%%:*}; p=$${spec#*:}; \
	  docker buildx build --load -q -f infra/docker/Dockerfile --build-arg BINARY=$$b $${p:+--build-arg PORT=$$p} -t patchpilot/$$b:$(IMAGE_TAG) . >/dev/null; \
	  echo "built patchpilot/$$b:$(IMAGE_TAG)"; done

image-scan: ## Scan each image's packages for known vulnerabilities (osv-scanner)
	for b in $(BINARIES); do $(GOBIN)/osv-scanner scan image patchpilot/$$b:$(IMAGE_TAG) || exit 1; done

image-check: dev ## Run every image hardened (read-only, no caps, non-root) and probe it
	infra/docker/image-check.sh $(IMAGE_TAG)

sbom: ## CycloneDX SBOM for every binary into bin/sbom/
	mkdir -p bin/sbom
	for b in $(BINARIES); do $(GOBIN)/cyclonedx-gomod app -json -licenses -main cmd/$$b -output bin/sbom/$$b.cdx.json . || exit 1; done

build: ## Build every binary into bin/
	go build -trimpath -o bin/ ./cmd/...

integration: dev ## Fresh scratch DB, migrations up/down/up, then integration tests
	$(PSQL_SU) -c 'DROP DATABASE IF EXISTS $(TEST_DB) WITH (FORCE)' -c 'CREATE DATABASE $(TEST_DB) OWNER pp_owner' \
	  -c 'REVOKE ALL ON DATABASE $(TEST_DB) FROM PUBLIC' \
	  -c 'GRANT CONNECT ON DATABASE $(TEST_DB) TO pp_customer_api, pp_admin_api, pp_delivery_api, pp_worker, pp_ingest_api'
	for step in up down up; do \
	  APP_ENV=test MIGRATION_DATABASE_URL='$(call role_url,pp_owner,$(TEST_DB))' go run ./cmd/migrate $$step || exit 1; \
	done
	APP_ENV=test MIGRATION_DATABASE_URL='$(call role_url,pp_owner,$(TEST_DB))' go run ./cmd/migrate partitions >/dev/null
	PP_TEST_OWNER_URL='$(call role_url,pp_owner,$(TEST_DB))' \
	PP_TEST_CUSTOMER_URL='$(call role_url,pp_customer_api,$(TEST_DB))' \
	PP_TEST_ADMIN_URL='$(call role_url,pp_admin_api,$(TEST_DB))' \
	PP_TEST_DELIVERY_URL='$(call role_url,pp_delivery_api,$(TEST_DB))' \
	PP_TEST_WORKER_URL='$(call role_url,pp_worker,$(TEST_DB))' \
	PP_TEST_INGEST_URL='$(call role_url,pp_ingest_api,$(TEST_DB))' \
	PP_TEST_IDP_URL='$(IDP_URL)' \
PP_TEST_VALKEY_URL='redis://:valkey-local-dev-only@127.0.0.1:56379/0' \
	PP_TEST_S3_URL='http://127.0.0.1:58333' \
	go test -race -count=1 -tags integration ./tests/integration/...

VECTORS := docs/spec/vectors/update-protocol-v1.json
vectors: ## Check the update and data protocol vectors in Go, and the update vectors in Kotlin (JVM java.security) and Swift (CryptoKit); needs kotlinc and macOS
	go test -count=1 -run 'TestVectors|TestDataVectors' ./internal/signing
	mkdir -p bin/crosslang
	kotlinc -nowarn tests/crosslang/kotlin/Verify.kt -include-runtime -d bin/crosslang/verify.jar 2>/dev/null
	set -o pipefail; java -jar bin/crosslang/verify.jar $(VECTORS) | tail -1
	swiftc -O tests/crosslang/swift/Verify.swift -o bin/crosslang/verify-swift
	set -o pipefail; bin/crosslang/verify-swift $(VECTORS) | tail -1

RN_CORE := sdk/react-native/android/src/main/java/dev/patchpilot/rn/core
RN_TEST := sdk/react-native/android/src/test/java/dev/patchpilot/rn/core
sdk-test: ## React Native SDK cores: every protocol vector and the engine scenarios, in Kotlin (JVM) and Swift; needs kotlinc and macOS
	mkdir -p bin/sdk
	kotlinc -nowarn $(RN_CORE)/*.kt $(RN_TEST)/VectorCheck.kt $(RN_TEST)/EngineCheck.kt -include-runtime -d bin/sdk/android-core.jar 2>/dev/null
	set -o pipefail; java -cp bin/sdk/android-core.jar dev.patchpilot.rn.core.VectorCheckKt $(VECTORS) | tail -1
	set -o pipefail; java -cp bin/sdk/android-core.jar dev.patchpilot.rn.core.EngineCheckKt | tail -1
	cd sdk/react-native/ios && swift test 2>&1 | grep -E "Executed .* tests|error" | tail -2

# The user's shell may only have flutter as an fvm wrapper function, which make can't see.
FLUTTER := $(shell command -v flutter >/dev/null 2>&1 && echo flutter || echo fvm flutter)
ANDROID_HOME ?= $(HOME)/Library/Android/sdk
sdk-data-test: ## Data and store SDKs: Go data vectors, Kotlin data + store (JVM, Android host, iOS simulator), Swift, Flutter test and analyze, RN data JS tests; needs a booted iPhone 18 Pro simulator
	go test -count=1 -run 'TestDataVectors' ./internal/signing
	cd sdk/kotlin && ANDROID_HOME=$(ANDROID_HOME) ./gradlew --console=plain -q jvmTest --rerun testAndroidHostTest --rerun iosSimulatorArm64Test --rerun assemble
	@for t in sdk/kotlin/build/test-results/jvmTest sdk/kotlin/build/test-results/iosSimulatorArm64Test \
	  sdk/kotlin/store/build/test-results/testAndroidHostTest sdk/kotlin/store/build/test-results/iosSimulatorArm64Test; do \
	  cat $$t/*.xml | grep '<testsuite ' | sed -E 's/.* tests="([0-9]+)".* failures="([0-9]+)".*/\1 \2/' | \
	  awk -v t=$$t '{n+=$$1; f+=$$2} END {printf "%s: %d tests, %d failures\n", t, n, f}'; done
	set -o pipefail; cd sdk/swift && swift test 2>&1 | grep -E "Executed .* tests|error:" | tail -2
	set -o pipefail; cd sdk/flutter/patchpilot_data && $(FLUTTER) test --reporter=compact 2>&1 | tail -1
	cd sdk/flutter/patchpilot_data && $(FLUTTER) analyze
	set -o pipefail; cd sdk/react-native-data && node --test --test-reporter=tap test/ 2>&1 | grep -E "^# (pass|fail) "

sdk-monitor-test: ## Monitor SDK cores (ADR-0036): the monitor-v1 vectors in Go, Kotlin (JVM) and Swift, the engine scenarios in both, the Android and iOS builds, RN monitor JS tests, Flutter plugin test and analyze
	go test -count=1 -run 'TestVectors' ./internal/domain/monitor
	cd sdk/kotlin && ANDROID_HOME=$(ANDROID_HOME) ./gradlew --console=plain -q :patchpilot-monitor:jvmTest --rerun :patchpilot-monitor:assemble
	@cat sdk/kotlin/monitor/build/test-results/jvmTest/*.xml | grep '<testsuite ' | sed -E 's/.* tests="([0-9]+)".* failures="([0-9]+)".*/\1 \2/' | \
	  awk '{n+=$$1; f+=$$2} END {printf "kotlin monitor: %d tests, %d failures\n", n, f}'
	set -o pipefail; cd sdk/swift && swift test --filter PatchPilotMonitorTests 2>&1 | grep -A1 -E "Suite 'PatchPilotMonitorTests.xctest' (passed|failed)|error:" | tail -1
	cd sdk/swift && xcodebuild -scheme PatchPilotMonitor -destination 'generic/platform=iOS Simulator' -quiet build
	set -o pipefail; cd sdk/react-native-monitor && node --test --test-reporter=tap test/ 2>&1 | grep -E "^# (pass|fail) "
	set -o pipefail; cd sdk/flutter/patchpilot_monitor && $(FLUTTER) test --reporter=compact 2>&1 | tail -1
	cd sdk/flutter/patchpilot_monitor && $(FLUTTER) analyze

node-deps: ## Install pinned Node tooling (OpenAPI lint, TS SDK) from lockfiles
	npm ci --prefix api --no-fund --no-audit
	npm ci --prefix sdk/ts --no-fund --no-audit

generate: ## Regenerate REST servers (api/*.yaml), sqlc stores (db/queries) and RPC code (Go + TS SDK, proto/)
	go generate ./internal/transport/... ./internal/cli/apiclient/...
	$(SQLC) generate
	$(BUF) generate

check-generated: generate ## Fail if regenerating changes any committed file
	@test -z "$$(git status --porcelain -- $(GENERATED))" || { git status --porcelain -- $(GENERATED); echo "generated code is stale or uncommitted: run make generate and commit"; exit 1; }

api-lint: ## Lint OpenAPI contracts (Redocly recommended-strict)
	npm run --silent --prefix api lint

proto-lint: ## Lint RPC contracts (buf STANDARD rules)
	$(BUF) lint

sdk: ## Typecheck and build the TS RPC SDK into sdk/ts/dist
	npm run --silent --prefix sdk/ts build

ci: lint race security build sbom api-lint proto-lint check-generated sdk integration images image-scan image-check ## Everything CI runs

deploy-config: ## Validate the single-unit stack, its edge and egress proxy configs (ADR-0011, ADR-0024)
	$(UNIT) config --quiet
	docker run --rm -v $(CURDIR)/infra/deploy/Caddyfile:/etc/caddy/Caddyfile:ro -e DOMAIN=example.com -e HTTP_PORT=80 -e HTTPS_PORT=443 -e ADMIN_PORT=8444 -e OPS_USER=ops -e OPS_PASSWORD_HASH='$$2a$$14$$S/ljreQIjFqXaLSUql7YZOtRa7j5.XLGp0pvNpF/T6ir3p5ss4Mpe' \
		caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
	docker run --rm -v $(CURDIR)/infra/deploy/egress/squid.conf:/etc/squid/squid.conf:ro -v $(CURDIR)/infra/deploy/egress-allowlist.txt:/etc/squid/allowlist.txt:ro --entrypoint /usr/sbin/squid-gnutls \
		ubuntu/squid:7.2-26.04@sha256:70dc38bde1704c88ec1d8c1e05a915f88ea0530236468b53b19942aafa264698 -k parse -f /etc/squid/squid.conf

deploy-up: ## Build and start the whole product as one unit (needs NPM_TOKEN with read:packages)
	@test -n "$$NPM_TOKEN" || { echo "NPM_TOKEN is required to build the web apps (try NPM_TOKEN=\$$(gh auth token))"; exit 1; }
	$(UNIT) up -d --build

local-ca: ## Local unit only: copy Caddy's local CA certificate (public part) for the blackbox probes
	mkdir -p bin && rm -rf bin/local-ca.crt
	$(UNIT) exec -T edge cat /data/caddy/pki/authorities/local/root.crt > bin/local-ca.crt
	$(UNIT) up -d --no-build --force-recreate blackbox

drills: ## Outage drills on the running local unit: Postgres, Valkey, egress, object store, worker crash, retention (about 10 min)
	sh infra/deploy/drills.sh

load: dev ## k6 load runs on delivery check, events and the customer API, against a scratch copy of the dev database
	sh tests/load/run.sh

deploy-check: ## Live staff-ingress and egress checks against a running local unit (ADR-0024)
	sh infra/deploy/check.sh

partitions: ## Create and drop the unit's monitoring day partitions now (ADR-0036 §15; the host timer runs this daily)
	$(UNIT) run --rm migrate partitions

backup: ## Run one backup of the unit now (ADR-0032; the host timer runs this nightly)
	$(UNIT) --profile backup run --rm --build backup

backup-drill: dev ## Back up the dev stack and restore it into a scratch Postgres, with a throwaway key
	infra/docker/backup/drill-local.sh

deploy-down: ## Stop the single-unit stack (keeps its volumes)
	$(UNIT) down

# The script needs systemd, so this proves the input checks and the dry run, not a real host run.
HOST_RUN := docker run --rm -v $(CURDIR)/infra/host/setup.sh:/setup.sh:ro -e PATCHPILOT_DIR=/srv/patchpilot/patchpilot-BE -e DEPLOY_ENV=/srv/patchpilot/production.env
HOST_IMG := ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
host-check: ## Lint infra/host/setup.sh (shellcheck, bash -n), check it refuses to run without a key, and dry-run it in Ubuntu 24.04
	shellcheck infra/host/setup.sh
	bash -n infra/host/setup.sh
	@out=$$($(HOST_RUN) $(HOST_IMG) bash /setup.sh 2>&1); rc=$$?; \
	  if [ $$rc -eq 2 ] && grep -q 'DEPLOY_SSH_KEY is required' <<<"$$out"; then echo "ok   refuses to run without DEPLOY_SSH_KEY"; else echo "FAIL no refusal without DEPLOY_SSH_KEY (exit $$rc): $$out"; exit 1; fi
	@set -o pipefail; $(HOST_RUN) -e DRY_RUN=1 -e 'DEPLOY_SSH_KEY=ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHostCheckDryRunOnlyNotARealKey00000000 host-check' $(HOST_IMG) bash /setup.sh | tail -1
