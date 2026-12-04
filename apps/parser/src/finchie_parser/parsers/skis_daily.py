"""Shin Kong Securities' daily trade report (證券帳務回報通知): a brokerage account's trades on a trading day
and its holdings at the end of it (ADR 0026).

Page 1 prints the day, in the Gregorian calendar, and the day it settles (以下是 2026 年 11 月 20 日的綜合證券
帳務回報通知 交割日期：2026 年 11 月 24 日). The tables are read as the monthly statement's are (`skis.py`);
the holdings heading prints the same day, in the Minguo calendar. The settlement day is not kept (ADR 0026).
"""

import re

from finchie_parser.errors import LayoutError
from finchie_parser.model import Statement
from finchie_parser.ocr import Ocr
from finchie_parser.parsers.base import Parsed
from finchie_parser.parsers.skis import SkisParser, read_tables
from finchie_parser.pdf import Document
from finchie_parser.text import clean, find, iso_date

_DAY = re.compile(r"以下是 ?(\d{4}) ?年 ?(\d{1,2}) ?月 ?(\d{1,2}) ?日的綜合證券帳務回報通知")


class SkisDailyParser(SkisParser):
    name = "skis.daily"
    version = "1"
    # 新光證券2026/11/20證券帳務回報通知, from SKSED@ebill.sk88.com.tw, the evening of a trading day with trades.
    subject_terms = ("證券帳務回報通知",)
    filename_pattern = re.compile(r"RKDSTXBILL\d{8}\.pdf$")

    def parse(self, document: Document, ocr: Ocr | None) -> Parsed:
        first = [clean(text) for text in document.page_texts(1)]
        heading = find(_DAY, first, "report day")
        day = iso_date(f"{heading.group(1)}/{heading.group(2)}/{heading.group(3)}")
        tables = read_tables(document, first, day, day)
        if tables.holdings_date != day:
            raise LayoutError(f"holdings as of {tables.holdings_date}, not the report's day {day}")
        statement = Statement(
            institution=self.institution,
            period_start=day,
            closing_date=day,
            accounts=[tables.account],
            checks=tables.checks,
        )
        return Parsed(statement)
