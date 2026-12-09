"""The gRPC service: status codes, wiring, capacity, and telemetry. Conversion is in test_convert.py."""

import logging
import threading
from collections.abc import Iterator
from contextlib import contextmanager
from datetime import UTC, datetime

import grpc
import pytest
from fakes import FakeParser
from grpc_health.v1 import health_pb2, health_pb2_grpc
from opentelemetry import trace
from opentelemetry.instrumentation.logging.handler import LoggingHandler
from opentelemetry.sdk._logs import LoggerProvider
from opentelemetry.sdk._logs.export import InMemoryLogRecordExporter, SimpleLogRecordProcessor
from opentelemetry.sdk.trace import ReadableSpan, TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter
from opentelemetry.trace import SpanKind, StatusCode
from pdfs import PNG, blank_pdf, email_with, statement_email, text_pdf
from pydantic import SecretStr

from finchie.parser.v2 import parser_pb2 as pb
from finchie.parser.v2 import parser_pb2_grpc
from finchie_parser import server as server_module
from finchie_parser import telemetry
from finchie_parser.errors import UnsupportedDocumentError
from finchie_parser.model import ParseResult
from finchie_parser.settings import Settings

# What the backend's otelgrpc client sends: the trace and the span of its call to the parser.
TRACE_ID = "4bf92f3577b34da6a3ce929d0e0e4736"
CALLER_SPAN_ID = "00f067aa0ba902b7"
TRACEPARENT = (("traceparent", f"00-{TRACE_ID}-{CALLER_SPAN_ID}-01"),)
# The instrumentation names a call's span after its full method.
PARSE_DOCUMENT = f"/{server_module.SERVICE_NAME}/ParseDocument"


@contextmanager
def serving(settings: Settings | None = None) -> Iterator[grpc.Channel]:
    """A channel to a server of FakeParser."""
    settings = settings or Settings(ocr=False, workers=2)
    server, port = server_module.build_server(settings, None, "127.0.0.1:0", parsers=[FakeParser()])
    server.start()
    try:
        with grpc.insecure_channel(f"127.0.0.1:{port}") as channel:
            yield channel
    finally:
        server.stop(grace=None)


@pytest.fixture
def channel() -> Iterator[grpc.Channel]:
    with serving() as channel:
        yield channel


@pytest.fixture(scope="module")
def exporter() -> InMemorySpanExporter:
    # The global provider can be set once per process; the parser's tracers are proxies that follow it.
    exporter = InMemorySpanExporter()
    provider = TracerProvider()
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    trace.set_tracer_provider(provider)
    return exporter


@pytest.fixture
def spans(exporter: InMemorySpanExporter) -> Iterator[InMemorySpanExporter]:
    exporter.clear()
    yield exporter
    exporter.clear()


def stub(channel: grpc.Channel) -> parser_pb2_grpc.ParserServiceStub:
    return parser_pb2_grpc.ParserServiceStub(channel)


def parse(channel: grpc.Channel, content: bytes) -> pb.ParseDocumentResponse:
    request = pb.ParseDocumentRequest(document_id="d1", content=content)
    # SimpleSpanProcessor exports a span as it ends, which is before the server answers.
    response: pb.ParseDocumentResponse = stub(channel).ParseDocument(request, metadata=TRACEPARENT, timeout=10)
    return response


def status_of(channel: grpc.Channel, content: bytes) -> grpc.StatusCode:
    with pytest.raises(grpc.RpcError) as error:
        parse(channel, content)
    code: grpc.StatusCode = error.value.code()
    return code


def by_name(spans: InMemorySpanExporter) -> dict[str, ReadableSpan]:
    return {span.name: span for span in spans.get_finished_spans()}


def test_anything_but_an_email_is_invalid_argument(channel: grpc.Channel) -> None:
    for content in (b"", PNG, blank_pdf()):
        assert status_of(channel, content) is grpc.StatusCode.INVALID_ARGUMENT


def test_an_email_no_parser_claims_is_unimplemented(channel: grpc.Channel) -> None:
    assert status_of(channel, email_with(sender="statements@elsewhere.example")) is grpc.StatusCode.UNIMPLEMENTED


def test_a_document_at_the_backend_upload_limit_reaches_the_parser_instead_of_exhausting_grpc(
    channel: grpc.Channel,
) -> None:
    # BACKEND_MAX_UPLOAD_MB is 32: the file alone fills it, and the request carries more fields. That the
    # parser refuses it as not an e-mail shows gRPC let it through (not RESOURCE_EXHAUSTED).
    content = PNG + bytes(32 * 1024 * 1024 - len(PNG))
    assert status_of(channel, content) is grpc.StatusCode.INVALID_ARGUMENT


