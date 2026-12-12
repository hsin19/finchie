"""The stack under test (compose.yaml), and the backend's API as the tests drive it."""

import json
import os
import shutil
import subprocess
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path
from typing import Any

# The repository's stack, as local development starts it, with the tests' changes on top.
COMPOSE_FILES = [Path(__file__).parents[2] / "compose.yaml", Path(__file__).parents[1] / "compose.yaml"]
# Both, to test images built elsewhere, such as a release's; neither, to build them from this tree.
IMAGES = ("E2E_PARSER_IMAGE", "E2E_BACKEND_IMAGE")


def _compose_command() -> list[str]:
    # The Docker CLI's plugin, or the standalone binary, as Homebrew installs it.
    for command in (["docker", "compose"], ["docker-compose"]):
        if shutil.which(command[0]) and subprocess.run([*command, "version"], capture_output=True).returncode == 0:
            return command
    raise RuntimeError("neither `docker compose` nor `docker-compose` runs: the tests start their stack with Compose")


class Stack:
    def __init__(self) -> None:
        self._compose = [*_compose_command(), *(arg for path in COMPOSE_FILES for arg in ("--file", str(path)))]

    def up(self) -> None:
        given = [name for name in IMAGES if os.environ.get(name)]
        if given and len(given) < len(IMAGES):
            missing = next(name for name in IMAGES if name not in given)
            raise RuntimeError(f"{given[0]} is set and {missing} is not: set both, or neither to build from this tree")
        images = ["--no-build", "--pull", "missing"] if given else ["--build"]
        self.down()  # whatever a run before left
        self._run("up", "--detach", "--wait", "--wait-timeout", "300", *images)

    def url(self) -> str:
        return "http://" + self._run("port", "backend", "8080", capture=True).strip()

    def logs(self) -> str:
        return self._run("logs", "--no-color", "--tail", "100", capture=True, check=False)

    def down(self) -> None:
        self._run("down", "--volumes", "--remove-orphans")

    def _run(self, *args: str, capture: bool = False, check: bool = True) -> str:
        done = subprocess.run([*self._compose, *args], capture_output=capture, text=True, check=check)
        return done.stdout or ""


class Api:
    """The backend's API over plain HTTP, past any proxy the environment sets."""

    def __init__(self, url: str) -> None:
        self.url = url
        self._opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def get(self, path: str) -> Any:
        return self._send(urllib.request.Request(self.url + path))

    def upload(self, filename: str, data: bytes) -> Any:
        """POST /api/documents, as the mailbox does: the e-mail as a multipart file."""
        boundary = uuid.uuid4().hex
        body = b"".join(
            [
                f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{filename}"\r\n'.encode(),
                b"Content-Type: message/rfc822\r\n\r\n",
                data,
                f"\r\n--{boundary}--\r\n".encode(),
            ]
        )
        headers = {"Content-Type": f"multipart/form-data; boundary={boundary}"}
        return self._send(urllib.request.Request(self.url + "/api/documents", body, headers, method="POST"))

    def parsed(self, document_id: int, timeout: float = 120) -> Any:
        """The document once parsing is done with it, whatever that came to."""
        deadline = time.monotonic() + timeout
        while (document := self.get(f"/api/documents/{document_id}"))["status"] == "pending":
            if time.monotonic() > deadline:
                raise TimeoutError(f"document {document_id} still pending after {timeout:.0f} s")
            time.sleep(0.5)
        return document

    def _send(self, request: urllib.request.Request) -> Any:
        try:
            with self._opener.open(request, timeout=30) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            raise AssertionError(f"{request.method} {request.full_url}: {error.code} {error.read().decode()}") from None
