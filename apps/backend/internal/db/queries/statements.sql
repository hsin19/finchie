-- name: DeleteStatementsForDocument :many
DELETE FROM statements
WHERE document_id = @document_id
RETURNING id;

-- name: FindStatementByKey :one
-- The statement another document holds that reports the same accounts over the same period (ADR 0013), and
-- when its e-mail was sent (ADR 0026).
SELECT id, document_id, sent_at
FROM statements
WHERE institution = @institution
  AND kind = @kind
  AND account_numbers = @account_numbers
  AND period_start IS NOT DISTINCT FROM @period_start
  AND closing_date = @closing_date;

-- name: OverlappingStatements :many
-- The other statements of this one's kind whose periods share days with its period and that report the
-- account: in the unit, or with none given, in any. A deposit export may list some of an account's
-- currencies, such as Cathay's e-passbook (ADR 0013); a securities statement, monthly or daily, lists the
-- whole account (ADR 0026). A period ends on period_end, else on the closing date. Statements that only
-- adjoin, as monthly ones do, share no day.
SELECT o.id, o.document_id, o.period_start, coalesce(o.period_end, o.closing_date)::date AS period_end, o.closing_date,
       o.sent_at
FROM statements s
JOIN statements o ON o.id <> s.id
    AND o.kind = s.kind
    AND o.period_start <= coalesce(s.period_end, s.closing_date)
    AND coalesce(o.period_end, o.closing_date) >= s.period_start
WHERE s.id = @statement_id
  AND (EXISTS (SELECT 1 FROM transactions t
               WHERE t.statement_id = o.id AND t.account_id = @account_id AND t.unit_id = coalesce(sqlc.narg(unit_id)::bigint, t.unit_id))
    OR EXISTS (SELECT 1 FROM balances b
               WHERE b.statement_id = o.id AND b.account_id = @account_id AND b.unit_id = coalesce(sqlc.narg(unit_id)::bigint, b.unit_id)));

-- name: TrimStatementLines :exec
-- A statement's lines of an account, in the unit or with none given in any, on the days another statement
-- keeps.
DELETE FROM transactions
WHERE statement_id = @statement_id::bigint
  AND account_id = @account_id
  AND unit_id = coalesce(sqlc.narg(unit_id)::bigint, unit_id)
  AND transaction_date BETWEEN @from_date AND @to_date;

-- name: TrimStatementBalances :exec
-- A statement's balances of an account, in the unit or with none given in any, on the days another
-- statement keeps, and on a day before them that statement has a balance in the unit for too: the
-- opening balance two exports starting the same day both have.
DELETE FROM balances b
WHERE b.statement_id = @statement_id::bigint
  AND b.account_id = @account_id
  AND b.unit_id = coalesce(sqlc.narg(unit_id)::bigint, b.unit_id)
  AND b.as_of <= @to_date
  AND (b.as_of >= @from_date OR EXISTS (
      SELECT 1 FROM balances k
      WHERE k.statement_id = @keeper_id::bigint AND k.account_id = b.account_id AND k.unit_id = b.unit_id AND k.as_of = b.as_of));

-- name: InsertStatement :one
-- The bill's columns are null for a deposit statement (ADR 0013). With `id`, a re-parsed statement keeps
-- the id it had, so its page and the links to it keep working; without, it takes the next.
INSERT INTO statements (id, document_id, institution, kind, account_numbers, period_start, closing_date, period_end,
                        due_date, currency, total_due, balanced, sent_at)
OVERRIDING SYSTEM VALUE
VALUES (coalesce(sqlc.narg(id)::bigint, nextval(pg_get_serial_sequence('statements', 'id'))),
        @document_id, @institution, @kind, @account_numbers, @period_start, @closing_date, @period_end, @due_date,
        @currency, @total_due, @balanced, @sent_at)
RETURNING id;

-- name: InsertTransactions :copyfrom
INSERT INTO transactions (statement_id, account_id, unit_id, line_no, transaction_date, posting_date, description, kind,
                          amount, original_amount, original_currency, country, card_last4, memo, counterparty, balance)
VALUES (@statement_id, @account_id, @unit_id, @line_no, @transaction_date, @posting_date, @description, @kind,
        @amount, @original_amount, @original_currency, @country, @card_last4, @memo, @counterparty, @balance);

-- name: ListStatements :many
SELECT s.id, s.document_id, s.institution, s.closing_date, s.due_date, s.currency, s.total_due,
       s.balanced, s.paid_on,
       (SELECT count(*) FROM transactions t WHERE t.statement_id = s.id)::integer AS transaction_count
FROM statements s
-- Card bills only: deposit and securities statements are shown through their accounts' lines.
WHERE s.kind = 'credit_card'
ORDER BY s.closing_date DESC, s.id DESC
LIMIT @row_limit;

-- name: CardBillPayments :many
-- Every card bill, with when it was paid and, where a deposit account's line showed it, that account
-- (ADR 0016): the account a bank's bills leave. By bank, oldest first: the order in which working the
-- payments out again lets bills take the lines that pay them.
SELECT s.id, s.institution, s.closing_date, s.due_date, s.currency, s.total_due, s.paid_on,
       a.id AS paid_from