def test_a_statement_is_parsed_by_the_parser_that_claims_it(channel: grpc.Channel) -> None:
    content = email_with(("FAKE_1.pdf", "application/pdf", text_pdf("FAKE BANK statement", user_password="secret")))
    response = parse(channel, content)
    assert (response.parser, response.parser_version, list(response.warnings)) == ("fake.statement", "7", ["a warning"])
    assert response.HasField("statement")


def test_a_chosen_password_for_an_unknown_institution_stops_the_server_from_starting() -> None:
    settings = Settings(pdf_passwords={"other": "abc"})
    with pytest.raises(ValueError, match="PARSER_PDF_PASSWORDS__OTHER"):
        server_module.build_server(settings, None, "127.0.0.1:0", parsers=[FakeParser()])


def test_only_the_v2_contract_is_served(channel: grpc.Channel) -> None:
    assert server_module.SERVICE_NAME == "finchie.parser.v2.ParserService"
    retired = channel.unary_unary("/finchie.parser.v1.ParserService/DescribeParsers")
    with pytest.raises(grpc.RpcError) as error:
        retired(b"", timeout=5)
    assert error.value.code() is grpc.StatusCode.UNIMPLEMENTED


def test_health_reports_serving(channel: grpc.Channel) -> None:
    health = health_pb2_grpc.HealthStub(channel)
    response = health.Check(health_pb2.HealthCheckRequest(service=server_module.SERVICE_NAME), timeout=5)
    assert response.status == health_pb2.HealthCheckResponse.SERVING


def test_health_and_previews_answer_while_the_backend_parses_two_documents(monkeypatch: pytest.MonkeyPatch) -> None:
    # BACKEND_PARSE_CONCURRENCY is 2; the container healthcheck gives up after 3 seconds.
    started, release = threading.Semaphore(0), threading.Event()

    def slow_parse(*_: object, **__: object) -> ParseResult:
        started.release()
        release.wait(10)
        raise UnsupportedDocumentError("released")

    monkeypatch.setattr(server_module, "parse_document", slow_parse)
    with serving(Settings(ocr=False)) as channel:
        try:
            request = pb.ParseDocumentRequest(document_id="d1")
            parses = [stub(channel).ParseDocument.future(request, timeout=10) for _ in range(2)]
            assert all(started.acquire(timeout=5) for _ in parses)

            health = health_pb2_grpc.HealthStub(channel).Check(health_pb2.HealthCheckRequest(), timeout=3)
            content = email_with(("x.pdf", "application/pdf", blank_pdf()))
            preview = stub(channel).OpenDocument(pb.OpenDocumentRequest(document_id="d2", content=content), timeout=3)
        finally:
            release.set()
    assert health.status == health_pb2.HealthCheckResponse.SERVING
    assert [f.filename for f in preview.files] == ["x.pdf"]


def test_open_document_returns_the_email_and_its_attachments_decrypted_by_the_claiming_parsers_rule(
    channel: grpc.Channel,
) -> None:
    request = pb.OpenDocumentRequest(document_id="d1", content=statement_email(blank_pdf("secret")))
    response = stub(channel).OpenDocument(request, timeout=10)
    assert response.email.subject == "範例銀行 2026年11月 信用卡電子帳單"
    assert response.email.date.ToDatetime(tzinfo=UTC) == datetime(2026, 11, 6, 1, 30, tzinfo=UTC)
    assert "data:image/png;base64," in response.email.html
    assert [(f.filename, f.content_type, f.locked, f.primary) for f in response.files] == [
        ("帳單_11511.pdf", "application/pdf", False, True),
        ("slip.html", "text/html", False, False),
    ]


def test_open_document_rejects_an_empty_document(channel: grpc.Channel) -> None:
    with pytest.raises(grpc.RpcError) as error:
        stub(channel).OpenDocument(pb.OpenDocumentRequest(document_id="d1"), timeout=10)
    assert error.value.code() is grpc.StatusCode.INVALID_ARGUMENT


def test_describe_parsers_names_each_parsers_version_and_a_new_instance_at_every_start() -> None:
    def describe() -> pb.DescribeParsersResponse:
        with serving() as channel:
            response: pb.DescribeParsersResponse = stub(channel).DescribeParsers(pb.DescribeParsersRequest())
            return response

    first, second = describe(), describe()
    assert [(p.name, p.version) for p in first.parsers] == [(FakeParser.name, FakeParser.version)]
    assert first.instance
    assert second.instance != first.instance


def test_with_a_token_only_a_caller_that_sends_it_is_served_but_health_checks_need_none() -> None:
    with serving(Settings(token=SecretStr("s3cret"))) as channel:
        for metadata in ((), [("authorization", "Bearer guess")]):
            with pytest.raises(grpc.RpcError) as refused:
                stub(channel).DescribeParsers(pb.DescribeParsersRequest(), metadata=metadata)
            assert refused.value.code() == grpc.StatusCode.UNAUTHENTICATED
        served: pb.DescribeParsersResponse = stub(channel).DescribeParsers(
            pb.DescribeParsersRequest(), metadata=[("authorization", "Bearer s3cret")]
        )
        assert served.parsers
        health = health_pb2_grpc.HealthStub(channel).Check(health_pb2.HealthCheckRequest())
        assert health.status == health_pb2.HealthCheckResponse.SERVING


