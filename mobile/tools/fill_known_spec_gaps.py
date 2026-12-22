#!/usr/bin/env python3
"""Fill known spec gaps in a TEMP COPY of docs/api/openapi.yaml (naslo-awk).

docs/api/openapi.yaml is the single source of truth and is never modified by
the mobile pipeline. When the strict validation of the original fails with
EXACTLY the errors registered in tools/known-spec-gaps.txt, this script
inserts minimal placeholder schemas into a temp copy so openapi-generator can
produce compilable code. The placeholders are strict empty objects: calling
such an endpoint sends {} and gets a typed server refusal — no invented shape,
no silent compatibility.

REPAIRS (naslo-0t4.5.9): byte-exact line rewrites for spec syntax artifacts
(e.g. a bare comma inside a YAML flow scalar splitting a description into a
phantom mapping key). The original must match byte-for-byte or the script
fails loudly — a stale registration never silently passes. The list is
currently EMPTY: the one registered repair (the /apps/{uid}/upgrade If-Match
description bare comma) was fixed at the source and the registration pruned
deliberately (naslo-0t4.5.9 close, 2026-10-07). The mechanism stays for any
future syntax artifact — but the standing rule is to fix such scalars at the
source (quote them) rather than accumulate repairs.

PLACEHOLDERS: currently EMPTY. The one registered placeholder
(PhotosSearchRequest, the dangling $ref on POST /api/photos/search) was fixed
at the source — the schema is now defined in the spec per the serveSearch wire
shape — and the registration pruned deliberately (2026-10-07, see
tools/known-spec-gaps.txt). The mechanism stays for any future dangling ref,
but the standing rule is to fix the spec at the source rather than accumulate
placeholders.

If the upstream spec is fixed, the strict validation passes and callers skip
this script entirely.
"""

from __future__ import annotations

import re
import sys

# Strict-validation error lines for a dangling internal ref (the only shapes
# we know how to fill; anything else must fail loudly, never silently).
# Line 1 states the dangling ref; line 2 is the per-location derivative of the
# SAME ref - accepted only for a name already reported by line 1.
_MISSING_REF = re.compile(
    r"^Could not find /components/schemas/(?P<name>\S+) in contents of "
    r"#/components/schemas/(?P=name)$"
)
_MISSING_ATTR = re.compile(
    r"^attribute .*#/components/schemas/(?P<name>\S+) is missing$"
)

# Strict-validation error lines covered by a REPAIR below (naslo-0t4.5.9).
# The unexpected-attribute shape: a phantom key the YAML flow parser carved
# out of a bare scalar; the repair reassembles the intended scalar.
_REPAIRED_ATTR = re.compile(r"^attribute .* is unexpected$")


def missing_schema_names(error_lines: list[str]) -> list[str]:
    # Two passes: attribute-derivative lines are only valid for a name that
    # some "Could not find" line reported, regardless of line order.
    names: list[str] = []
    for line in error_lines:
        line = line.strip()
        m = _MISSING_REF.match(line)
        if m is not None and m.group("name") not in names:
            names.append(m.group("name"))
    for line in error_lines:
        line = line.strip()
        if _MISSING_REF.match(line) is not None:
            continue
        if _REPAIRED_ATTR.match(line) is not None:
            # A syntax artifact, not a dangling ref: the repair leg (below)
            # owns it; its byte-exact original-line check is the loud failure
            # for a stale registration.
            continue
        a = _MISSING_ATTR.match(line)
        if a is not None and a.group("name") in names:
            continue
        raise SystemExit(
            "fill_known_spec_gaps: unrecognized strict-validation error "
            f"line: {line!r}; do not guess - fix the spec or extend the "
            "filler deliberately."
        )
    return names


# Placeholder schemas, keyed by the missing schema name. Position: right
# after the "  schemas:" anchor line (canonical style: 4-space keys under
# components.schemas). Deterministic insertion -> stable regenerated diffs.
#
# Currently EMPTY: the one registered placeholder (PhotosSearchRequest) was
# fixed at the source (schema defined per the serveSearch wire shape) and
# pruned deliberately (2026-10-07). Register a placeholder ONLY when the spec
# genuinely cannot be edited from this ticket; fix dangling refs at the
# source first.
PLACEHOLDERS: dict[str, str] = {}

# Byte-exact line repairs applied to the TEMP COPY only (naslo-0t4.5.9).
# Each entry: (original line, repaired line). The original must appear
# EXACTLY ONCE in the spec or the script fails loudly - a registered repair
# whose original vanished means the upstream spec moved; prune the
# registration deliberately, never ride a stale match.
#
# Currently EMPTY: the one registered repair (the /apps/{uid}/upgrade
# If-Match description bare comma) was fixed at the source (quoted) and the
# registration pruned deliberately (naslo-0t4.5.9 close, 2026-10-07). Fix
# future syntax artifacts at the source first; only register a repair when
# the spec genuinely cannot be edited from this ticket.
REPAIRS: list[tuple[str, str]] = []


def apply_repairs(spec_text: str) -> str:
    for original, repaired in REPAIRS:
        count = spec_text.count(original)
        if count != 1:
            raise SystemExit(
                "fill_known_spec_gaps: registered repair original line "
                f"found {count} times (want exactly 1); the spec moved - "
                "prune or update the registration deliberately. "
                f"Line: {original!r}"
            )
        spec_text = spec_text.replace(original, repaired)
    return spec_text


def fill(spec_text: str, missing: list[str]) -> str:
    unknown = [name for name in missing if name not in PLACEHOLDERS]
    if unknown:
        raise SystemExit(
            f"fill_known_spec_gaps: no placeholder registered for {unknown}; "
            "extend PLACEHOLDERS (and known-spec-gaps.txt) deliberately."
        )
    spec_text = apply_repairs(spec_text)
    anchor = "  schemas:\n"
    idx = spec_text.find(anchor)
    if idx < 0:
        raise SystemExit("fill_known_spec_gaps: '  schemas:' anchor not found")
    at = idx + len(anchor)
    blocks = "".join(PLACEHOLDERS[name] for name in sorted(missing))
    return spec_text[:at] + blocks + spec_text[at:]


def main() -> None:
    src, dst = sys.argv[1], sys.argv[2]
    error_lines = [line.strip() for line in sys.stdin if line.strip()]
    if not error_lines:
        raise SystemExit("fill_known_spec_gaps: no validation error lines on stdin")
    missing = missing_schema_names(error_lines)
    with open(src, encoding="utf-8") as f:
        text = f.read()
    for name in missing:
        needle = f"    {name}:\n"
        if needle in text:
            raise SystemExit(
                f"fill_known_spec_gaps: {name} already defined in spec; "
                "known-spec-gaps.txt is stale, prune it."
            )
    with open(dst, "w", encoding="utf-8") as f:
        f.write(fill(text, missing))
    print(f"fill_known_spec_gaps: filled {sorted(missing)} -> {dst}")


if __name__ == "__main__":
    main()
