"""Run Halyard's Atlas properties and a replay against disposable Sail instances."""

import argparse
import contextlib
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

GO = Path(__file__).resolve().parents[1] / "go"


def run(*args, **kwargs):
    subprocess.run(args, check=True, **kwargs)


@contextlib.contextmanager
def postgres(root):
    # A private Unix socket, no TCP listener. Never restore into an existing
    # cluster, even if the caller has PGHOST or RELA_DATABASE_URL set.
    store = root / "pg"
    run("initdb", "-D", store, "-U", "demo", "-A", "trust", "-E", "UTF8",
        "--no-locale", stdout=subprocess.DEVNULL)
    run("pg_ctl", "-D", store, "-l", root / "postgres.log", "-o",
        f"-h '' -k {root} -F", "-w", "start")
    try:
        yield
    finally:
        run("pg_ctl", "-D", store, "-m", "fast", "-w", "stop")


@contextlib.contextmanager
def fixture(root, args, name):
    db = f"postgresql://demo@/{name}?host={root}&sslmode=disable"
    env = {"HOME": str(root), "PATH": os.environ["PATH"],
           "RELA_DATABASE_URL": db, "RELA_DEV_USER": args.user}
    run("createdb", "-h", root, "-U", "demo", name, env=env)
    run("pg_restore", "-d", db, "--no-owner", "--no-acl", "--exit-on-error",
        args.dump, env=env)
    project = root / name
    shutil.copytree(args.project, project, ignore=shutil.ignore_patterns(".git", ".rela"))
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    base = f"http://127.0.0.1:{port}/api/halyard"
    with (root / f"{name}.log").open("w+") as log:
        proc = subprocess.Popen([args.sail, "-project", project, "-bind", "127.0.0.1",
                                 "-port", str(port)], env=env, cwd=root,
                                stdout=log, stderr=subprocess.STDOUT)
        try:
            for _ in range(200):
                if proc.poll() is not None:
                    break
                try:
                    with urllib.request.urlopen(base + "/shell", timeout=1):
                        pass
                except (urllib.error.URLError, TimeoutError):
                    time.sleep(0.1)
                    continue
                if proc.poll() is None:
                    yield base
                    return
            log.seek(0)
            raise RuntimeError("Sail did not start\n" + log.read()[-2000:])
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sail", type=Path, required=True)
    parser.add_argument("--project", type=Path, required=True, help="converted, patched demo")
    parser.add_argument("--dump", type=Path, required=True, help="trusted pg_dump -Fc demo")
    parser.add_argument("--user", default="usr_demo_nieuws")
    parser.add_argument("--steps", type=int, default=150)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--check-relations", action="store_true",
                        help="run only the concurrent relation edit regression")
    parser.add_argument("--journey", action="store_true",
                        help="also save full pages and submits to journey.json for tools/portable.py")
    parser.add_argument("--out", type=Path, help="new directory for walk recordings")
    args = parser.parse_args()
    args.sail = args.sail.resolve()
    if not args.check_relations:
        if not args.out:
            parser.error("--out is required for a walk")
        out = args.out.resolve()
        out.mkdir(mode=0o700)
    env = os.environ.copy()
    env.pop("HALYARD_TOKENS", None)
    with tempfile.TemporaryDirectory(prefix="halyard-", dir="/tmp") as work:
        root = Path(work)
        with postgres(root):
            with fixture(root, args, "properties") as base:
                test = "^TestAtlasRelations$" if args.check_relations else "^TestAtlas$"
                run("go", "test", "-count=1", "-run", test, "-v", "./explore",
                    cwd=GO, env=dict(env, HALYARD_DISPOSABLE_ATLAS=base))
            if args.check_relations:
                return
            cli = root / "halyard"
            run("go", "build", "-o", cli, "./cmd/halyard", cwd=GO)
            with fixture(root, args, "walk") as base:
                run(cli, "explore", "-write", "-fresh", "-actors", "2",
                    "-seed", str(args.seed), "-steps", str(args.steps),
                    "-trace", "walk.json", "-coverage", "coverage.json",
                    *(["-journey", "journey.json"] if args.journey else []), base,
                    env=env, cwd=out)
            with fixture(root, args, "replay") as base:
                run(cli, "replay", "-write", "-trace", "replay.json", "walk.json",
                    base, env=env, cwd=out)


if __name__ == "__main__":
    main()
