"""Run the shared session cases and render a Markdown capability matrix."""

from pathlib import Path
import os
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
# Each row names the test that checks the shared fixture in each client.
CASES = [
    ("Stream and refusal order", "TestSharedSessionJourneys",
     "sharedSessionJourneys", "replays shared session journeys"),
    ("Concurrent bulk edit", "TestBulkSubmitUsesTheQueue",
     "sendsABulkSubmitWithoutOptimism", "keeps bulk read tokens after a stream frame"),
    ("Dependent refusal", "TestRefusalDropsLaterSubmitsOnTheSameSubject",
     "queuedSubmitsGoOneAtATimeAndARefusalDropsTheRest",
     "drops the queued submits on a refused subject and sends the others"),
    ("Lost response", "TestQueueTimeoutBoundsTheWait", "aTimeoutDropsTheQueueAndIsNotResent",
     "drops every queued submit after an unknown result and does not resend"),
    ("Short streams", "TestShortStreams", "shortStreamsKeepBackingOff",
     "backs off across repeated short successful connections"),
]


def run(directory, command):
    result = subprocess.run(command, cwd=ROOT / directory, text=True,
                            env={**os.environ, "NO_COLOR": "1"},
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if result.returncode:
        sys.exit(result.stdout)
    return result.stdout.splitlines()


def main():
    go = run("go", ["go", "test", "-count=1", "-v", "./client/session"])
    swift = run(".", ["swift", "test", "--filter", "|".join(row[2] for row in CASES)])
    ts = run("ts", ["npm", "test", "--", "test/session.test.ts", "--reporter=verbose"])
    print("| Session behavior | Go | Swift | TypeScript |")
    print("| --- | --- | --- | --- |")
    for label, g, s, t in CASES:
        evidence = [
            any(line.startswith(f"--- PASS: {g} (") for line in go),
            any(f"Test {s}() passed" in line for line in swift),
            any(t in line and "✓" in line for line in ts),
        ]
        if not all(evidence):
            sys.exit(f"Missing passing result for {label} (Go, Swift, TypeScript): {evidence}")
        print(f"| {label} | Pass | Pass | Pass |")


if __name__ == "__main__":
    main()
