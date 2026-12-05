"""Exercise the packaged engine through the MyGO stdio protocol."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def main():
    engine = Path(sys.argv[1]).resolve(strict=True)
    requests = [
        {"id": 1, "method": "settings"},
        {"id": 2, "method": "snapshot"},
        {"id": 3, "method": "tool", "data": {"action": "restart"}},
        {"id": 4, "method": "tool", "data": {"action": "ping"}},
    ]
    with tempfile.TemporaryDirectory(prefix="flamingo-mygo-ci-") as profile:
        result = subprocess.run(
            [engine, profile],
            input="".join(json.dumps(request) + "\n" for request in requests),
            capture_output=True,
            encoding="utf-8",
            env={**os.environ, "FLAMINGO_RESOURCE_DIR": profile,
                 "FLAMINGO_NATIVE_RESOURCES": str(engine.parent)},
            timeout=75,
        )
    if result.returncode:
        raise SystemExit(f"Engine exited with {result.returncode}\n{result.stderr}")

    replies = [json.loads(line) for line in result.stdout.splitlines()]
    if [reply.get("id") for reply in replies] != [request["id"] for request in requests]:
        raise SystemExit("Unexpected reply IDs from the MyGO engine")
    for request, reply in zip(requests, replies):
        if "data" not in reply:
            raise SystemExit(f"{request['method']} failed: {reply.get('error')}")
    if replies[0]["data"].get("browser_bridge_port") != 17789 or replies[1]["data"].get("tasks") != []:
        raise SystemExit("The isolated engine profile has unexpected settings or tasks")
    print("MyGO settings, task snapshot, aria2 startup and RPC passed")


if __name__ == "__main__":
    main()
