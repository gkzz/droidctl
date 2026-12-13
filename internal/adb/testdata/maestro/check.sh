#!/usr/bin/env bash
# Host-only exercise of the pinned retry wrapper with synthetic inputs.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(realpath "$(mktemp -d)")
trap 'rm -rf "$root"' EXIT
revision=0ecd808504036a6ae62e3d8d36b4b3f78602aef5
git -C "${1:?pass a local maestro-playground repository}" show "$revision:e2e/test_android_with_retry" > "$root/wrapper"
echo "e34c0e6d2922b87de93a17d6d3928c196426be79b41d53f65257d508863f3499  $root/wrapper" | sha256sum -c -

mkdir "$root/bin"
for name in maestro-task python3 sleep collect; do
  ln -s "$here/fake" "$root/bin/$name"
done
for tool in bash cat grep ln mkdir mktemp mv paste rm timeout touch; do
  ln -s "$(type -P "$tool")" "$root/bin/$tool"
done
export PATH="$root/bin" E2E_FLOW=unicode
run_case() {
  export scenario=$1 pilot=$2 GITHUB_WORKSPACE="$root/$1-$2"
  if [[ $pilot == enabled ]]; then
    ln -sf "$here/observe" "$root/bin/mise"
  else
    ln -sf "$here/fake" "$root/bin/mise"
  fi
  mkdir -p "$GITHUB_WORKSPACE/e2e"
  cd "$GITHUB_WORKSPACE"
  echo 'load_android_env() { return 0; }' > e2e/android_env.sh
  export state="$GITHUB_WORKSPACE/private"
  mkdir "$state"
  export collector="$root/bin/collect"
  if [[ $scenario == unavailable ]]; then collector="$root/bin/missing"; fi
  status=0
  bash "$root/wrapper" > output 2>&1 || status=$?
  events=$(paste -sd, "$state/events")
  if [[ $status != "$3" || $events != "$4" ]]; then
    echo "$scenario/$pilot: exit $status, events $events" >&2
    exit 1
  fi
  if [[ $pilot == enabled && $scenario != success ]]; then
    [[ $(cat "$state/initial") == 37 && $(cat "$state/collection") == "$5" ]]
  else
    [[ ! -e $state/collection ]]
  fi
  dir=artifacts/maestro/android/unicode
  if [[ $events == *,retry ]]; then
    [[ $(cat "$dir/maestro.log") == retry ]]
  fi
  case "$scenario" in
    deviceInfo) test -f "$dir/maestro-first-attempt.log" ;;
    anr|retry-failed|timeout) test -f "$dir"-first-attempt.*/unicode/maestro.log ;;
    *) test -f "$dir/maestro.log" ;;
  esac
  if grep -q 'PRIVATE' output; then exit 1; fi
  echo "PASS $scenario/$pilot"
}
compare() {
  run_case "$1" disabled "$2" "${3/,collect/}"
  run_case "$1" enabled "$2" "$3" "$4"
}
compare success 0 first skipped
compare ordinary 37 first,collect,detect 0
compare deviceInfo 0 first,collect,sleep,retry 0
compare anr 0 first,collect,detect,dismiss,sleep,retry 0
compare dismiss-failed 37 first,collect,detect,dismiss 0
compare retry-failed 42 first,collect,detect,dismiss,sleep,retry 0
compare incomplete 37 first,collect,detect 3
compare timeout 0 first,collect,detect,dismiss,sleep,retry 124
compare unavailable 37 first,detect 127
