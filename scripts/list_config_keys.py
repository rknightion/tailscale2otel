"""Print every configuration key, one per line, from the generated config.schema.json.

The docs check in CI compares this list with the tables in docs/configuration.md.
config.schema.json is held to config.Default() by the tests in internal/config.
"""

import json
from pathlib import Path

SCHEMA = Path(__file__).resolve().parent.parent / "config.schema.json"


def keys(prefix, node):
    """Yield the dotted path of every leaf under a schema node."""
    properties = node.get("properties")
    if not properties:
        yield prefix
        return
    for name, child in properties.items():
        yield from keys(f"{prefix}.{name}" if prefix else name, child)


if __name__ == "__main__":
    print("\n".join(keys("", json.loads(SCHEMA.read_text(encoding="utf-8")))))
