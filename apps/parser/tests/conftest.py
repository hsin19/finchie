"""Keeps the tests hermetic: no PARSER_* variable from the shell reaches them, unless a test is marked
`real_environment` (the real-statement regression, ADR 0006); offline, so a test whose code reaches past the
machine fails, even if the code catches the error; and the parser stateless, so parser code that writes a file
outside the temporary directory or opens a database fails the same way."""

import ipaddress
import os
import re
import socket
import sys
import tempfile
from collections.abc import Generator
from types import FrameType

import pytest

import finchie_parser


@pytest.fixture(autouse=True)
def _no_parser_environment(request: pytest.FixtureRequest, monkeypatch: pytest.MonkeyPatch) -> None:
    if request.node.get_closest_marker("real_environment") is None:
        for name in [name for name in os.environ if name.startswith("PARSER_")]:
            monkeypatch.delenv(name)


# Why, and what to do instead, for every refusal.
STATELESS = (
    "The parser is stateless and makes no network calls: what it parses comes in the request, and what it needs to"
    " parse it is in its image or its settings. It opens no database and writes no file outside the temporary"
    " directory. Anything that needs the network or keeps state belongs in the backend. A library that fetches"
    " something as it runs, such as a model, gets it when the image is built instead, as the Dockerfile does for"
    " the OCR models."
)


class NetworkCallError(RuntimeError):
    """Not an OSError, so code that handles a failed connection does not take it for one."""


class StateError(RuntimeError):
    """Not an OSError, so code that handles a failed write does not take it for one."""


# What was refused since the last report, each with why.
_refused: list[str] = []


def _is_local(host: object) -> bool:
    if isinstance(host, bytes):
        host = host.decode(errors="replace")
    if not isinstance(host, str):
        return host is None  # getaddrinfo(None, port): the addresses to listen on
    name = host.split("%", 1)[0].rstrip(".").lower()
    if name in ("", "localhost") or name.endswith(".localhost"):
        return True
    try:
        return ipaddress.ip_address(name).is_loopback
    except ValueError:
        return False


def _refuse_the_network(event: str, args: tuple[object, ...]) -> None:
    # Called for every audited event of the process, so anything else returns at once.
    if not event.startswith("socket."):
        return
    match event:
        case "socket.connect" | "socket.sendto" | "socket.sendmsg":
            if getattr(args[0], "family", None) == socket.AF_UNIX:
                return
            address = args[1]
            host = address[0] if isinstance(address, tuple) else address
        case "socket.getaddrinfo" | "socket.gethostbyname" | "socket.gethostbyaddr":
            host = args[0]
        case "socket.getnameinfo":
            address = args[0]
            host = address[0] if isinstance(address, tuple) else address
        case _:
            return
    if _is_local(host):
        return
    _refused.append(f"the test reached the network: {event}({host!r})")
    raise NetworkCallError(f"{event} to {host!r}, past this machine. {STATELESS}")


# As imported and as resolved: a frame's file name is the path the module was imported by, through any link.
_SOURCES = tuple(
    {os.path.dirname(resolve(finchie_parser.__file__)) + os.sep for resolve in (os.path.abspath, os.path.realpath)}
)
_TEMP = os.path.realpath(tempfile.gettempdir()) + os.sep
_WRITING = os.O_WRONLY | os.O_RDWR | os.O_APPEND | os.O_CREAT
_BYTECODE = re.compile(r"\.pyc(\.\d+)?$")


def _from_the_parser() -> bool:
    frame: FrameType | None = sys._getframe(1).f_back
    while frame is not None:
        if frame.f_code.co_filename.startswith(_SOURCES):
            return True
        frame = frame.f_back
    return False


def _refuse_state(event: str, args: tuple[object, ...]) -> None:
    # Called for every audited event of the process, like the network's: anything else returns at once.
    if event == "open":
        path, _, flags = args
        if not isinstance(path, str | bytes | os.PathLike) or not isinstance(flags, int) or not flags & _WRITING:
            return
        name = os.fsdecode(path)
        # Python's own bytecode cache, written as the parser's modules are imported: to a temporary name
        # (`.pyc.<number>`) first in a fresh checkout, then renamed.
        if _BYTECODE.search(name) or os.path.realpath(name).startswith(_TEMP) or not _from_the_parser():
            return
        _refused.append(f"the parser wrote {name}")
        raise StateError(f"the parser wrote {name}, outside the temporary directory. {STATELESS}")
    if event == "sqlite3.connect" and _from_the_parser():
        _refused.append(f"the parser opened a database: {args[0]!r}")
        raise StateError(f"the parser opened a database: {args[0]!r}. {STATELESS}")


# For the whole run, collection included, so a module that reaches out as it is imported fails too; Python
# keeps an audit hook until the process ends. The hook sees what Python asks of sockets and of name lookups,
# whichever library asks. gRPC's core opens its sockets in C, past it: the tests' channels to the parser on
# 127.0.0.1 are the only gRPC there is.
sys.addaudithook(_refuse_the_network)
sys.addaudithook(_refuse_state)


def _answer_for_the_refused(report: pytest.CollectReport | pytest.TestReport) -> None:
    # A report the refusal already failed stays as it is; one whose code caught it fails here.
    if report.passed and _refused:
        report.outcome = "failed"
        report.longrepr = f"{'; '.join(_refused)}, and its code caught the refusal. {STATELESS}"
    _refused.clear()


# Every report answers for what was refused since the one before it: a module's collection for its import, a
# test's setup and teardown for its fixtures', its call for its own.
@pytest.hookimpl(wrapper=True)
def pytest_make_collect_report(
    collector: pytest.Collector,
) -> Generator[None, pytest.CollectReport, pytest.CollectReport]:
    report = yield
    _answer_for_the_refused(report)
    return report


@pytest.hookimpl(wrapper=True)
def pytest_runtest_makereport(
    item: pytest.Item, call: pytest.CallInfo[None]
) -> Generator[None, pytest.TestReport, pytest.TestReport]:
    report = yield
    _answer_for_the_refused(report)
    return report
