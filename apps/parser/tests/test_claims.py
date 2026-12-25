"""The real parsers' claims and password rules, against the senders and subjects banks use (ADR 0014)."""

import inspect
from datetime import date
from importlib import import_module
from pathlib import Path
from pkgutil import iter_modules

import pytest
from fakes import FakeParser
from pdfs import email_with

from finchie_parser import parsers as package
from finchie_parser.documents import read_mail
from finchie_parser.mail_filter import LABEL, MAILBOX_PLACEHOLDER, gmail_filter, gmail_query
from finchie_parser.parsers import PARSERS, StatementParser
from finchie_parser.parsers.base import registry
from finchie_parser.passwords import Identity, MissingDetailError
from finchie_parser.selection import claimants

# Synthetic details (ADR 0006).
IDENTITY = Identity(national_id="a123456789", birth_date=date(2000, 1, 2))


# E-mails as banks send them, and the parser that claims each.
CLAIMS = [
    ("estatement@esunbank.com", "玉山銀行2026年09月信用卡電子帳單", "esun.credit_card"),
    ("estatement@esunbank.com", "玉山銀行2026年09月綜合對帳單", "esun.deposit"),
    ("webmaster@bhurecv.taishinbank.com.tw", "台新信用卡電子帳單 2026年10月", "taishin.credit_card"),
    ("webmaster@bhurecv.taishinbank.com.tw", "台新銀行綜合對帳單 2026年9月份", "taishin.deposit"),
    ("service@pxbillrc01.cathaybk.com.tw", "國泰世華銀行信用卡2026年11月電子帳單", "cathay.credit_card"),
    ("service@pxbillrc01.cathaybk.com.tw", "【國泰世華銀行】電子存摺", "cathay.deposit"),
    # Its monthly combined statement e-mail has only a login link and no PDF.
    ("service@pxbillrc01.cathaybk.com.tw", "國泰世華銀行綜合對帳單", None),
    ("cards@estatements.hsbc.com.tw", "115年10月滙豐某某卡信用卡帳單", "hsbc.credit_card"),
    ("service@bhu.taipeifubon.com.tw", "台北富邦銀行2026年10月 銀行對帳單", "fubon.deposit"),
    ("no_reply@eblsdr.nextbank.com.tw", "【將來銀行通知】2026年9月綜合對帳單", "nextbank.deposit"),
    ("ebill@estats.ctbcbank.com", "中國信託銀行電子對帳單 11510", "ctbc.deposit"),
    # Claimed, though the Gmail filter leaves it out (ADR 0026).
    ("SKSEM@ebill.sk88.com.tw", "新光證券115/07證券月對帳單", "skis.securities"),
    ("SKSED@ebill.sk88.com.tw", "新光證券2026/11/20證券帳務回報通知", "skis.daily"),
    ("estatement@esunbank.com.example", "玉山銀行2026年09月信用卡電子帳單", None),
    # The banks' notices, from the same domains.
    ("webmaster@taishinbank.com.tw", "台新網路銀行/行動銀行登入成功通知", None),
    ("CCAPP@taishinbank.com.tw", "「Richart Life」活動參與通知", None),
    ("cards@hsbc.com.tw", "滙豐_信用卡完成申請<送件審理中>", None),
    ("statements@bank.example", "範例銀行 2026年11月 信用卡電子帳單", None),
]


@pytest.mark.parametrize(("sender", "subject", "parser"), CLAIMS)
def test_one_parser_at_most_claims_each_kind_of_email(sender: str, subject: str, parser: str | None) -> None:
    mail = read_mail(email_with(sender=sender, subject=subject))
    assert [p.name for p in claimants(mail, PARSERS)] == ([parser] if parser else [])


def by_name(name: str) -> StatementParser:
    return next(parser for parser in PARSERS if parser.name == name)


