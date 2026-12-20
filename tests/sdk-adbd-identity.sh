#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
identity_script="$repo_root/.github/scripts/sdk-adbd-identity.sh"
if [[ ! -f "$identity_script" ]]; then
  printf 'SDK identity script is missing: %s\n' "$identity_script" >&2
  exit 1
fi

for tool in mke2fs debugfs zip unzip sha256sum readelf; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'required test tool not found: %s\n' "$tool" >&2
    exit 1
  fi
done

work_dir=$(mktemp -d)
trap 'rm -rf -- "$work_dir"' EXIT

binary=/bin/true
if [[ ! -r "$binary" ]]; then
  printf 'synthetic ELF fixture is unavailable: %s\n' "$binary" >&2
  exit 1
fi
expected_sha=$(sha256sum "$binary" | awk '{print $1}')
expected_build_id=$(readelf -n "$binary" | awk '/Build ID:/ {print $3; exit}')
if [[ -z "$expected_build_id" ]]; then
  printf 'synthetic ELF fixture has no build ID: %s\n' "$binary" >&2
  exit 1
fi

make_payload() {
  local payload_root=$1
  mkdir -p "$payload_root/bin"
  cp "$binary" "$payload_root/bin/adbd"
  truncate -s 16M "$payload_root/../apex_payload.img"
  mke2fs -q -t ext4 -b 1024 -F -d "$payload_root" "$payload_root/../apex_payload.img"
}

make_system_image() {
  local source_root=$1
  local output=$2
  truncate -s 64M "$output"
  mke2fs -q -t ext4 -b 1024 -F -d "$source_root" "$output"
}

expect_identity() {
  local image=$1
  local result
  result=$(bash "$identity_script" "$image") || {
    printf 'identity lookup failed for supported fixture: %s\n' "$image" >&2
    return 1
  }
  if ! grep -Fxq "SHA-256=$expected_sha" <<<"$result"; then
    printf 'missing expected SHA-256 in output for %s\n%s\n' "$image" "$result" >&2
    return 1
  fi
  if ! grep -Fxq "ELF Build ID=$expected_build_id" <<<"$result"; then
    printf 'missing expected ELF Build ID in output for %s\n%s\n' "$image" "$result" >&2
    return 1
  fi
}

for location in apex capex; do
  fixture="$work_dir/$location"
  payload_root="$fixture/payload-root"
  mkdir -p "$payload_root"
  make_payload "$payload_root"
  apex_file="$fixture/adbd.apex"
  (cd "$fixture" && zip -q "$apex_file" apex_payload.img)

  system_root="$fixture/system-root"
  if [[ "$location" == apex ]]; then
    target_dir="$system_root/system/apex"
    target_file="$target_dir/com.android.adbd.apex"
    mkdir -p "$target_dir"
    cp "$apex_file" "$target_file"
  else
    target_dir="$system_root/system/apex"
    target_file="$target_dir/com.android.adbd.capex"
    mkdir -p "$target_dir"
    capex_root="$fixture/capex-root"
    mkdir -p "$capex_root"
    cp "$apex_file" "$capex_root/original_apex"
    (cd "$capex_root" && zip -q "$target_file" original_apex)
  fi
  image="$fixture/system.img"
  make_system_image "$system_root" "$image"
  expect_identity "$image"
done

# Both fixtures use 1 KiB blocks. Keep the first block of the target file.
truncate_inside_file() {
  local block
  block=$(debugfs -R "bmap $2 1" "$1" 2>/dev/null)
  [[ $block =~ ^[1-9][0-9]*$ ]]
  truncate -s "$((block * 1024))" "$1"
}

expect_incomplete_extraction() {
  local output="$work_dir/broken.out"
  if bash "$identity_script" "$1" >"$output" 2>&1 ||
     grep -Eq '^(SHA-256|ELF Build ID)=' "$output" ||
     ! grep -Fxq "SDK inspection failed at $2" "$output"; then
    printf 'expected failure at %s before reporting identity\n' "$2" >&2
    cat "$output" >&2
    return 1
  fi
}

fixture="$work_dir/apex"
truncate_inside_file "$fixture/system.img" /system/apex/com.android.adbd.apex
expect_incomplete_extraction "$fixture/system.img" apex-extraction

# Repackage the truncated payload so the enclosing ZIP is valid.
truncate_inside_file "$fixture/apex_payload.img" /bin/adbd
broken="$work_dir/broken"
mkdir -p "$broken/system/apex"
(cd "$fixture" && zip -q "$broken/system/apex/com.android.adbd.apex" apex_payload.img)
make_system_image "$broken" "$work_dir/broken.img"
expect_incomplete_extraction "$work_dir/broken.img" bin/adbd

unsupported="$work_dir/unsupported.img"
truncate -s 8M "$unsupported"
mke2fs -q -t ext4 -F "$unsupported"
if bash "$identity_script" "$unsupported" >"$work_dir/unsupported.out" 2>&1; then
  printf 'identity lookup unexpectedly accepted an unsupported image\n' >&2
  cat "$work_dir/unsupported.out" >&2
  exit 1
fi

expect_filesystem_rejection() {
  local image=$1
  local expected=$2
  local label=$3
  local output="$work_dir/$label.out"
  if bash "$identity_script" "$image" >"$output" 2>&1; then
    printf '%s image was unexpectedly accepted\n' "$label" >&2
    cat "$output" >&2
    return 1
  fi
  if ! grep -Fxq "$expected" "$output"; then
    printf '%s image did not report %s\n' "$label" "$expected" >&2
    cat "$output" >&2
    return 1
  fi
}

ext2_image="$work_dir/ext2.img"
truncate -s 8M "$ext2_image"
mke2fs -q -t ext2 -F "$ext2_image"
expect_filesystem_rejection "$ext2_image" 'system filesystem=ext2' ext2

empty_image="$work_dir/empty.img"
: > "$empty_image"
expect_filesystem_rejection "$empty_image" 'system filesystem=unknown' empty

printf 'SDK adbd identity fixtures passed\n'
