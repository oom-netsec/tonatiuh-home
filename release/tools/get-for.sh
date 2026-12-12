#!/bin/bash
# get.sh made for one Releases URL, printed on stdout. build.sh makes the shipped one with «-» (the pinned release key) and the
# repository's https Releases URL. Tests and the matrix make theirs with a test key and a fake Release over http on their own
# network; those copies are never shipped (the pinned key would reject what they install).
# Usage: get-for.sh <get.sh> <public key file | -> <Releases URL, without the trailing />
set -euo pipefail
get=${1:?usage: get-for.sh <get.sh> <key.pub|-> <releases URL>}; key=${2:?}; url=${3:?}
[[ $url =~ ^https?://[A-Za-z0-9.:-]+(/[A-Za-z0-9._~-]+)*$ ]] || { echo "get-for.sh: not a URL: $url" >&2; exit 2; }
k=; [ "$key" = - ] || k=$(cut -d' ' -f1,2 "$key")
[[ -z $k || $k =~ ^ssh-ed25519\ [A-Za-z0-9+/=]+$ ]] || { echo "get-for.sh: not an ed25519 public key: $key" >&2; exit 2; }
n=$(grep -c "^PINNED_KEY='\|^RELEASES='\|^PROTO=https$" "$get"); [ "$n" = 3 ] || { echo "get-for.sh: $get has not the three lines it changes" >&2; exit 2; }
sed -e "s|^RELEASES='.*'$|RELEASES='$url'|" -e "s|^PROTO=https$|PROTO=${url%%:*}|" ${k:+-e "s|^PINNED_KEY='.*'$|PINNED_KEY='$k'|"} "$get"
