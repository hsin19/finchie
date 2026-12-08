"""The tests run offline (conftest.py), shown on a run of its own with the same conftest."""

import os
import shutil
import subprocess
import sys
import textwrap
from pathlib import Path

REACHING_OUT = """
import contextlib
import socket
import urllib.request


def test_reaches_out_and_catches_the_refusal():
    with contextlib.suppress(Exception):
        urllib.request.urlopen("https://example.com", timeout=1)


def test_reaches_out():
    socket.create_connection(("93.184.215.14", 443), timeout=1)


def test_connects_to_this_machine():
    with socket.socket() as server:
        server.bind(("127.0.0.1", 0))
        server.listen()
        socket.create_connection(server.getsockname(), timeout=1).close()
"""


def test_a_test_that_reaches_past_the_machine_fails_even_when_its_code_catches_the_refusal(tmp_path: Path) -> None:
    shutil.copy(Path(__file__).with_name("conftest.py"), tmp_path)
    (tmp_path / "test_reaching_out.py").write_text(textwrap.dedent(REACHING_OUT))

    run = subprocess.run(
        [sys.executable, "-m", "pytest", "-p", "no:cacheprovider", "-q", "-rfEp", "test_reaching_out.py"],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        timeout=60,
        check=False,
        env={**os.environ, "COLUMNS": "300"},  # the summary's lines whole
    )

    caught = "FAILED test_reaching_out.py::test_reaches_out_and_catches_the_refusal - the test reached the network"
    assert caught in run.stdout, run.stdout
    assert "FAILED test_reaching_out.py::test_reaches_out - conftest.NetworkCallError" in run.stdout, run.stdout
    assert "PASSED test_reaching_out.py::test_connects_to_this_machine" in run.stdout, run.stdout
    assert run.stdout.count("The parser is stateless and makes no network calls") >= 2, run.stdout
    assert "2 failed, 1 passed" in run.stdout, run.stdout
