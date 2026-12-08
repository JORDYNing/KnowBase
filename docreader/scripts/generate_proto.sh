#!/usr/bin/env bash
set -euo pipefail

# Use the docreader lockfile's Python environment. PROTO_PYTHON can select an
# isolated environment containing the same grpcio-tools/protobuf versions.
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$repo_root"
proto_python="${PROTO_PYTHON:-python3}"
python_only=false
if [[ "${1:-}" == "--python-only" && "$#" == 1 ]]; then
    python_only=true
elif [[ "$#" != 0 ]]; then
    echo "Usage: $0 [--python-only]" >&2
    exit 2
fi

"$proto_python" -c 'import grpc_tools.protoc'
if ! "$python_only"; then
    command -v protoc-gen-go >/dev/null || { echo "Install protoc-gen-go v1.36.6" >&2; exit 1; }
    command -v protoc-gen-go-grpc >/dev/null || { echo "Install protoc-gen-go-grpc v1.5.1" >&2; exit 1; }
fi

"$proto_python" -m grpc_tools.protoc -Idocreader/proto \
    --python_out=docreader/proto --pyi_out=docreader/proto \
    --grpc_python_out=docreader/proto docreader/proto/docreader.proto
if ! "$python_only"; then
    "$proto_python" -m grpc_tools.protoc -Idocreader/proto \
        --go_out=docreader/proto --go_opt=paths=source_relative \
        --go-grpc_out=docreader/proto --go-grpc_opt=paths=source_relative \
        docreader/proto/docreader.proto
fi

"$proto_python" - <<'PY'
from pathlib import Path
path = Path('docreader/proto/docreader_pb2_grpc.py')
text = path.read_text()
path.write_text(text.replace('import docreader_pb2 as ', 'from docreader.proto import docreader_pb2 as '))
PY
echo "Protocol sources generated successfully."
