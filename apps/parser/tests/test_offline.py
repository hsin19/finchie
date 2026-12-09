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

import pytest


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


@pytest.fixture
def reaching_out_as_it_is_set_up():
    with contextlib.suppress(Exception):
        socket.getaddrinfo("example.com", 443)


@pytest.fixture
def reaching_out_as_it_is_torn_down():
    yield
    with contextlib.suppress(Exception):
        socket.getaddrinfo("example.com", 443)


def test_uses_a_fixture_that_reaches_out_as_it_is_set_up(reaching_out_as_it_is_set_up):
    pass


def test_uses_a_fixture_that_reaches_out_as_it_is_torn_down(reaching_out_as_it_is_torn_down):
    pass
"""


def run_with_the_conftest(tmp_path: Path, name: str, source: str) -> str:
    """The summary of pytest running `source` as the module `name`, beside this conftest."""
    shutil.copy(Path(__file__).with_name("conftest.py"), tmp_path)
    (tmp_path / name).write_text(textwrap.dedent(source))
    run = subprocess.run(
        [sys.executable, "-m", "pytest", "-p", "no:cacheprovider", "-q", "-rfEp", name],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        timeout=60,
        check=False,
        env={**os.environ, "COLUMNS": "300"},  # the summary's lines whole
    )
    return run.stdout


def test_a_test_that_reaches_past_the_machine_fails_even_when_its_code_catches_the_refusal(tmp_path: Path) -> None:
    out = run_with_the_conftest(tmp_path, "test_reaching_out.py", REACHING_OUT)

    caught = "FAILED test_reaching_out.py::test_reaches_out_and_catches_the_refusal - the test reached the network"
    assert caught in out, out
    assert "FAILED test_reaching_out.py::test_reaches_out - conftest.NetworkCallError" in out, out
    assert "PASSED test_reaching_out.py::test_connects_to_this_machine" in out, out
    set_up = "ERROR test_reaching_out.py::test_uses_a_fixture_that_reaches_out_as_it_is_set_up - the test reached"
    assert set_up in out, out
    torn_down = "ERROR test_reaching_out.py::test_uses_a_fixture_that_reaches_out_as_it_is_torn_down - the test reached"
    assert torn_down in out, out
    assert out.count("The parser is stateless and makes no network calls") >= 4, out
    assert "2 failed, 2 passed, 2 errors" in out, out


REACHING_OUT_AS_IT_IS_IMPORTED = """
import contextlib
import socket

with contextlib.suppress(Exception):
    socket.getaddrinfo("example.com", 443)


def test_passes():
    pass
"""


def test_a_test_module_that_reaches_past_the_machine_as_it_is_imported_fails(tmp_path: Path) -> None:
    out = run_with_the_conftest(tmp_path, "test_reaching_out_as_imported.py", REACHING_OUT_AS_IT_IS_IMPORTED)

    assert "ERROR test_reaching_out_as_imported.py - the test reached the network" in out, out
    assert "The parser is stateless and makes no network calls" in out, out
    assert "1 error" in out, out
    assert "passed" not in out, out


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
    out = run_with_the_conftest(tmp_path, "test_keeping_state.py", KEEPING_STATE)

    assert "FAILED test_keeping_state.py::test_writes_beside_its_code - conftest.StateError" in out, out
    caught = "FAILED test_keeping_state.py::test_writes_and_catches_the_refusal - the parser wrote"
    assert caught in out, out
    assert "FAILED test_keeping_state.py::test_opens_a_database - conftest.StateError" in out, out
    assert "PASSED test_keeping_state.py::test_writes_in_the_temporary_directory" in out, out
    assert "PASSED test_keeping_state.py::test_writes_its_bytecode_cache" in out, out
    assert out.count("It opens no database and writes no file outside the temporary directory") >= 3
    assert "3 failed, 2 passed" in out, out
    assert not Path(finchie_parser.__file__).with_name("state.txt").exists()
