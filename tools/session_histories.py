"""Generate identical client histories from a seed, independently of Python version."""

import copy
import hashlib
import json
from pathlib import Path
import sys


def generate(seed):
    fixture = json.loads((Path(__file__).resolve().parents[1] / "spec/session-journeys.json").read_text())
    for case in range(32):
        data = hashlib.sha256(f"{seed}/{case}".encode()).digest()
        count = 1 + data[0] % 8
        answer = data[1] % (count + 1)
        position, value, pending = "p1", "high", True
        journey = []

        def observe(event, **extra):
            journey.append(dict(event=event, position=position, confirmed=value,
                                shown=fixture["value"] if pending else value,
                                pending=int(pending), problems=[] if pending else ["stale"], **extra))

        observe("submit")
        for i in range(count + 1):
            if i == answer:
                pending = False
                observe("answer")
            if i < count:
                frame = copy.deepcopy(fixture["stream"])
                frame["base"] = position
                position = frame["position"] = f"p{i+2}"
                block = frame["patch"]["blocks"][0]
                block["v"]["priority"] = f"v{i+2}"
                value = ["high", "medium", "urgent", "🚀", "é"][data[i+2] % 5]
                block["props"]["fields"][0]["value"] = value
                observe("stream", frame=frame)
        fixture["journeys"].append(journey)
    return fixture


if __name__ == "__main__":
    json.dump(generate(sys.argv[1]), sys.stdout)
