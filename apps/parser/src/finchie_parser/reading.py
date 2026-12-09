"""Open a document for a person to read, as OpenDocument answers: an e-mail's headers, body, and attachments,
PDFs decrypted."""

import base64
import mimetypes
import re
from collections.abc import Sequence
from email.message import EmailMessage

from finchie.parser.v2 import parser_pb2 as pb
from finchie_parser.documents import PDF, Attachment, Mail, find_body, is_attachment, pdf_data, read_mail, text_of
from finchie_parser.errors import InvalidDocumentError, PasswordRequiredError
from finchie_parser.parsers import PARSERS, StatementParser
from finchie_parser.passwords import Passwords
from finchie_parser.selection import Found, Locked, NotFound, PdfSet, select_statement

# They sign the message; there is nothing in them to read.
_SIGNATURES = frozenset({"application/pkcs7-signature", "application/x-pkcs7-signature", "application/pgp-signature"})
_CID = re.compile(r"cid:([^\"'\s)>]+)", re.IGNORECASE)
# Images inlined into the body, in all: an image the body refers to many times is inlined each time.
# Past this, the rest stay links to nothing rather than multiply the response.
MAX_INLINED_BYTES = 8 * 1024 * 1024


def open_document(
    content: bytes,
    *,
    passwords: Passwords,
    parsers: Sequence[StatementParser] = PARSERS,
) -> pb.OpenDocumentResponse:
    """The bank's e-mail, unwrapped from a forward: the bank's headers, and the body and files that came."""
    mail = read_mail(content)
    message = mail.content
    body = find_body(message, "html", "plain")
    inline = {
        str(part["Content-ID"]).strip("<> "): part
        for part in message.walk()
        if not part.is_multipart() and part["Content-ID"]
    }
    opened = pb.OpenDocumentResponse(email=pb.Email(sender=mail.sender, recipient=mail.recipient, subject=mail.subject))
    if mail.date is not None:
        opened.email.date.FromDatetime(mail.date)
    embedded: dict[str, int] = {}
    if body is not None and body.get_content_subtype() == "html":
        opened.email.html = _CID.sub(lambda m: _data_uri(m, inline, embedded), text_of(body))
    elif body is not None:
        opened.email.text = text_of(body)

    for part in message.walk():
        if part.is_multipart():
            continue
        # First, so that the PDFs here are exactly those parsing chooses from (`Mail.pdfs`).
        if (data := pdf_data(part)) is not None:
            opened.files.add(filename=part.get_filename() or "attachment.pdf", content_type=PDF, content=data)
            continue
        if part is body or part.get_content_type() in _SIGNATURES:
            continue
        if str(part["Content-ID"] or "").strip("<> ") in embedded:
            continue
        # The plain-text twin of an HTML body, or the body of a forwarded message inside this one.
        if part.get_content_maintype() == "text" and not is_attachment(part):
            continue
        opened.files.append(_file(part))

    _open_pdfs(mail, opened.files, passwords, parsers)
    return opened


def _open_pdfs(mail: Mail, files: Sequence[pb.File], passwords: Passwords, parsers: Sequence[StatementParser]) -> None:
    """Decrypts the PDFs with the passwords of the parser that claims the e-mail, and makes primary the one
    parsing would take as the statement, even locked, so that the viewer asks for its password; the first PDF
    when none is."""
    pdf_files = [f for f in files if f.content_type == PDF]
    with PdfSet([Attachment(f.filename, f.content) for f in pdf_files], passwords) as pdfs:
        match select_statement(mail, pdfs, parsers):
            case Found(primary, parser) | Locked(primary, parser):
                pass
            case NotFound(parser=parser):
                primary = 0
        for n, file in enumerate(pdf_files):
            file.primary = n == primary
            try:
                file.content = pdfs.decrypted(n, parser)
            except PasswordRequiredError:
                file.locked = True
            except InvalidDocumentError:
                pass  # Shown as it arrived: the browser's PDF viewer says what is wrong with it.


def _file(part: EmailMessage) -> pb.File:
    """A part that is not a PDF (`pdf_data`)."""
    data = part.get_payload(decode=True)
    content_type = part.get_content_type()
    # Only bytes that are a PDF may be called one: the app shows a PDF in place on its own origin.
    if content_type == PDF:
        content_type = "application/octet-stream"
    filename = part.get_filename() or f"attachment{mimetypes.guess_extension(content_type) or ''}"
    return pb.File(filename=filename, content_type=content_type, content=data if isinstance(data, bytes) else b"")


def _data_uri(match: re.Match[str], inline: dict[str, EmailMessage], embedded: dict[str, int]) -> str:
    """The image a `cid:` link names, inlined; `embedded` counts the bytes inlined so far by content ID."""
    part = inline.get(match.group(1))
    data = part.get_payload(decode=True) if part is not None else None
    # Only images: anything else it links to, a PDF say, stays a file of its own.
    if part is None or part.get_content_maintype() != "image" or not isinstance(data, bytes):
        return match.group(0)
    if sum(embedded.values()) + len(data) > MAX_INLINED_BYTES:
        return match.group(0)
    embedded[match.group(1)] = embedded.get(match.group(1), 0) + len(data)
    return f"data:{part.get_content_type()};base64,{base64.b64encode(data).decode('ascii')}"
