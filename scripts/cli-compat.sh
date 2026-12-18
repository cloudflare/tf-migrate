#!/usr/bin/env bash

# cli-compat
# Runs a v4 -> v5 migration end to end with one CLI (terraform or tofu), so a
# difference between the two shows up in CI instead of in a user's terminal.
# OpenTofu writes registry.opentofu.org into .terraform.lock.hcl, which once
# made the version check reject every OpenTofu project (#299).
#
# Needs no Cloudflare credentials: init downloads the provider, and validate
# only checks the config against its schema.
#
# Usage:
#   ./scripts/cli-compat.sh terraform|tofu [path/to/tf-migrate]

set -euo pipefail

CLI="${1:?usage: $0 terraform|tofu [path/to/tf-migrate]}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TF_MIGRATE="$(realpath "${2:-$SCRIPT_DIR/../bin/tf-migrate}")"
# Pinned so the migration doesn't call the GitHub API for the latest release.
TARGET_VERSION="${TARGET_PROVIDER_VERSION:-5.30.0}"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
cp "$SCRIPT_DIR/cli-compat/main.tf" "$WORK/"
cd "$WORK"

echo "==> $CLI version"
"$CLI" version

echo "==> $CLI init (v4)"
"$CLI" init -input=false -backend=false -no-color
grep '^provider' .terraform.lock.hcl

echo "==> tf-migrate migrate"
"$TF_MIGRATE" --config-dir . migrate --skip-phase-check --no-backup \
  --target-provider-version "$TARGET_VERSION"
grep -q 'cloudflare_dns_record' main.tf || { echo "migration didn't rename cloudflare_record" >&2; exit 1; }

echo "==> $CLI init -upgrade (v$TARGET_VERSION)"
"$CLI" init -input=false -backend=false -upgrade -no-color

echo "==> $CLI validate"
"$CLI" validate -no-color
