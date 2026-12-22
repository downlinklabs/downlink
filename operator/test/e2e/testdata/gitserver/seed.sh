#!/bin/sh
# seed.sh <repo> <path=content>...   Commits each file to main of /srv/git/<repo>.git and prints the new HEAD.
# seed.sh <repo> --tag <name>         Creates an annotated tag at main.
set -eu
repo="/srv/git/$1.git"; shift
work="$(mktemp -d)"
if [ ! -d "$repo" ]; then
  git init -q --bare -b main "$repo"
  git -C "$repo" config uploadpack.allowFilter true
  git -C "$repo" config uploadpack.allowAnySHA1InWant true
fi
git -C "$work" init -q -b main
git -C "$work" config user.email e2e@downlink.test
git -C "$work" config user.name e2e
if git -C "$repo" rev-parse -q --verify main >/dev/null; then
  git -C "$work" fetch -q "$repo" main && git -C "$work" reset -q --hard FETCH_HEAD
fi
if [ "${1:-}" = "--tag" ]; then
  git -C "$work" tag -a "$2" -m "$2"
  git -C "$work" push -q "$repo" "refs/tags/$2"
  git -C "$repo" rev-parse "$2^{commit}"
  exit 0
fi
for pair in "$@"; do
  path="${pair%%=*}"; content="${pair#*=}"
  mkdir -p "$work/$(dirname "$path")"
  printf '%s\n' "$content" > "$work/$path"
done
git -C "$work" add -A
git -C "$work" commit -q -m "seed $(date +%s%N)"
git -C "$work" push -q "$repo" main
git -C "$repo" rev-parse main