FROM statements s
LEFT JOIN transactions t ON t.id = s.paid_by
LEFT JOIN accounts a ON a.id = t.account_id AND a.kind = 'deposit'
WHERE s.kind = 'credit_card'
ORDER BY s.institution, s.closing_date;

-- name: GetStatement :one
SELECT s.id, s.document_id, s.institution, s.closing_date, s.due_date, s.currency, s.total_due,
       s.balanced, s.paid_on,
       (SELECT count(*) FROM transactions t WHERE t.statement_id = s.id)::integer AS transaction_count
FROM statements s
WHERE s.id = @id AND s.kind = 'credit_card';

-- name: StatementExists :one
SELECT EXISTS (SELECT 1 FROM statements WHERE id = @id AND kind = 'credit_card');

-- name: ListTransactions :many
-- The lines as printed, each with its parent (parent_id) and its children, which may be on other
-- statements.
SELECT t.id, s.id AS statement_id, s.institution, t.transaction_date, t.posting_date, t.description, t.kind, t.amount,
       t.original_amount, t.original_currency, t.country, t.card_last4, t.parent_id, par.ref::jsonb AS parent, kids.list::jsonb AS children,
       -- Its account, and the amount seen from the owner (ADR 0013): money out negative, a card line's
       -- sign turned, net of the children folded into it.
       a.kind AS account_kind, t.account_id, coalesce(a.name, a.label) AS account_name,
       coalesce(a.full_number, a.number) AS account_number, u.symbol AS unit, t.memo, t.counterparty, pn.name AS counterparty_name, t.balance,
       owner_flow(a.kind, t.amount + coalesce(kids.amount, 0))::numeric AS flow,
       -- A trade's money (ADR 0017).
       tr.category AS trade_category, tr.price AS trade_price, tr.amount AS trade_amount, tr.fee AS trade_fee,
       tr.tax AS trade_tax, tr.net AS trade_net, tr.prepaid AS trade_prepaid,
       -- Where its money went or came from (ADR 0016).
       c.id AS counterpart_id, c.statement_id AS counterpart_statement_id, c.transaction_date AS counterpart_date,
       ca.id AS counterpart_account_id, ca.kind AS counterpart_account_kind, ca.institution AS counterpart_institution,
       coalesce(ca.name, ca.label) AS counterpart_account_name, ca.number AS counterpart_account_number,
       ca.full_number AS counterpart_full_number
FROM transactions t
JOIN statements s ON s.id = t.statement_id
JOIN accounts a ON a.id = t.account_id
JOIN units u ON u.id = t.unit_id
LEFT JOIN payees pn ON pn.counterparty = t.counterparty
LEFT JOIN trades tr ON tr.transaction_id = t.id
LEFT JOIN transactions c ON c.id = t.counterpart_id
LEFT JOIN accounts ca ON ca.id = c.account_id
-- Keys are typed: Database Observability (Grafana Alloy) prepares this query with its constants as
-- parameters, and jsonb_build_object takes any type, so an untyped key leaves it unplannable.
LEFT JOIN LATERAL (SELECT jsonb_build_object('id'::text, p.id, 'statementId'::text, p.statement_id, 'kind'::text, p.kind,
                                             'transactionDate'::text, p.transaction_date, 'amount'::text, p.amount::text,
                                             'originalAmount'::text, p.original_amount::text, 'originalCurrency'::text, p.original_currency) AS ref
                   FROM transactions p
                   WHERE p.id = t.parent_id) par ON true
LEFT JOIN LATERAL (SELECT NULL::numeric AS amount,
                          jsonb_agg(jsonb_build_object('id'::text, c.id, 'statementId'::text, c.statement_id, 'kind'::text, c.kind,
                                                       'transactionDate'::text, c.transaction_date, 'amount'::text, c.amount::text,
                                             'originalAmount'::text, c.original_amount::text, 'originalCurrency'::text, c.original_currency)
                                    ORDER BY c.transaction_date, c.id) AS list
                   FROM transactions c
                   WHERE c.parent_id = t.id) kids ON true
WHERE t.statement_id = @statement_id::bigint
ORDER BY t.line_no;

-- name: InsertStatementChecks :exec
-- A statement's checks, in the order it prints them (ADR 0021).
INSERT INTO statement_checks (statement_id, position, name, unit, computed, stated, balanced)
SELECT @statement_id, generate_series(0, cardinality(@names::text[]) - 1), unnest(@names::text[]),
       unnest(@units::text[]), unnest(@computed::numeric[]), unnest(@stated::numeric[]), unnest(@balanced::boolean[]);

-- name: StatementChecks :many
-- The checks of these statements, each statement's in order.
SELECT statement_id, name, unit, computed, stated, balanced
FROM statement_checks
WHERE statement_id = ANY (@statement_ids::bigint[])
ORDER BY statement_id, position;
