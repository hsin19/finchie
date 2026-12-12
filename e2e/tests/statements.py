"""Synthetic statement e-mails as the banks send them, built for each run: no real documents in the repository
(ADR 0006)."""

import io
import zlib
from email.message import EmailMessage

import pikepdf
from PIL import Image, ImageDraw, ImageFont

# The synthetic one ADR 0006 allows; compose.yaml gives it to the parser, which opens the PDFs with it.
NATIONAL_ID = "A123456789"

_PAGE_WIDTH, _PAGE_HEIGHT = 595.0, 842.0  # A4, in points
_FIRST_BASELINE, _ROW = 80.0, 14.0  # from the top; the parser matches a description to a row within 3 pt
_TEXT_SIZE = 9
# HSBC's description column (hsbc.py reads 120 to 335 pt), and its images: pixels per point, and how far the
# text's baseline sits below an image's top edge.
_DESCRIPTION_LEFT, _DESCRIPTION_RIGHT = 125.0, 330.0
_IMAGE_SCALE, _IMAGE_HEIGHT, _IMAGE_BASELINE = 4, 13.0, 10.0

# A row: its words in the text layer, each at an x in points, and the description printed as an image.
type Row = tuple[list[tuple[float, str]], str]


def hsbc_card_bill() -> bytes:
    """HSBC's card bill, as hsbc.py reads it: dates and amounts in the text layer, each description an image only
    OCR reads, and a PDF that opens with the national ID. Closing 2026/04/21, due 2026/05/08: the previous 3,000
    paid, then a purchase in Paris and one in Taipei, 3,250 due."""
    pdf = pikepdf.new()
    _page(
        pdf,
        [
            ([(72, "1/2")], ""),
            ([(72, "HSBC Traveller s Infinite Credit Card")], ""),
            # The due date, then the closing date, each first on its line.
            ([(72, "2026/05/08"), (140, "3,250")], ""),
            ([(72, "2026/04/21"), (140, "/"), (150, "-3,000")], ""),
        ],
    )
    # Unlabelled figures, in order: the previous balance, the payments' subtotal, the carried balance, the new
    # charges' subtotal, and the total due.
    _page(
        pdf,
        [
            ([(40, "2/2")], ""),
            _figure("3,000"),
            _row("04/05", "04/05", "-3,000", "PAYMENT THANK YOU"),
            _figure("-3,000"),
            _figure("0"),
            _row("03/30", "03/31", "2,000", "CAFE DE FLORE PARIS", ("FRA", "EUR", "60.00", "03/30")),
            _row("04/02", "04/03", "1,250", "DIN TAI FUNG TAIPEI"),
            _figure("3,250"),
            _figure("3,250"),
        ],
    )
    statement = io.BytesIO()
    pdf.save(statement, encryption=pikepdf.Encryption(owner="e2e-owner", user=NATIONAL_ID, R=6))

    message = EmailMessage()
    message["From"] = "HSBC <estatement@hsbc.com.tw>"
    message["To"] = "owner@mail.example"
    message["Subject"] = "115年4月滙豐旅人無限卡信用卡帳單"
    message["Date"] = "Thu, 23 Apr 2026 09:30:00 +0800"
    message.set_content("請輸入您的「身分證字號」開啟附件。")
    message.add_attachment(
        statement.getvalue(), maintype="application", subtype="pdf", filename="eStatement_202604.pdf"
    )
    return message.as_bytes()


def _row(day: str, posted: str, amount: str, description: str, foreign: tuple[str, ...] = ()) -> Row:
    """A transaction: a foreign one prints its country, currency, original amount, and conversion day."""
    words = [(40.0, day), (72.0, posted)]
    words += zip((340.0, 362.0, 386.0, 440.0), foreign, strict=False)
    words.append((500.0, amount))
    return words, description


def _figure(amount: str) -> Row:
    return [(500.0, amount)], ""


def _page(pdf: pikepdf.Pdf, rows: list[Row]) -> None:
    page = pdf.add_blank_page(page_size=(_PAGE_WIDTH, _PAGE_HEIGHT))
    font = pikepdf.Dictionary(Type=pikepdf.Name.Font, Subtype=pikepdf.Name.Type1, BaseFont=pikepdf.Name.Helvetica)
    images = pikepdf.Dictionary()
    content: list[bytes] = []
    for n, (words, description) in enumerate(rows):
        baseline = _PAGE_HEIGHT - (_FIRST_BASELINE + n * _ROW)  # a PDF's y counts up from the bottom
        for x, text in words:
            text_op = pikepdf.String(text).unparse()
            content.append(b"BT /F1 %d Tf %.2f %.2f Td %s Tj ET" % (_TEXT_SIZE, x, baseline, text_op))
        if description:
            name = f"/Im{n}"
            images[name] = _image(pdf, description)
            width, bottom = _DESCRIPTION_RIGHT - _DESCRIPTION_LEFT, baseline - (_IMAGE_HEIGHT - _IMAGE_BASELINE)
            placed = b"%.2f 0 0 %.2f %.2f %.2f cm" % (width, _IMAGE_HEIGHT, _DESCRIPTION_LEFT, bottom)
            content.append(b"q %s %s Do Q" % (placed, name.encode()))
    page.Resources = pikepdf.Dictionary(Font=pikepdf.Dictionary(F1=font), XObject=images)
    page.Contents = pdf.make_stream(b"\n".join(content))


def _image(pdf: pikepdf.Pdf, text: str) -> pikepdf.Stream:
    """Text as an 8 pt grey image the width of the description column, its baseline where the row's is."""
    width = round((_DESCRIPTION_RIGHT - _DESCRIPTION_LEFT) * _IMAGE_SCALE)
    image = Image.new("L", (width, round(_IMAGE_HEIGHT * _IMAGE_SCALE)), 255)
    font = ImageFont.load_default(size=8 * _IMAGE_SCALE)
    origin = (2 * _IMAGE_SCALE, _IMAGE_BASELINE * _IMAGE_SCALE)
    ImageDraw.Draw(image).text(origin, text, fill=0, font=font, anchor="ls")
    return pdf.make_stream(
        zlib.compress(image.tobytes()),
        Type=pikepdf.Name.XObject,
        Subtype=pikepdf.Name.Image,
        Width=image.width,
        Height=image.height,
        ColorSpace=pikepdf.Name.DeviceGray,
        BitsPerComponent=8,
        Filter=pikepdf.Name.FlateDecode,
    )
