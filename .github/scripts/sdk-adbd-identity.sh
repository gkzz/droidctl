#!/usr/bin/env bash
# Inspect only a trusted SDK system.img or a local test fixture.
set -euo pipefail
export LC_ALL=C
umask 077
stage=setup
work=$(mktemp -d)
trap 'status=$?; if (( status != 0 )); then echo "SDK inspection failed at $stage" >&2; fi; rm -rf -- "$work"' EXIT
image=$(realpath -- "$1")
cd "$work"

stage=system-format
if [[ $(od -An -N4 -tx1 "$image" | tr -d ' ') == 3aff26ed ]]; then
    echo 'system.img format=Android sparse'
    stage=sparse-conversion
    simg2img "$image" system.raw
    image=$PWD/system.raw
fi

check_filesystem() {
    local format
    if ! format=$(blkid -p -s TYPE -o value "$1") || [[ ! $format =~ ^[a-zA-Z0-9._+-]{1,64}$ ]]; then
        format=unknown
    fi
    printf '%s filesystem=%s\n' "$2" "$format"
    [[ $format == ext4 ]]
}

# debugfs can return success on a missing inode or a short read.
inode_size() {
    debugfs -R "stat $2" "$1" 2>/dev/null |
        awk '/^User:/ { for (i = 1; i < NF; i++) if ($i == "Size:") print $(i+1) }'
}

dump_file() {
    local expected=$4
    [[ $expected =~ ^[1-9][0-9]*$ ]]
    debugfs -R "dump $2 $3" "$1" >/dev/null 2>&1
    [[ $(stat -c %s -- "$3") == "$expected" ]]
}

stage=system-filesystem
check_filesystem "$image" system
stage=apex-location
for dir in /system/apex /apex; do
    for suffix in apex capex; do
        path="$dir/com.android.adbd.$suffix"
        size=$(inode_size "$image" "$path")
        if [[ -n $size ]]; then
            echo "package=$path"
            break 2
        fi
    done
done
[[ -n $size ]]
stage=apex-extraction
dump_file "$image" "$path" package.zip "$size"
if [[ $suffix == capex ]]; then
    stage=original_apex
    unzip -p package.zip original_apex > module.apex
else
    mv package.zip module.apex
fi
stage=apex_payload.img
unzip -p module.apex apex_payload.img > payload.img
stage=payload-filesystem
check_filesystem payload.img payload
stage=bin/adbd
size=$(inode_size payload.img /bin/adbd)
dump_file payload.img /bin/adbd adbd "$size"
# readelf can report structural errors on stderr and still exit successfully.
stage=elf-header
readelf -h adbd >/dev/null 2>header.err
[[ ! -s header.err ]]
stage=elf-notes
readelf -n adbd >notes.txt 2>notes.err
[[ ! -s notes.err ]]
build=$(sed -nE 's/^[[:space:]]*Build ID: ([0-9a-f]+)$/\1/p' notes.txt)
stage=sha256
digest=$(sha256sum adbd)
echo "SHA-256=${digest%% *}"
if [[ $build =~ ^[0-9a-f]+$ ]]; then
    echo "ELF Build ID=$build"
else
    echo "ELF Build ID=unknown"
fi
