# Unicode word dictionary

FreeFolio's native word selection, movement and deletion use ICU's Chinese and
Japanese word data, independently of Incipit's editor implementation.

- Source: [ICU release-78.3 cjdict.txt](https://github.com/unicode-org/icu/blob/release-78.3/icu4c/source/data/brkitr/dictionaries/cjdict.txt)
- Source SHA-256: `e73fd72048981d0cc13e9dc436a7eaba07ffb6eff58c8a59dc75c1df746663a0`
- Generator: [build_word_dictionary.py](../../tools/build_word_dictionary.py)
- Output: `internal/wordboundary/dictionary.bin.gz`, 315,964 entries
- Output SHA-256: `a51e153afaa6d54eb7f87835fae0d85e24c48b0825a42dba55ec0d93192f6c1e`

The compressed artifact is a deterministic index of the original word/cost data.
The generator accepts only the pinned source checksum. Run it with a local copy:

```sh
python -X utf8 tools/build_word_dictionary.py path/to/cjdict.txt
```

[LICENSE](LICENSE) contains ICU's Unicode license and third-party terms.
[NOTICE.txt](NOTICE.txt) preserves the source data's notices, including Chromium,
Libtabe and IPADIC. These data notices remain applicable; the MIT application
license does not replace them. No Incipit source, tests, artwork or binary data
format is included. The boundary implementation is FreeFolio's own code; it is
not a bit-for-bit implementation of ICU's language-specific break engines.
