#!/bin/bash
# 转发到仓库根目录的 tools/build.py（优先 python3）。
set -eu
HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if command -v python3 >/dev/null 2>&1; then
  exec python3 "$HERE/../tools/build.py" "$@"
fi
exec python "$HERE/../tools/build.py" "$@"
