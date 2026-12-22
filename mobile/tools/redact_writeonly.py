#!/usr/bin/env python3
"""Redact OpenAPI writeOnly fields from generated Dart model toString()."""

from pathlib import Path
import re
import sys


def write_only_fields(spec_path: Path) -> dict[str, set[str]]:
    lines = spec_path.read_text().splitlines()
    result: dict[str, set[str]] = {}
    in_schemas = False
    schema = None
    in_properties = False
    property_name = None

    for line in lines:
        if line == "  schemas:":
            in_schemas = True
            continue
        if not in_schemas:
            continue
        if line.startswith("  ") and not line.startswith("    "):
            break
        schema_match = re.match(r"^    ([A-Za-z][A-Za-z0-9_]*)\s*:\s*$", line)
        if schema_match:
            schema = schema_match.group(1)
            in_properties = False
            property_name = None
            continue
        if schema is None:
            continue
        indent = len(line) - len(line.lstrip(" "))
        if indent == 6 and line.strip() == "properties:":
            in_properties = True
            property_name = None
            continue
        if indent <= 6:
            in_properties = False
            property_name = None
            continue
        if not in_properties:
            continue
        if indent == 8:
            property_match = re.match(r"^        ([A-Za-z][A-Za-z0-9_]*)\s*:", line)
            property_name = property_match.group(1) if property_match else None
            if property_name and re.search(r"\bwriteOnly:\s*true\b", line):
                result.setdefault(schema, set()).add(property_name)
        elif indent >= 10 and property_name and re.search(r"^\s+writeOnly:\s*true\s*$", line):
            result.setdefault(schema, set()).add(property_name)
    return result


def dart_model_name(schema: str) -> str:
    name = re.sub(r"([a-z0-9])([A-Z])", r"\1_\2", schema)
    name = re.sub(r"([A-Z]+)([A-Z][a-z])", r"\1_\2", name)
    return name.lower()


def redact(spec_path: Path, model_dir: Path) -> None:
    for model, fields in write_only_fields(spec_path).items():
        path = model_dir / f"{dart_model_name(model)}.dart"
        if not path.is_file():
            raise SystemExit(f"writeOnly redaction: generated model missing: {path.name}")
        lines = path.read_text().splitlines()
        class_start = next(
            (i for i, line in enumerate(lines) if line == f"class {model} {{"),
            None,
        )
        if class_start is None:
            raise SystemExit(f"writeOnly redaction: generated class missing in {path.name}")
        class_end = next(
            (i for i in range(class_start + 1, len(lines)) if lines[i].startswith("class ")),
            len(lines),
        )
        indexes = [
            i for i in range(class_start, class_end)
            if "String toString() =>" in lines[i]
            and f"'{model}[" in lines[i]
        ]
        if len(indexes) != 1:
            raise SystemExit(f"writeOnly redaction: expected one toString in {path.name}")
        line = lines[indexes[0]]
        for field in sorted(fields):
            pattern = re.compile(rf"(?<![A-Za-z0-9_]){re.escape(field)}=\${re.escape(field)}\b")
            line, count = pattern.subn(f"{field}=<redacted>", line)
            if count != 1:
                raise SystemExit(f"writeOnly redaction: {path.name} does not render {field} exactly once")
        lines[indexes[0]] = line
        path.write_text("\n".join(lines) + "\n")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: redact_writeonly.py openapi.yaml generated-model-directory")
    redact(Path(sys.argv[1]), Path(sys.argv[2]))