# Each parser's password rule, and its statement as the bank names the attachment.
RULES = [
    ("esun.credit_card", [], "ESUN_Estatement_202609.pdf"),
    ("esun.deposit", ["A123456789"], "玉山銀行綜合對帳單.pdf"),
    ("taishin.credit_card", ["890102", "A123456789"], "TSB_Creditcard_Estatement_11510.pdf"),
    ("taishin.deposit", ["A123456789"], "電子對帳單.pdf"),
    ("cathay.credit_card", ["A123456789"], "信用卡電子帳單消費明細_11511.pdf"),
    ("cathay.deposit", ["A123456789"], "國泰世華電子存摺.pdf"),
    ("hsbc.credit_card", ["A123456789"], "eStatement_202610.pdf"),
    ("fubon.deposit", ["A123456789"], "銀行對帳單.pdf"),
    ("nextbank.deposit", ["A123456789"], "NEXTBANK_綜合對帳單_2026_9.pdf"),
    ("ctbc.deposit", ["A123456789"], "CTBC_Bank_Estatement_11510.pdf"),
    ("skis.securities", ["A123456789"], "新光證券115年07月證券月對帳單.pdf"),
    ("skis.daily", ["A123456789"], "RKDSTXBILL20261120.pdf"),
]


@pytest.mark.parametrize(("parser", "passwords", "filename"), RULES)
def test_each_banks_password_rule_and_statement_name(parser: str, passwords: list[str], filename: str) -> None:
    assert by_name(parser).passwords(IDENTITY) == passwords
    assert by_name(parser).matches_filename(filename)
    assert not by_name(parser).matches_filename("PaymentSlip.pdf")


def test_every_parser_is_registered_and_tested() -> None:
    modules = [import_module(f"{package.__name__}.{module.name}") for module in iter_modules(package.__path__)]
    written = {
        kind
        for module in modules
        for _, kind in inspect.getmembers(module, inspect.isclass)
        if issubclass(kind, StatementParser) and not inspect.isabstract(kind)
    }
    assert written == {type(parser) for parser in PARSERS}, (
        "add the parser to PARSERS (parsers/__init__.py), or no e-mail reaches it"
    )

    names = {parser.name for parser in PARSERS}
    assert {parser for _, _, parser in CLAIMS if parser} == names, "add its e-mail's sender and subject to CLAIMS"
    assert {parser for parser, _, _ in RULES} == names, "add its password rule and attachment's name to RULES"
    for parser in PARSERS:
        test = Path(__file__).with_name(f"test_{type(parser).__module__.rpartition('.')[2]}.py")
        assert test.exists(), f"{type(parser).__name__} has no {test.name}: read a synthetic statement there (pdfs.py)"


def test_a_rule_without_its_detail_names_the_variable() -> None:
    with pytest.raises(MissingDetailError) as error:
        by_name("taishin.credit_card").passwords(Identity(national_id="A123456789"))
    assert error.value.detail == "birth_date"


def test_the_gmail_filter_forwards_every_forwarded_claim_to_the_placeholder() -> None:
    xml = gmail_filter()
    assert f'value="{MAILBOX_PLACEHOLDER}"' in xml
    assert f'value="{LABEL}"' in xml
    query = gmail_query()
    for parser in PARSERS:
        terms = " ".join(f'"{term}"' for term in parser.subject_terms)
        claim = f"(from:({' OR '.join(sorted(parser.sender_domains))}) subject:({terms}))"
        assert (claim in query) == parser.forwarded, parser.name
    # A finer report took over from it (ADR 0026).
    assert not by_name("skis.securities").forwarded


def test_the_gmail_filter_searches_a_claims_domain_with_its_subject_terms_together() -> None:
    assert (
        gmail_query(PARSERS[:2])
        == '(from:(esunbank.com) subject:("信用卡電子帳單")) OR (from:(esunbank.com) subject:("綜合對帳單"))'
    )


def test_the_registry_refuses_two_parsers_of_one_name() -> None:
    with pytest.raises(ValueError, match="registered twice"):
        registry(FakeParser(), FakeParser())


def test_the_registry_refuses_a_parser_without_its_metadata() -> None:
    class Nameless(FakeParser):
        text_marker = ""

    class Unversioned(FakeParser):
        version = "seven"

    with pytest.raises(TypeError, match="text_marker"):
        registry(Nameless())
    with pytest.raises(ValueError, match="version"):
        registry(Unversioned())
