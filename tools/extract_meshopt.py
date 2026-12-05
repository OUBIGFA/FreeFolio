"""Extract the unchanged WASM shipped in meshoptimizer's official JS release.

Download js/meshopt_simplifier.js at the revision in third_party/meshoptimizer/
README.md, then pass its local path. No JavaScript is executed.
"""

import hashlib
from pathlib import Path
import re
import sys


SOURCE_SHA256 = "c3098ee4cb4fc242b84f064c88898e76e44bf58b0e1f693507f323c08cdbb5ed"
ROOT = Path(__file__).resolve().parents[1]


def extract(source):
    if hashlib.sha256(source).hexdigest() != SOURCE_SHA256:
        raise ValueError("meshoptimizer source checksum mismatch")
    text = source.decode("utf-8")
    packed = re.search(r"var wasm\s*=\s*'([^']+)'", text)[1]
    table = [int(n) for n in re.search(r"var wasmpack = new Uint8Array\(\[([^]]+)\]", text)[1].split(",") if n.strip()]
    data = [ord(ch) - (97 if ord(ch) > 96 else 39 if ord(ch) > 64 else -4) for ch in packed]
    result = bytearray()
    i = 0
    while i < len(data):
        value = data[i]
        if value < 60:
            result.append(table[value])
        else:
            i += 1
            result.append((value - 60) * 64 + data[i])
        i += 1
    if result[:8] != b"\0asm\x01\0\0\0":
        raise ValueError("invalid WASM header")
    return result


if __name__ == "__main__":
    target = ROOT / "internal/model3d/meshopt_simplifier.wasm"
    target.write_bytes(extract(Path(sys.argv[1]).read_bytes()))
    print(f"{len(target.read_bytes())} bytes, SHA-256 {hashlib.sha256(target.read_bytes()).hexdigest()}")
