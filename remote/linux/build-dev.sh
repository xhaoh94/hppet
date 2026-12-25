#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail
root=$(cd -- "$(dirname -- "$0")/../.." && pwd)
cd "$root"
out="$root/target/remote-linux"
jobs=${JOBS:-4}
export TAILRTC_MBEDTLS_PREFIX="$out/mbedtls"

# TailRTC requires DTLS-SRTP, which is disabled by the stock Mbed TLS
# configuration. Reuse TailRTC's checked-in minimal configuration so the
# installed headers and libraries agree on the enabled API. Keep the shared
# cache under target/remote/cache so offline VMware builds can use it.
tailrtc_dir="$root/remote/upstream/tailrtc"
tailrtc_cache="$tailrtc_dir/.deps/cache"
mkdir -p "$tailrtc_cache"
archive="$root/target/remote/cache/mbedtls-3.6.4.tar.bz2"
if [[ -f "$archive" && ! -f "$tailrtc_cache/mbedtls-3.6.4.tar.bz2" ]]; then
    cp "$archive" "$tailrtc_cache/mbedtls-3.6.4.tar.bz2"
fi
bash "$tailrtc_dir/scripts/build_mbedtls_min.sh"

cmake -S remote/linux -B "$out/host" -DCMAKE_BUILD_TYPE=Release
cmake --build "$out/host" --parallel "$jobs"
cd go
export CGO_LDFLAGS="-L$out/host/lib -L$TAILRTC_MBEDTLS_PREFIX/lib"
CGO_ENABLED=1 go build -tags hppet_remote -trimpath -o "$out/hppet-remote" ./cmd/hppet-remote
CGO_ENABLED=1 go test -count=1 -tags hppet_remote ./internal/remote ./cmd/hppet-remote
if [[ ${1:-} == --worker-only ]]; then exit 0; fi
version=$(python3 -c 'import json; print(json.load(open("mygo.json"))["version"])')
CGO_ENABLED=0 go build -tags hppet_remote -ldflags "-X 'github.com/egoist/mygo.packageName=hppdesk Dev' -X github.com/egoist/mygo.packageVersion=$version -X github.com/egoist/mygo.packageIdentifier=com.ylk.hppet.dev" -o "$out/hppet-dev" .
if [[ -d vendor ]]; then
    rm -rf "$out/vendor"
    cp -a vendor "$out/vendor"
else
    go mod vendor -o "$out/vendor"
fi
cd ..
python3 remote/linux/package.py "$out/vendor"
