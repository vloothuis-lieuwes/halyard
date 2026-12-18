"""Run the shared client moves locally or compare CI artifacts."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
FIELDS = ("case", "path", "position", "action", "subject", "target", "lane", "detail", "label")


def compare(directory):
    fixture = json.loads((ROOT / "spec/client-moves.json").read_text())
    step = fixture["step"]
    page = fixture["page"]
    expected = []
    for case in fixture["cases"]:
        final = case["answer"].get("frame", {}).get("page", page)
        expected.append([case["name"], page["path"], page["position"], step["action"],
                         step["subject"], step["target"], case["lane"], case["detail"],
                         final["blocks"][0]["label"]])
    if not expected:
        raise SystemExit("Empty fixture")
    for client in ("browser", "tui", "swift"):
        rows = json.loads((directory / f"{client}.json").read_text())
        if len(rows) != len(expected):
            raise SystemExit(f"{client} produced {len(rows)} cases, expected {len(expected)}")
        for actual, want in zip(rows, expected):
            if len(actual) != len(FIELDS):
                raise SystemExit(f"{client} produced an incomplete observation")
            for key, got, value in zip(FIELDS, actual, want):
                if got != value:
                    raise SystemExit(f"{client} {want[0]} {key} expected {value!r}, got {got!r}")
    print(f"Chromium, TUI and Swift agree on {len(expected)} move outcomes")


def run(directory):
    env = dict(os.environ, HALYARD_DIFF_DIR=str(directory))
    for cwd, cmd in [
        ("go/client/tui", ["go", "test", "-count=1", "-run", "^TestDifferentialMoves$", "."]),
        (".", ["swift", "test", "--filter", "differentialMoves"]),
        ("ts/lit", ["npx", "--no-install", "playwright", "test", "differential.spec.ts"]),
    ]:
        subprocess.run(cmd, check=True, env=env, cwd=ROOT / cwd)
    compare(directory)


if __name__ == "__main__":
    if len(sys.argv) == 2:
        compare(Path(sys.argv[1]))
    else:
        with tempfile.TemporaryDirectory() as work:
            run(Path(work))