def test_a_parse_joins_the_backends_trace_with_its_steps_and_result(
    channel: grpc.Channel, spans: InMemorySpanExporter
) -> None:
    parse(channel, email_with(("FAKE_1.pdf", "application/pdf", text_pdf("FAKE BANK credit card statement"))))

    named = by_name(spans)
    call = named[PARSE_DOCUMENT]
    assert call.kind is SpanKind.SERVER
    assert call.parent is not None
    assert (call.parent.trace_id, call.parent.span_id) == (int(TRACE_ID, 16), int(CALLER_SPAN_ID, 16))
    assert (
        dict(call.attributes or {}).items()
        >= {
            "finchie.document.id": "d1",
            "finchie.parser.name": "fake.statement",
            "finchie.parser.version": "7",
            "finchie.statement.lines": 0,
            "finchie.statement.balanced": True,
        }.items()
    )
    for step in ("select_statement", "parse"):
        assert named[step].parent == call.context
    assert (named["parse"].attributes or {})["finchie.parser.name"] == "fake.statement"


def test_health_checks_are_not_traced(channel: grpc.Channel, spans: InMemorySpanExporter) -> None:
    health_pb2_grpc.HealthStub(channel).Check(health_pb2.HealthCheckRequest(), metadata=TRACEPARENT, timeout=5)

    assert spans.get_finished_spans() == ()


def test_a_rejected_document_is_an_error_with_its_status_code(
    channel: grpc.Channel, spans: InMemorySpanExporter
) -> None:
    assert status_of(channel, email_with()) is grpc.StatusCode.UNIMPLEMENTED

    call = by_name(spans)[PARSE_DOCUMENT]
    assert call.status.status_code is StatusCode.ERROR
    assert (call.attributes or {})["rpc.grpc.status_code"] == grpc.StatusCode.UNIMPLEMENTED.value[0]


def test_a_bug_marks_the_call_failed_with_the_exception(
    channel: grpc.Channel, spans: InMemorySpanExporter, monkeypatch: pytest.MonkeyPatch
) -> None:
    def broken(*_: object, **__: object) -> ParseResult:
        raise RuntimeError("index out of range")

    monkeypatch.setattr(server_module, "parse_document", broken)

    assert status_of(channel, email_with()) is grpc.StatusCode.UNKNOWN

    call = by_name(spans)[PARSE_DOCUMENT]
    assert call.status.status_code is StatusCode.ERROR
    assert call.status.description == "RuntimeError: index out of range"
    assert {(event.attributes or {}).get("exception.type") for event in call.events} == {"RuntimeError"}


def test_records_logged_during_a_call_carry_its_trace(channel: grpc.Channel, spans: InMemorySpanExporter) -> None:
    records = InMemoryLogRecordExporter()
    provider = LoggerProvider()
    provider.add_log_record_processor(SimpleLogRecordProcessor(records))
    handler = LoggingHandler(logger_provider=provider)
    logger = logging.getLogger("finchie_parser")
    logger.addHandler(handler)
    try:
        status_of(channel, email_with())
    finally:
        logger.removeHandler(handler)

    [rejected] = [r.log_record for r in records.get_finished_logs() if "rejected" in str(r.log_record.body)]
    assert rejected.trace_id == int(TRACE_ID, 16)


def test_the_resource_names_the_parser_at_its_release(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.delenv("OTEL_SERVICE_NAME", raising=False)
    monkeypatch.delenv("OTEL_RESOURCE_ATTRIBUTES", raising=False)

    attributes = telemetry.resource("2.4.0").attributes

    assert (attributes["service.name"], attributes["service.version"]) == ("finchie-parser", "2.4.0")


def test_the_deployment_names_the_service_and_adds_attributes(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("OTEL_SERVICE_NAME", "parser-staging")
    monkeypatch.setenv("OTEL_RESOURCE_ATTRIBUTES", "service.namespace=finchie,deployment.environment.name=production")

    attributes = telemetry.resource("2.4.0").attributes

    assert attributes["service.name"] == "parser-staging"
    assert attributes["service.version"] == "2.4.0"
    assert (attributes["service.namespace"], attributes["deployment.environment.name"]) == ("finchie", "production")


def test_without_an_endpoint_nothing_is_installed(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.delenv("OTEL_EXPORTER_OTLP_ENDPOINT", raising=False)
    provider, handlers = trace.get_tracer_provider(), list(logging.getLogger().handlers)

    telemetry.setup("2.4.0")

    assert trace.get_tracer_provider() is provider
    assert logging.getLogger().handlers == handlers
