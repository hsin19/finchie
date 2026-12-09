"""Choosing the statement among an e-mail's PDFs (`select_statement`), for parsing and previews alike."""

import pytest
from fakes import FAKE_STATEMENT, FakeParser
from pdfs import blank_pdf, email_with, text_pdf

from finchie_parser.documents import read_mail
from finchie_parser.errors import InvalidDocumentError, PasswordRequiredError, UnsupportedDocumentError
from finchie_parser.passwords import Passwords
from finchie_parser.pipeline import parse_document
from finchie_parser.reading import open_document
from finchie_parser.selection import Found, Locked, NotFound, PdfSet, select_statement

STATEMENT = text_pdf("FAKE BANK credit card statement")
SLIP = text_pdf("FAKE BANK payment slip")
LOCKED = text_pdf("FAKE BANK", user_password="unknown")
CORRUPT = b"%PDF-1.7 truncated"

# An e-mail's PDFs; the statement among them, if any; and the error: why there is none, or why it is locked.
CASES = {
    "known-name": ([("PaymentSlip.pdf", SLIP), ("FAKE_1.pdf", STATEMENT)], 1, None),
    "the-bank-in-its-text": ([("notice.pdf", blank_pdf()), ("x.pdf", STATEMENT)], 1, None),
    "a-known-name-without-the-bank": ([("other.pdf", STATEMENT), ("FAKE_1.pdf", blank_pdf())], 0, None),
    "after-a-locked-pdf": ([("notice.pdf", blank_pdf("other")), ("statement.pdf", STATEMENT)], 1, None),
    "after-a-corrupt-pdf": ([("notice.pdf", CORRUPT), ("statement.pdf", STATEMENT)], 1, None),
    "locked-by-name": ([("PaymentSlip.pdf", SLIP), ("FAKE_1.pdf", LOCKED)], 1, PasswordRequiredError),
    "none-is-it": ([("other.pdf", blank_pdf())], None, UnsupportedDocumentError),
    "no-pdf": ([], None, UnsupportedDocumentError),
    "unreadable": ([("broken.pdf", CORRUPT), ("other.pdf", blank_pdf())], None, InvalidDocumentError),
    "locked-before-unreadable": (
        [("broken.pdf", CORRUPT), ("notice.pdf", LOCKED), ("other.pdf", blank_pdf())],
        None,
        PasswordRequiredError,
    ),
}


@pytest.mark.parametrize(("attachments", "statement", "error"), CASES.values(), ids=CASES.keys())
def test_parsing_and_previews_choose_the_same_statement(
    attachments: list[tuple[str, bytes]], statement: int | None, error: type[Exception] | None
) -> None:
    content = email_with(*((name, "application/pdf", data) for name, data in attachments))
    mail = read_mail(content)
    with PdfSet(mail.pdfs(), Passwords()) as pdfs:
        selection = select_statement(mail, pdfs, [FakeParser()])
    kind = Found if error is None else NotFound if statement is None else Locked
    assert (type(selection), getattr(selection, "index", None)) == (kind, statement)
    # NotFound too: the parser that claims the e-mail, whose passwords open its PDFs for a preview.
    assert selection.parser is not None
    assert selection.parser.name == "fake.statement"

    parser = FakeParser()
    if error is None:
        assert statement is not None
        result = parse_document(content, passwords=Passwords(), ocr=None, parsers=[parser])
        assert parser.parsed == [attachments[statement][0]]
        assert (result.parser, result.parser_version, result.warnings) == ("fake.statement", "7", ["a warning"])
        assert result.statement is FAKE_STATEMENT
    else:
        assert not isinstance(selection, Found)
        assert isinstance(selection.error, error)
        with pytest.raises(error):
            parse_document(content, passwords=Passwords(), ocr=None, parsers=[parser])

    # The statement, even locked, so that the viewer asks for its password; else the first PDF.
    files = open_document(content, passwords=Passwords(), parsers=[FakeParser()]).files
    assert [f.filename for f in files if f.primary] == ([attachments[statement or 0][0]] if attachments else [])
    assert all(f.locked == (kind is Locked) for f in files if f.primary)


def test_an_email_no_parser_claims_is_not_found_and_names_no_parser() -> None:
    mail = read_mail(email_with(("FAKE_1.pdf", "application/pdf", STATEMENT), sender="statements@elsewhere.example"))
    with PdfSet(mail.pdfs(), Passwords()) as pdfs:
        selection = select_statement(mail, pdfs, [FakeParser()])
    assert isinstance(selection, NotFound)
    assert isinstance(selection.error, UnsupportedDocumentError)
    assert selection.parser is None


def test_parsing_and_previews_choose_from_the_same_pdfs_whatever_they_are_declared_as() -> None:
    # A statement sent as application/octet-stream under a name without .pdf, beside another PDF: a PDF by
    # its bytes, for parsing as for previews (ADR 0012).
    content = email_with(
        ("statement", "application/octet-stream", STATEMENT), ("other.pdf", "application/pdf", blank_pdf())
    )
    parser = FakeParser()
    parse_document(content, passwords=Passwords(), ocr=None, parsers=[parser])
    opened = open_document(content, passwords=Passwords(), parsers=[FakeParser()])
    assert parser.parsed == ["statement"]
    assert [f.filename for f in opened.files if f.primary] == ["statement"]
