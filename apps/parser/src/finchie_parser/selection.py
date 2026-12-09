"""Which of an e-mail's PDFs (`Mail.pdfs`) is the statement, and which parser reads it (ADR 0014): parsing and
previews both pick with `select_statement` (ADR 0012)."""

from collections.abc import Iterable, Sequence
from contextlib import ExitStack
from dataclasses import dataclass

from finchie_parser.documents import Attachment, Mail
from finchie_parser.errors import InvalidDocumentError, ParserError, PasswordRequiredError, UnsupportedDocumentError
from finchie_parser.parsers import StatementParser
from finchie_parser.passwords import MissingDetailError, Passwords
from finchie_parser.pdf import PdfDocument, decrypt
from finchie_parser.settings import variable

type Unopened = PasswordRequiredError | InvalidDocumentError


class PdfSet(ExitStack):
    """One e-mail's PDFs, each decrypted at most once per parser and opened at most once, closed together.
    A PDF is decrypted with the passwords of the parser that claims the e-mail only (ADR 0014), or with
    none but the empty one when no parser does."""

    def __init__(self, attachments: Sequence[Attachment], passwords: Passwords) -> None:
        super().__init__()
        self.attachments = list(attachments)
        self._passwords = passwords
        self._decrypted: dict[tuple[int, str], bytes | Unopened] = {}
        self._opened: dict[int, PdfDocument] = {}

    def decrypted(self, index: int, parser: StatementParser | None) -> bytes:
        """The PDF without encryption. A PDF that fails raises its error again on every later call."""
        key = (index, parser.name if parser else "")
        if key not in self._decrypted:
            try:
                self._decrypted[key] = self._decrypt(self.attachments[index], parser)
            except (PasswordRequiredError, InvalidDocumentError) as error:
                self._decrypted[key] = error
        result = self._decrypted[key]
        if isinstance(result, bytes):
            return result
        raise result

    def open(self, index: int, parser: StatementParser | None) -> PdfDocument:
        data = self.decrypted(index, parser)
        if index not in self._opened:
            self._opened[index] = PdfDocument(self.attachments[index].filename, data)
            self.callback(self._opened[index].close)
        return self._opened[index]

    def _decrypt(self, attachment: Attachment, parser: StatementParser | None) -> bytes:
        if parser is None:
            if (data := decrypt(attachment, [""])) is None:
                raise PasswordRequiredError(f"{attachment.filename}: no parser claims the e-mail, so none opens it")
            return data
        try:
            data = decrypt(attachment, self._passwords.candidates(parser.institution, parser.passwords))
        except MissingDetailError as error:
            # Setting the detail is what would open the PDF.
            raise PasswordRequiredError(
                f"{attachment.filename}: {parser.name} needs {variable('identity', error.detail)}"
            ) from None
        if data is None:
            raise PasswordRequiredError(
                f"{attachment.filename}: none of {parser.name}'s passwords opens it; a password chosen at the bank"
                f" goes in {variable('pdf_passwords', parser.institution)}"
            )
        return data


@dataclass(frozen=True)
class Found:
    """The statement, which its parser's passwords open."""

    index: int
    parser: StatementParser


@dataclass(frozen=True)
class Locked:
    """The statement by its name, which cannot be opened: `error` says why, and is the document's error."""

    index: int
    parser: StatementParser
    error: Unopened


@dataclass(frozen=True)
class NotFound:
    """No PDF is the statement: `error` says why. `parser` is the first that claims the e-mail, if any."""

    error: ParserError
    parser: StatementParser | None


type Selection = Found | Locked | NotFound


def claimants(mail: Mail, parsers: Sequence[StatementParser]) -> list[StatementParser]:
    """The parsers whose e-mail this is, by sender and subject: one, unless two claim too much."""
    return [parser for parser in parsers if parser.claims(mail)]


def select_statement(mail: Mail, pdfs: PdfSet, parsers: Sequence[StatementParser]) -> Selection:
    """The PDF that is the statement, and its parser.

    Only a parser that claims the e-mail looks at its PDFs, with its own passwords: first those whose names it
    knows, then the others, for one whose text carries its marker (e-mails also carry payment slips and
    notices, and a name alone proves nothing). Failing that, Locked if it cannot open a PDF it knows by name:
    that missing password is the error to report. Else NotFound, with the error of a PDF that would not open,
    a locked one before an unreadable one, or UnsupportedDocumentError.
    """
    claimed = claimants(mail, parsers)
    if not claimed:
        unclaimed = f"no parser claims an e-mail from {mail.sender_domain!r}: {mail.subject!r}"
        return NotFound(UnsupportedDocumentError(unclaimed), None)

    failed: list[Locked] = []
    for parser in claimed:
        named = [i for i, a in enumerate(pdfs.attachments) if parser.matches_filename(a.filename)]
        unopened: list[Locked] = []
        if found := _find(pdfs, parser, named, unopened):
            return found
        if unopened:
            return min(unopened, key=_rank)
        if found := _find(pdfs, parser, (i for i in range(len(pdfs.attachments)) if i not in named), failed):
            return found

    if failed:
        return NotFound(min(failed, key=_rank).error, claimed[0])
    names = ", ".join(attachment.filename for attachment in pdfs.attachments) or "no PDF"
    unsupported = f"{claimed[0].name} claims the e-mail, but none of its PDFs is a statement: {names}"
    return NotFound(UnsupportedDocumentError(unsupported), claimed[0])


def _find(pdfs: PdfSet, parser: StatementParser, indexes: Iterable[int], unopened: list[Locked]) -> Found | None:
    """The first of the PDFs at `indexes` with the parser's marker; those that will not open go in `unopened`."""
    for index in indexes:
        try:
            if parser.matches_text(pdfs.open(index, parser)):
                return Found(index, parser)
        except (PasswordRequiredError, InvalidDocumentError) as error:
            unopened.append(Locked(index, parser, error))
    return None


def _rank(locked: Locked) -> int:
    # A missing password is the one failure the owner can fix.
    return 0 if isinstance(locked.error, PasswordRequiredError) else 1
