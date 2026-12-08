"""Keeps the tests hermetic: no PARSER_* variable from the shell reaches them, unless a test is marked
`real_environment` (the real-statement regression, ADR 0006); and offline, so a test whose code reaches past the
machine fails, even if the code catches the error."""

import ipaddress
import os
import socket
import sys
from collections.abc import Generator

import pytest


@pytest.fixture(autouse=True)
def _no_parser_environment(request: pytest.FixtureRequest, monkeypatch: pytest.MonkeyPatch) -> None:
    if request.node.get_closest_marker("real_environment") is None:
        for name in [name for name in os.environ if name.startswith("PARSER_")]:
            monkeypatch.delenv(name)


# Why, and what to do instead, for every refusal.
STATELESS = (
    "The parser is stateless and makes no network calls: what it parses comes in the request, and what it needs to"
    " parse it is in its image or its settings. Anything that needs the network or keeps state belongs in the"
    " backend. A library that fetches something as it runs, such as a model, gets it when the image is built"
    " instead, as the Dockerfile does for the OCR models."
)


class NetworkCallError(RuntimeError):
    """Not an OSError, so code that handles a failed connection does not take it for one."""


# What tried to reach past the machine since the running test began.
_reached: list[str] = []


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
    _reached.append(f"{event}({host!r})")
    raise NetworkCallError(f"{event} to {host!r}, past this machine. {STATELESS}")


# For the whole run, collection included, so a module that reaches out as it is imported fails too; Python
# keeps an audit hook until the process ends. The hook sees what Python asks of sockets and of name lookups,
# whichever library asks. gRPC's core opens its sockets in C, past it: the tests' channels to the parser on
# 127.0.0.1 are the only gRPC there is.
sys.addaudithook(_refuse_the_network)


@pytest.hookimpl(tryfirst=True)
def pytest_runtest_setup(item: pytest.Item) -> None:
    _reached.clear()


@pytest.hookimpl(wrapper=True)
def pytest_runtest_makereport(
    item: pytest.Item, call: pytest.CallInfo[None]
) -> Generator[None, pytest.TestReport, pytest.TestReport]:
    report = yield
    # A test the refusal already failed stays as it is; one whose code caught it fails here.
    if report.when == "call" and report.passed and _reached:
        report.outcome = "failed"
        report.longrepr = (
            f"the test reached the network, and its code caught the refusal: {', '.join(_reached)}. {STATELESS}"
        )
    return report
