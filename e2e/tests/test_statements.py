"""A statement e-mail through the whole stack: uploaded to the backend, queued, parsed by the parser over gRPC (its
PDF opened with the owner's details, its descriptions read by OCR), stored, and read back from the API."""

from stack import Api
from statements import hsbc_card_bill


def test_a_card_bill_e_mail_becomes_a_balanced_statement_with_its_transactions(api: Api) -> None:
    document = api.parsed(api.upload("hsbc.eml", hsbc_card_bill())["id"])
    outcome = {key: document.get(key) for key in ("status", "failure", "error", "parser", "warnings")}
    assert outcome == {"status": "parsed", "failure": None, "error": None, "parser": "hsbc.credit_card", "warnings": []}

    [statement] = [s for s in api.get("/api/statements") if s["documentId"] == document["id"]]
    assert (statement["institution"], statement["closingDate"], statement["dueDate"]) == (
        "hsbc",
        "2026-04-21",
        "2026-05-08",
    )
    assert (statement["totalDue"], statement["balanced"]) == ("3250", True)

    transactions = api.get(f"/api/statements/{statement['id']}/transactions")
    # The descriptions are images in the PDF: only OCR reads them.
    assert [
        (t["transactionDate"], t["description"], t["kind"], t["amount"], t.get("originalCurrency"), t.get("country"))
        for t in transactions
    ] == [
        ("2026-04-05", "PAYMENT THANK YOU", "payment", "-3000", None, None),
        ("2026-03-30", "CAFE DE FLORE PARIS", "purchase", "2000", "EUR", "FR"),
        ("2026-04-02", "DIN TAI FUNG TAIPEI", "purchase", "1250", None, None),
    ]
