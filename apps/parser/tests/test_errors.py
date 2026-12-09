"""Every way a document can fail has its status code (ADR 0005)."""

import grpc

from finchie_parser.errors import ParserError


def every_error(base: type[ParserError] = ParserError) -> list[type[ParserError]]:
    found = []
    for subclass in base.__subclasses__():
        found += [subclass, *every_error(subclass)]
    return found


def test_every_parser_error_has_its_own_status_code_the_one_adr_0005_gives_the_backend() -> None:
    for error in every_error():
        assert "status" in vars(error), f"{error.__name__} says no status code of its own"
    assert {error.__name__: error.status for error in every_error()} == {
        "UnsupportedDocumentError": grpc.StatusCode.UNIMPLEMENTED,
        "InvalidDocumentError": grpc.StatusCode.INVALID_ARGUMENT,
        "PasswordRequiredError": grpc.StatusCode.FAILED_PRECONDITION,
        "ConfigurationError": grpc.StatusCode.FAILED_PRECONDITION,
        "LayoutError": grpc.StatusCode.INTERNAL,
        "AbandonedError": grpc.StatusCode.CANCELLED,
    }
