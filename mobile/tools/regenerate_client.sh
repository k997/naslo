#!/usr/bin/env bash
#
# Regenerate mobile/nasd_api/ from docs/api/openapi.yaml (ticket naslo-awk).
#
# Pipeline discipline (decision recorded on naslo-awk):
#   1. Generator is pinned in mobile/openapitools.json (single version pin);
#      the openapi-generator-cli jar is fetched from Maven Central into
#      mobile/.generator/ (never committed).
#   2. The ORIGINAL spec must pass strict validation with EXACTLY the error
#      set registered in tools/known-spec-gaps.txt — or with no errors at
#      all. Anything else aborts: a new dangling ref or spec drift must be
#      fixed upstream / registered deliberately, never silently skipped
#      (诚实降级: no fail-open via --skip-validate-spec on the original).
#   3. Known gaps are filled on a TEMP COPY only (fill_known_spec_gaps.py);
#      docs/api/openapi.yaml is never modified by this pipeline. Generation
#      itself always runs strict (no --skip-validate-spec anywhere).
#   4. Generator extras (test/doc/CI scaffolds) are pruned; a fixed
#      analysis_options.yaml is applied; the result replaces mobile/nasd_api/
#      atomically and `flutter pub get` refreshes the lockfile.
#   5. The generated package is COMMITTED. Regeneration is a deliberate
#      `make mobile-api-generate` whose diff is reviewed like any code change.
#
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
MOBILE="$ROOT/mobile"
SPEC="$ROOT/docs/api/openapi.yaml"
OUT_DIR="$MOBILE/nasd_api"
JAR_DIR="$MOBILE/.generator"
GAPS_FILE="$MOBILE/tools/known-spec-gaps.txt"
CONFIG="$MOBILE/tools/generator-config.yaml"

command -v java >/dev/null || { echo "java not found (openapi-generator-cli requires JRE 11+)"; exit 1; }
command -v python3 >/dev/null || { echo "python3 not found"; exit 1; }
[ -f "$SPEC" ] || { echo "spec not found: $SPEC"; exit 1; }

GEN_VERSION="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["generator-cli"]["version"])' "$MOBILE/openapitools.json")"
JAR="$JAR_DIR/openapi-generator-cli-$GEN_VERSION.jar"
if [ ! -f "$JAR" ]; then
  echo "regenerate: fetching openapi-generator-cli $GEN_VERSION (pinned in mobile/openapitools.json)"
  mkdir -p "$JAR_DIR"
  curl -sfL -o "$JAR" \
    "https://repo1.maven.org/maven2/org/openapitools/openapi-generator-cli/$GEN_VERSION/openapi-generator-cli-$GEN_VERSION.jar"
fi

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "regenerate: strict-validating original spec ($SPEC)"
STRICT_LOG="$WORK/strict.log"
if java -jar "$JAR" generate -g dart -i "$SPEC" -o "$WORK/probe" -c "$CONFIG" >"$STRICT_LOG" 2>&1; then
  GEN_INPUT="$SPEC"
  echo "regenerate: strict validation PASS (no known gaps)"
  if [ -f "$GAPS_FILE" ] && grep -q '>>> EXPECTED' "$GAPS_FILE"; then
    echo "regenerate: NOTE - tools/known-spec-gaps.txt still registers gaps; prune it if upstream fixed them"
  fi
else
  # Extract the strict-validation error lines (TAB + "-..." lines in the
  # SpecValidationException dump) and compare against the registered gaps.
  grep $'^\t-' "$STRICT_LOG" | sed $'s/^\t-//' >"$WORK/actual.txt" || true
  sed -n '/^# >>> EXPECTED/,/^# <<< EXPECTED/p' "$GAPS_FILE" \
    | grep -v '^#' | grep -v '^\s*$' >"$WORK/expected.txt" || true
  if [ ! -s "$WORK/expected.txt" ]; then
    echo "regenerate: FAIL - strict validation failed and no gaps are registered."
    echo "--- errors ---"; sed -n '/Errors: /,$p' "$STRICT_LOG" | head -30
    exit 1
  fi
  if ! diff -u <(sort "$WORK/expected.txt") <(sort "$WORK/actual.txt") >"$WORK/gapdiff.txt"; then
    echo "regenerate: FAIL - strict validation error set differs from tools/known-spec-gaps.txt."
    echo "New dangling refs or spec drift must be fixed upstream or registered deliberately."
    echo "--- diff (expected vs actual) ---"
    cat "$WORK/gapdiff.txt"
    exit 1
  fi
  echo "regenerate: strict validation fails with EXACTLY the registered known gaps:"
  sed 's/^/    /' "$WORK/actual.txt"
  echo "regenerate: filling placeholders on a TEMP COPY (original spec untouched)"
  python3 "$MOBILE/tools/fill_known_spec_gaps.py" "$SPEC" "$WORK/filled.yaml" \
    <"$WORK/actual.txt"
  GEN_INPUT="$WORK/filled.yaml"
fi

echo "regenerate: generating dart client (openapi-generator $GEN_VERSION, -g dart, strict)"
java -jar "$JAR" generate -g dart -i "$GEN_INPUT" -o "$WORK/out" -c "$CONFIG" \
  >"$WORK/generate.log" 2>&1 || { tail -30 "$WORK/generate.log"; exit 1; }

# Prune generator scaffolds that are not part of the committed artifact.
rm -rf "$WORK/out/test" "$WORK/out/doc" "$WORK/out/git_push.sh" \
       "$WORK/out/.travis.yml" "$WORK/out/.openapi-generator-ignore" \
       "$WORK/out/README.md"

# Fixed analysis options for generated code: the dart template emits analyzer
# *warnings* that are template artifacts; they are severity-mapped so the
# app-wide zero-issue gate stays meaningful. Errors (e.g. dangling refs) can
# NOT be silenced this way and still fail the gate.
cat >"$WORK/out/analysis_options.yaml" <<'EOF'
# GENERATED PACKAGE - managed by tools/regenerate_client.sh; do not hand-edit.
# The dart template emits template-artifact analyzer warnings; severity-mapped
# here so "flutter analyze 0 issue" stays a real gate. Analyzer *errors*
# cannot be silenced this way and will still fail the build.
analyzer:
  errors:
    unnecessary_null_comparison: ignore
EOF

# OpenAPI Generator 7.26 emits whitespace on some blank and wrapped comment
# lines. Keep committed generated sources clean without hand-editing the
# artifact after generation.
python3 - "$WORK/out/lib" <<'PY'
from pathlib import Path
import sys

for path in Path(sys.argv[1]).rglob("*.dart"):
    source = path.read_text()
    normalized = "\n".join(line.rstrip() for line in source.splitlines()).rstrip("\n") + "\n"
    if normalized != source:
        path.write_text(normalized)
PY

# Model toString() values can be passed to application logs. Keep every
# OpenAPI writeOnly field out of that generated diagnostic surface.
python3 "$MOBILE/tools/redact_writeonly.py" "$SPEC" "$WORK/out/lib/model"

rm -rf "$OUT_DIR"
mv "$WORK/out" "$OUT_DIR"

echo "regenerate: pub get (package deps + app lockfile)"
(cd "$OUT_DIR" && dart pub get >/dev/null)
(cd "$MOBILE" && flutter pub get >/dev/null)

echo "regenerate: done -> mobile/nasd_api/ (review the diff before committing)"
