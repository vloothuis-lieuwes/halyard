"""Compare native clients with the Go transcript, or generate a demo journey."""
import argparse
import os
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def run(cwd, env, *args):
    subprocess.run(args, cwd=ROOT / cwd, env=env, check=True)


def compare(path, demo=None):
    env = os.environ.copy()
    for key in ("HALYARD_JOURNEY", "HALYARD_APP_JOURNEY", "HALYARD_TOKENS"):
        env.pop(key, None)
    env["HALYARD_APP_JOURNEY"] = str(path.resolve(strict=True))
    if demo:
        env["HALYARD_JOURNEY"] = str(demo.resolve(strict=True))
    run("go/client/tui", env, "go", "test", "-count=1", "-run", "^TestPortable", ".")
    run("go/client/tui", env, "go", "test", "-count=1", "../../../tools/portable_test.go")
    run("ts", env, "npx", "--no-install", "vitest", "run", "test/journey.test.ts")
    run("elixir", env, "mix", "test", "test/journey_test.exs")
    run(".", env, "swift", "test", "--filter", "portable")
    if demo:
        run("ts", env, "npm", "run", "build")
        run("ts/lit", env, "npm", "run", "example:build")
        run("ts/lit", env, "npx", "--no-install", "playwright", "test", "portable.spec.ts")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group()
    source.add_argument("--journey", type=Path, help="app transcript from halyard explore or replay")
    source.add_argument("--seed", type=int, help="generate demo forms (default 42)")
    args = parser.parse_args()
    if args.journey:
        compare(args.journey)
        return
    with tempfile.TemporaryDirectory() as work:
        path = Path(work) / "journey.json"
        walk = Path(work) / "walk.json"
        seed = 42 if args.seed is None else args.seed
        env = dict(os.environ, HALYARD_JOURNEY_SEED=str(seed), HALYARD_JOURNEY_OUT=str(path),
                   HALYARD_WALK_OUT=str(walk))
        run("go", env, "go", "test", "-count=1", "-run", "^TestPortable(Journey|Walk)$", "./cmd/halyard-demo")
        compare(walk, path)


if __name__ == "__main__":
    main()
