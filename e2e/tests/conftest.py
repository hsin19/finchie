"""Starts the stack once for the run and removes it after, unless E2E_KEEP is set; a failure's report carries the
stack's logs."""

import os
from collections.abc import Generator, Iterator

import pytest
from stack import Api, Stack

_STACK = pytest.StashKey[Stack]()


@pytest.fixture(scope="session")
def api(request: pytest.FixtureRequest) -> Iterator[Api]:
    stack = request.config.stash[_STACK] = Stack()
    # A stack that fails to come up stays, for its logs; the next run removes it first.
    stack.up()
    yield Api(stack.url())
    if not os.environ.get("E2E_KEEP"):
        stack.down()


@pytest.hookimpl(wrapper=True)
def pytest_runtest_makereport(
    item: pytest.Item, call: pytest.CallInfo[None]
) -> Generator[None, pytest.TestReport, pytest.TestReport]:
    report = yield
    if report.failed and (stack := item.config.stash.get(_STACK, None)) is not None:
        report.sections.append(("stack logs", stack.logs()))
    return report
