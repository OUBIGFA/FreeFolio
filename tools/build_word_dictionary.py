"""Build the embedded word dictionary from a checksum-verified ICU data file."""

import argparse
import gzip
import hashlib
import struct
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SOURCE_SHA256 = "e73fd72048981d0cc13e9dc436a7eaba07ffb6eff58c8a59dc75c1df746663a0"


def build(source):
    raw = source.read_bytes()
    if hashlib.sha256(raw).hexdigest() != SOURCE_SHA256:
        raise ValueError("Expected the unmodified ICU release-78.3 cjdict.txt")
    entries = {}
    notices = []
    for line in raw.decode("utf-8-sig").splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            notices.append(line.rstrip())
            continue
        word, cost = line.split("\t")
        entries[word] = min(entries.get(word, 65535), int(cost))
    words = sorted(entries, key=lambda s: s.encode("utf-8"))
    blob = bytearray()
    offsets = [0]
    for word in words:
        blob.extend(word.encode("utf-8"))
        offsets.append(len(blob))
    payload = b"FFWD1" + struct.pack("<IH", len(words), max(map(len, words)))
    payload += struct.pack(f"<{len(offsets)}I", *offsets)
    payload += struct.pack(f"<{len(words)}H", *(entries[w] for w in words))
    payload += blob
    target = ROOT / "internal/wordboundary/dictionary.bin.gz"
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(gzip.compress(payload, compresslevel=9, mtime=0))
    notice = ROOT / "third_party/icu-word-data/NOTICE.txt"
    notice.parent.mkdir(parents=True, exist_ok=True)
    notice.write_text("\n".join(notices) + "\n", encoding="utf-8")
    print(f"{len(words)} words; {len(payload)} unpacked bytes; {target.stat().st_size} embedded bytes")
    print(hashlib.sha256(target.read_bytes()).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    build(parser.parse_args().source)
