# Wheel is not vendored

`patentlint-1.0.0-py3-none-any.whl` is distributed under
**PolyForm-Strict-1.0.0**, which prohibits redistribution, so it is not in this
repository and `*.whl` is gitignored here.

The baseline is still fully reproducible: `oracle/MANIFEST.json` pins

- the wheel name and sha256
  (`a2d9d43e1303d07f5edecd18659a52c6241b3a11cd920fd2e0e5b656b4f1e8da`),
- the exact pydantic / python-docx / snowballstemmer / Go / Node versions,
- the hash of every fixture and every frozen expectation.

## To run the Python side

```bash
export PATENTLINT_WHEEL=/path/to/patentlint-1.0.0-py3-none-any.whl
pixi run oracle:refresh   # verifies the hash, installs locally, rebuilds expected/
```

`oracle:test` works without the wheel: it verifies the frozen files against the
manifest and replays them through the Go contract. Only regeneration needs the
binary.

Ask the project owner for the wheel; do not copy it from another workspace and
never commit it.
