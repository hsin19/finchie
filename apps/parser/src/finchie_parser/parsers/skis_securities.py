"""Shin Kong Securities' monthly statement (證券月對帳單): a brokerage account's trades in the month and its
holdings a few days after it (ADR 0017). The daily trade reports took over from it (ADR 0026): the Gmail
filter leaves it out, and one uploaded is still read.

Page 1 prints the month (以下是 115 年 07 月的綜合證券月對帳單). Its holdings are as of the day it prints, a
few days into the next month, counting the trades up to that day, which the next month's statement lists.
The tables are read as the daily report's are (`skis.py`).
"""

import re
from datetime import date

from finchie_parser.errors import LayoutError
from finchie_parser.model import Statement
from finchie_parser.ocr import Ocr
from finchie_parser.parsers.base import Parsed
from finchie_parser.parsers.skis import SkisParser, read_tables
from finchie_parser.pdf import Document
from finchie_parser.text import clean, find, month_end, roc_year

_MONTH = re.compile(r"以下是 ?(\d{3}) ?年 ?(\d{1,2}) ?月的綜合證券月對帳單")


class SkisSecuritiesParser(SkisParser):
    name = "skis.securities"
    version = "3"
    # 新光證券115/07證券月對帳單, from SKSEM@ebill.sk88.com.tw.
    subject_terms = ("證券月對帳單",)
    filename_pattern = re.compile(r"證券月對帳單\.pdf$")
    forwarded = False

    def parse(self, document: Document, ocr: Ocr | None) -> Parsed:
        first = [clean(text) for text in document.page_texts(1)]
        month = find(_MONTH, first, "statement month")
        year, number = roc_year(int(month.group(1))), int(month.group(2))
        start, end = date(year, number, 1), month_end(year, number)
        tables = read_tables(document, first, start, end)
        # Always seen a few days into the next month. On the month's last day they would fall within the
        # period, and a daily report standing over that day would take them, leaving a statement with lines
        # but no holdings, every security put at 0 on its closing date (ADR 0026).
        if tables.holdings_date <= end:
            raise LayoutError(f"holdings as of {tables.holdings_date}, not after the month ends: a layout not seen yet")
        # Its trades end with the month; it closes on the holdings date, a few days into the next, its
        # holdings counting the trades up to it (ADR 0017, ADR 0026).
        statement = Statement(
            institution=self.institution,
            period_start=start,
            closing_date=tables.holdings_date,
            accounts=[tables.account],
            checks=tables.checks,
            period_end=end,
        )
        return Parsed(statement)
