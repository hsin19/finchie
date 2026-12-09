"""The tests run offline (conftest.py), shown on a run of its own with the same conftest."""

import os
import shutil
import subprocess
import sys
import textwrap
from pathlib import Path

import finchie_parser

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


KEEPING_STATE = """
import contextlib
from pathlib import Path

import finchie_parser

BESIDE_ITS_CODE = str(Path(finchie_parser.__file__).with_name("state.txt"))


def as_the_parser(source):
    # Compiled under a file name in the parser's package, so it runs as the parser's own code.
    exec(compile(source, str(Path(finchie_parser.__file__).with_name("probe.py")), "exec"), {"contextlib": contextlib})


def test_writes_beside_its_code():
    as_the_parser(f"open({BESIDE_ITS_CODE!r}, 'w')")


def test_writes_and_catches_the_refusal():
    as_the_parser(f"with contextlib.suppress(Exception):\\n    open({BESIDE_ITS_CODE!r}, 'a')")


def test_opens_a_database():
    as_the_parser("import sqlite3\\nsqlite3.connect(':memory:')")


def test_writes_in_the_temporary_directory(tmp_path):
    as_the_parser(f"open({str(tmp_path / 'scratch')!r}, 'w').close()")


def test_writes_its_bytecode_cache():
    # As importing does in a fresh checkout: a temporary name first, renamed when written.
    cache = Path(finchie_parser.__file__).parent / "__pycache__" / "probe.cpython-314.pyc.4490205424"
    try:
        as_the_parser(f"open({str(cache)!r}, 'wb').close()")
    finally:
        cache.unlink(missing_ok=True)
"""


def test_parser_code_that_keeps_state_fails_even_when_it_catches_the_refusal(tmp_path: Path) -> None:
    shutil.copy(Path(__file__).with_name("conftest.py"), tmp_path)
    (tmp_path / "test_keeping_state.py").write_text(textwrap.dedent(KEEPING_STATE))

    run = subprocess.run(
        [sys.executable, "-m", "pytest", "-p", "no:cacheprovider", "-q", "-rfEp", "test_keeping_state.py"],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        timeout=60,
        check=False,
        env={**os.environ, "COLUMNS": "300"},  # the summary's lines whole
    )

    assert "FAILED test_keeping_state.py::test_writes_beside_its_code - conftest.StateError" in run.stdout, run.stdout
    caught = "FAILED test_keeping_state.py::test_writes_and_catches_the_refusal - the parser wrote"
    assert caught in run.stdout, run.stdout
    assert "FAILED test_keeping_state.py::test_opens_a_database - conftest.StateError" in run.stdout, run.stdout
    assert "PASSED test_keeping_state.py::test_writes_in_the_temporary_directory" in run.stdout, run.stdout
    assert "PASSED test_keeping_state.py::test_writes_its_bytecode_cache" in run.stdout, run.stdout
    assert run.stdout.count("It opens no database and writes no file outside the temporary directory") >= 3
    assert "3 failed, 2 passed" in run.stdout, run.stdout
    assert not Path(finchie_parser.__file__).with_name("state.txt").exists()
