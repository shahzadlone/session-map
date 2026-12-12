#!/bin/sh
# Regenerate with `go generate ./internal/viveplan` on Linux x86_64.
# Supply VIVE_ARTIFACT=/path/to/archived.zip for offline wheel installation.
# After artifact expiry a trusted clean checkout at REV, built with its pinned
# Lean toolchain and ./dev build, can be selected with VIVE_SOURCE=/path/to/vive.
set -eu
cd "$(dirname "$0")"
rev=5381906282877b20108874a9dca625b0ff98beca
artifact=16585348842
zip_sha=d98c294b69373795f6a3a40d48a7eec4e2afbc8df73e38f9f4118034166dbdaa
wheel=vive_compiler-0.1.0+g${rev}-py3-none-linux_x86_64.whl

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -n "${VIVE_SOURCE:-}" ]; then
    root=$(cd "$VIVE_SOURCE" && pwd -P)
    test "$(git -C "$root" rev-parse HEAD)" = "$rev" || { echo "expected Vive checkout $rev" >&2; exit 1; }
    test -z "$(git -C "$root" status --porcelain)" || { echo 'expected clean Vive sources' >&2; exit 1; }
    vive=$root/vive
else
    test "$(uname -sm)" = 'Linux x86_64' || { echo 'wheel requires Linux x86_64' >&2; exit 1; }
    if [ -n "${VIVE_ARTIFACT:-}" ]; then
        cp -- "$VIVE_ARTIFACT" "$tmp/compiler.zip"
    else
        # Digest published by api.github.com/repos/vive-code-lang/vive/actions/artifacts/16585348842
        curl --proto '=https' --proto-redir '=https' -fsSL -o "$tmp/compiler.zip" \
            "https://nightly.link/vive-code-lang/vive/actions/artifacts/$artifact.zip"
    fi
    (cd "$tmp" && printf '%s  compiler.zip\n' "$zip_sha" | sha256sum -c - && unzip -q compiler.zip "$wheel")
    python3 -I -m venv "$tmp/venv"
    "$tmp/venv/bin/python" -I -m pip --isolated --disable-pip-version-check install --no-deps --no-index "$tmp/$wheel"
    vive=$tmp/venv/bin/vive
    test "$("$vive" --version)" = "0.1.0+g$rev"
fi
python3 -I generate.py "$vive" "$tmp" "$rev" "$@"
