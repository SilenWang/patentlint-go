#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
python oracle/regex/extract_patterns.py
python oracle/regex/generate_expected.py
