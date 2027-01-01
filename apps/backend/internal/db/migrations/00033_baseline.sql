-- Replaces migrations 1 to 33: a database or backup from before the last of them goes through v2.22.13 first.

-- +goose Up

-- What came in, and what became of parsing it (ADR 0005). Originals are the source of truth: everything derived
-- from them can be rebuilt by parsing again.
CREATE TABLE documents (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sha256          BYTEA       NOT NULL UNIQUE,
    filename        TEXT        NOT NULL,
    content_type    TEXT        NOT NULL,
    content         BYTEA       NOT NULL,
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- A document no parser handles is skipped, a duplicate holds a statement another document holds.
    status          TEXT        NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'parsed', 'needs_review', 'duplicate', 'failed', 'skipped')),
    -- The details only, for the owner to read: nothing reads the outcome back out of its words.
    error           TEXT,
    parser          TEXT,
    parser_version  TEXT,
    warnings        TEXT[]      NOT NULL DEFAULT '{}',
    parsed_at       TIMESTAMPTZ,
    -- What has to change before parsing it again can succeed.
    failure         TEXT
        CHECK (failure IN ('unsupported', 'locked', 'unreadable', 'layout', 'unavailable', 'invalid_response', 'other')),
    duplicate_of    BIGINT      REFERENCES documents (id) ON DELETE SET NULL,
    -- The parser instance that last parsed it (DescribeParsers): a document that failed under an earlier one may
    -- parse now, since passwords, the owner's details, and OCR are set when the parser starts.
    parser_instance TEXT,
    CONSTRAINT documents_duplicate_of_check CHECK (duplicate_of IS NULL OR status = 'duplicate'),
    CONSTRAINT documents_failure_status_check CHECK ((status IN ('failed', 'skipped')) = (failure IS NOT NULL)),
    CONSTRAINT documents_skipped_check CHECK ((status = 'skipped') = (failure IS NOT DISTINCT FROM 'unsupported'))
);

-- Anything that holds a value for the owner, or a debt (ADR 0013). Discovered from what its sources report and never
-- set up by hand, except the ones the owner keeps by hand, of institution 'owner' (ADR 0019). It outlives every
-- report of it, so nothing deletes one.
CREATE TABLE accounts (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    institution    TEXT        NOT NULL,
    kind           TEXT        NOT NULL
        CHECK (kind IN ('credit_card', 'deposit', 'securities', 'exchange', 'points', 'loan')),
    -- As the source prints it, normalized by its parser; empty for a card bill, one per institution.
    number         TEXT        NOT NULL DEFAULT '',
    -- The owner's name for it, if they ever give one; nothing needs it.
    name           TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- The source's own name for it, such as `臺幣活存`, as last reported.
    label          TEXT,
    -- The owner's full number for it, shown in place of the masked one and used to fit counterparties (ADR 0016).
    -- It must fit the masked number; the account is still found by that.
    full_number    TEXT,
    -- When to look again at an account with no lines for a while. It gets no statement, so its newest balance grows
    -- old and it would read as overdue though nothing is wrong. A statement with a newer balance clears it.
    check_again_on DATE
);

-- A source's accounts are one per institution, kind, and number, so that each report finds its own; the owner finds
-- theirs by id, and keeps as many as they like.
CREATE UNIQUE INDEX accounts_source_key ON accounts (institution, kind, number) WHERE institution <> 'owner';

-- No two accounts go by one name the owner gave: the name they gave an account, else its own where they opened it
-- (its label, as a bank's account has the bank's).
CREATE UNIQUE INDEX accounts_name_key ON accounts ((coalesce(name, label)))
    WHERE name IS NOT NULL OR institution = 'owner';

-- What an amount is counted in (ADR 0020), found or created when a source first reports it, its kind by what reports
-- it, and never deleted. A unit is its kind and symbol: the same text in two kinds is two units, so a security and a
-- coin are never taken for each other.
CREATE TABLE units (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind              TEXT NOT NULL CHECK (kind IN ('money', 'security', 'points')),
    -- Money: ISO 4217 or the ticker, upper case. A security: its name as statements print it (ADR 0017). Points: the
    -- program's name as its source prints it, or as the owner types it (ADR 0019).
    symbol            TEXT NOT NULL,
    -- A security's, from the exchanges' lists.
    code              TEXT,
    market            TEXT CHECK (market IN ('twse', 'tpex')),
    -- How a points program's points lapse by its terms, as its parser reports it with each bill (ADR 0019): at the end
    -- of the month lapse_months after a bill's closing month, or once a year, what the bills closing up to month
    -- lapse_purge_month add, at the end of the month after it, lapse_purge_years later. None where the terms are not
    -- known. Each bill reports it again; the one stored last stands.
    lapse_months      SMALLINT CHECK (lapse_months > 0),
    lapse_purge_month SMALLINT CHECK (lapse_purge_month BETWEEN 1 AND 12),
    lapse_purge_years SMALLINT CHECK (lapse_purge_years > 0),
    UNIQUE (kind, symbol),
    CONSTRAINT units_lapse_check CHECK ((lapse_months IS NULL OR lapse_purge_month IS NULL)
        AND (lapse_purge_month IS NULL) = (lapse_purge_years IS NULL))
);

-- What a document reports: a card bill, or the lines and balances of deposit or securities accounts (ADR 0013,
-- ADR 0017).
CREATE TABLE statements (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    document_id     BIGINT  NOT NULL UNIQUE REFERENCES documents (id) ON DELETE CASCADE,
    institution     TEXT    NOT NULL,
    -- A securities statement closes on its holdings date.
    closing_date    DATE    NOT NULL,
    -- These three are a card bill's only.
    due_date        DATE,
    currency        CHAR(3),
    total_due       NUMERIC,
    balanced        BOOLEAN NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('credit_card', 'deposit', 'securities')),
    period_start    DATE,
    -- When a card bill was paid, and the line that showed it (a deposit outflow, else a later bill's payment line);
    -- null for a bill that owes nothing, which is paid on its closing date. Derived, like transactions.parent_id.
    paid_on         DATE,
    paid_by         BIGINT,
    -- The numbers of the accounts it reports, sorted and joined by commas; a card bill's accounts, the bank's cards and
    -- points, have none.
    account_numbers TEXT    NOT NULL,
    -- The last day it lists every line of, when that is not its closing date (ADR 0026): a monthly securities
    -- statement's trades end with the month, while it closes a few days into the next. Null: its closing date.
    period_end      DATE,
    -- When the bank sent its e-mail (ADR 0026): of two statements of an account covering the same days, the one sent
    -- later stands. Null for an e-mail without a Date header, and for a statement stored before December 2026 whose
    -- document has not been parsed again.
    sent_at         TIMESTAMPTZ,
    -- A statement is the accounts it reports over its period, not its bank's only one of its kind that period. The same
    -- one uploaded as an e-mail and as a bare PDF hashes differently, and is still one.
    CONSTRAINT statements_identity_key
        UNIQUE NULLS NOT DISTINCT (institution, kind, account_numbers, period_start, closing_date),
    CONSTRAINT statements_card_bill_check
        CHECK (kind <> 'credit_card' OR (due_date IS NOT NULL AND currency IS NOT NULL AND total_due IS NOT NULL)),
    CONSTRAINT statements_period_end_check
        CHECK (period_end IS NULL OR period_start IS NOT NULL AND period_start <= period_end AND period_end <= closing_date)
);

-- The lines. Each has exactly one source: a statement; the record of an exchange's API, for money the owner sent there
-- or took out (ADR 0018); or the owner, for a fill.
--
-- A fill is the money that moved between two consecutive statement balances of an account in a unit with no line to
-- show it, once the reports that would show it are lost, as one line for the whole period, the way a passbook prints
-- one for what went unprinted.
CREATE TABLE transactions (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- Queries that read lines as statements report them (search, flows, a bill's lines, transfer candidates) join this,
    -- which leaves the other lines out.
    statement_id      BIGINT  REFERENCES statements (id) ON DELETE CASCADE,
    line_no           INTEGER NOT NULL,
    transaction_date  DATE    NOT NULL,
    posting_date      DATE,
    description       TEXT    NOT NULL,
    kind              TEXT    NOT NULL CHECK (kind IN (
        'purchase', 'foreign_transaction_fee', 'annual_fee', 'refund', 'rebate', 'payment', -- card lines
        'interest', 'fee', 'other',                                                        -- deposit lines
        'buy', 'sell',                                                                     -- trades
        'earn', 'adjust', 'redeem',                                                        -- points
        'fill')),                                                                          -- the owner's
    amount            NUMERIC NOT NULL,
    original_amount   NUMERIC,
    original_currency CHAR(3),
    country           CHAR(2),
    card_last4        TEXT,
    -- A line that adjusts another points at it: a foreign transaction fee, a refund, or a points redemption at the
    -- purchase it belongs to. One level only: a parent has no parent. Derived: worked out again from the lines whenever a
    -- statement is stored (ADR 0009).
    parent_id         BIGINT  REFERENCES transactions (id) ON DELETE SET NULL,
    account_id        BIGINT  NOT NULL REFERENCES accounts (id),
    memo              TEXT,
    counterparty      TEXT,
    -- The running balance after the line, when the statement prints one.
    balance           NUMERIC,
    -- Money that moved between two of the owner's lines, both pointing at each other (ADR 0016). Derived, like parent_id.
    counterpart_id    BIGINT  REFERENCES transactions (id) ON DELETE SET NULL,
    unit_id           BIGINT  NOT NULL REFERENCES units (id),
    -- The exchange's own id for its record, by which a later fetch finds it again.
    external_id       TEXT,
    UNIQUE (statement_id, line_no),
    CONSTRAINT transactions_external_id_key UNIQUE (account_id, external_id),
    CONSTRAINT transactions_source_check CHECK (num_nonnulls(statement_id, external_id) + (kind = 'fill')::int = 1)
);

CREATE INDEX transactions_transaction_date_idx ON transactions (transaction_date);
CREATE INDEX transactions_parent_id_idx ON transactions (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX transactions_counterpart_id_idx ON transactions (counterpart_id) WHERE counterpart_id IS NOT NULL;
-- An account's lines in one unit over a span of days, as gaps, balances by day, and fills look them up.
CREATE INDEX transactions_account_unit_date_idx ON transactions (account_id, unit_id, transaction_date);

ALTER TABLE statements
    ADD CONSTRAINT statements_paid_by_fkey FOREIGN KEY (paid_by) REFERENCES transactions (id) ON DELETE SET NULL;

-- A trade's money; its line holds the shares (ADR 0017).
CREATE TABLE trades (
    transaction_id BIGINT PRIMARY KEY REFERENCES transactions (id) ON DELETE CASCADE,
    -- The broker's category as printed: `集買`, `集賣`, ….
    category       TEXT    NOT NULL,
    price          NUMERIC NOT NULL,
    -- `價金`: the shares at the price.
    amount         NUMERIC NOT NULL,
    fee            NUMERIC NOT NULL,
    tax            NUMERIC NOT NULL,
    -- `應收付`: received positive, paid negative; zero for a buy paid in advance.
    net            NUMERIC NOT NULL,
    -- `預繳金`, for a buy paid in advance.
    prepaid        NUMERIC
);

-- Every figure a statement prints that its lines can be checked against (ADR 0021).
CREATE TABLE statement_checks (
    statement_id BIGINT  NOT NULL REFERENCES statements (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL,
    -- The statement's own label for the figure.
    name         TEXT    NOT NULL,
    -- The unit both are in, as the statement prints it; empty when it prints none.
    unit         TEXT    NOT NULL DEFAULT '',
    computed     NUMERIC NOT NULL,
    stated       NUMERIC NOT NULL,
    balanced     BOOLEAN NOT NULL,
    PRIMARY KEY (statement_id, position)
);

-- What an account held in one unit at the end of a day. A statement's are derived from it like its lines, so deleted
-- with it. The same day can have a balance from each of two statements, a closing and the next one's opening: continuity
-- compares them. One without a statement is a snapshot an exchange's API reported (ADR 0018) or the owner gave.
CREATE TABLE balances (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id   BIGINT  NOT NULL REFERENCES accounts (id),
    as_of        DATE    NOT NULL,
    -- Money held is positive. A liability's is what is owed, as printed (ADR 0022).
    amount       NUMERIC NOT NULL,
    statement_id BIGINT  REFERENCES statements (id) ON DELETE CASCADE,
    unit_id      BIGINT  NOT NULL REFERENCES units (id)
);

CREATE INDEX balances_account_idx ON balances (account_id, unit_id, as_of);
CREATE UNIQUE INDEX balances_statement_key ON balances (statement_id, account_id, unit_id, as_of)
    WHERE statement_id IS NOT NULL;
-- One snapshot per account, unit, and day: a later one on the same day replaces that day's.
CREATE UNIQUE INDEX balances_snapshot_key ON balances (account_id, unit_id, as_of) WHERE statement_id IS NULL;

-- What a source says a whole account is worth on a day, in the unit it says it in. Any source may report one; an
-- account's worth falls back on it when some unit it holds has none (ADR 0018).
CREATE TABLE valuations (
    account_id BIGINT  NOT NULL REFERENCES accounts (id),
    as_of      DATE    NOT NULL,
    amount     NUMERIC NOT NULL,
    unit_id    BIGINT  NOT NULL REFERENCES units (id),
    PRIMARY KEY (account_id, as_of)
);

-- What a source says will lapse: an amount of a unit, by a date, as printed (ADR 0019). A statement's go with it; the
-- owner's have none.
CREATE TABLE expiries (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id   BIGINT  NOT NULL REFERENCES accounts (id),
    unit_id      BIGINT  NOT NULL REFERENCES units (id),
    amount       NUMERIC NOT NULL,
    lapses_by    DATE    NOT NULL,
    statement_id BIGINT  REFERENCES statements (id) ON DELETE CASCADE
);

CREATE INDEX expiries_account_idx ON expiries (account_id, unit_id);

-- What a unit was worth, from any source: `amount` of the unit was worth `quote_amount` of the quote unit, both as the
-- source gives them (ADR 0004), at `as_of`: when the price held, not when it was stored.
CREATE TABLE prices (
    unit_id       BIGINT      NOT NULL REFERENCES units (id),
    as_of         TIMESTAMPTZ NOT NULL,
    amount        NUMERIC     NOT NULL CHECK (amount > 0),
    -- Always money.
    quote_unit_id BIGINT      NOT NULL REFERENCES units (id),
    quote_amount  NUMERIC     NOT NULL CHECK (quote_amount >= 0),
    -- Where it came from, for showing it and for clearing the owner's; never which price counts.
    source        TEXT        NOT NULL
        CHECK (source IN ('fawaz', 'twse', 'tpex', 'max', 'binance', 'bitget', 'owner')),
    -- Withdrawing the owner's price keeps it: what a unit was worth on a day stays known. It no longer counts as the
    -- unit's newest; a price the owner gives again the same day counts once more.
    withdrawn_at  TIMESTAMPTZ,
    CHECK (quote_unit_id <> unit_id)
);

-- One per unit, source, and day in Taipei: a later one the same day replaces it.
CREATE UNIQUE INDEX prices_daily_key ON prices (unit_id, source, ((as_of AT TIME ZONE 'Asia/Taipei')::date));
CREATE INDEX prices_newest_idx ON prices (unit_id, as_of DESC);

-- How far each exchange's deposits and withdrawals have been read (ADR 0018): a fetch reads the span from here a month
-- on, up to now, and moves it on past what has settled. None yet means two years back.
CREATE TABLE exchange_cursors (
    institution TEXT PRIMARY KEY,
    read_from   TIMESTAMPTZ NOT NULL
);

-- The owner's names for whom money goes to or comes from: a landlord's account as `房東`. Keyed by the counterparty as
-- the bank prints it, since a bank prints the same one the same way every time. Nothing needs a name: it only shows,
-- and finds, the lines of that counterparty.
CREATE TABLE payees (
    counterparty TEXT PRIMARY KEY,
    name         TEXT        NOT NULL CHECK (name <> ''),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- What needs the owner, told once (internal/notify): an autopay that may not cover the card bills it is to take, a
-- document whose statement does not add up or that failed, an account whose balances do not join up or whose source has
-- gone quiet, points about to lapse. Worked out again from the ledger whenever it may have changed.
CREATE TABLE notifications (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind        TEXT        NOT NULL CHECK (kind IN ('shortfall', 'document', 'gap', 'overdue', 'lapsing')),
    -- Names the situation: while it lasts it is raised once, and a new one is news.
    key         TEXT        NOT NULL UNIQUE,
    account_id  BIGINT      REFERENCES accounts (id),
    -- A document is deleted once it holds nothing of the ledger; what it was stays in `facts`.
    document_id BIGINT      REFERENCES documents (id) ON DELETE SET NULL,
    -- What was so, as the API shows it.
    facts       JSONB       NOT NULL,
    raised_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at     TIMESTAMPTZ,
    -- The owner said it is dealt with: for what Finchie cannot see, such as money moved in after the newest statement.
    handled_at  TIMESTAMPTZ,
    -- It stopped being so.
    resolved_at TIMESTAMPTZ
);

CREATE INDEX notifications_open ON notifications (raised_at DESC) WHERE resolved_at IS NULL;

-- Web Push (internal/push). The VAPID key pair the backend signs its pushes with is made at its first start and kept: a
-- device's subscription is tied to the public key it subscribed with, so a new pair would silence every device.
CREATE TABLE push_keys (
    only_one    BOOLEAN     PRIMARY KEY DEFAULT true CHECK (only_one),
    public_key  TEXT        NOT NULL,
    private_key TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Each device that asked for pushes: where its push service takes them, and the keys they are encrypted to. A push
-- service answering that one is gone removes it.
CREATE TABLE push_subscriptions (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    endpoint   TEXT        NOT NULL UNIQUE,
    p256dh     TEXT        NOT NULL,
    auth       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A line's amount as the owner sees it (ADR 0013): money out negative. A card bill prints a purchase positive, as owed,
-- so its lines turn sign; every other source prints money out negative already. One definition, which every query that
-- shows or adds up flows calls.
-- +goose StatementBegin
CREATE FUNCTION owner_flow(account_kind TEXT, amount NUMERIC) RETURNS NUMERIC
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE WHEN account_kind = 'credit_card' THEN -amount ELSE amount END;
-- +goose StatementEnd

-- The search filters every view of the lines applies alike (SearchTransactions, TransactionTotals, KindTotals): one
-- definition, so the list, its totals, and its facets never disagree. A NULL filter matches everything. The kind filter
-- and the account picker's are each query's own: the totals turn them into flags, and each facet leaves out its own.
--
-- STABLE, as concat_ws is: called IMMUTABLE, Postgres would not inline it, and would call it for every line in scope.
-- +goose StatementBegin
CREATE FUNCTION line_matches(
    transaction_date DATE, closing_date DATE, original_currency TEXT, country TEXT, account_kind TEXT,
    counterpart_id BIGINT, kind TEXT, description TEXT, memo TEXT, counterparty TEXT, payee TEXT,
    from_date DATE, to_date DATE, closing_from DATE, closing_to DATE, overseas BOOLEAN,
    of_account_kind TEXT, hide_transfers BOOLEAN, query TEXT
) RETURNS BOOLEAN
    LANGUAGE sql STABLE PARALLEL SAFE
    RETURN (from_date IS NULL OR transaction_date >= from_date)
        AND (to_date IS NULL OR transaction_date <= to_date)
        AND (closing_from IS NULL OR closing_date >= closing_from)
        AND (closing_to IS NULL OR closing_date <= closing_to)
        AND (NOT overseas OR original_currency IS NOT NULL OR country <> 'TW')
        AND (of_account_kind IS NULL OR account_kind = of_account_kind)
        -- A transfer between the owner's lines, or a card bill's payment line, is neither spent nor
        -- received (ADR 0016).
        AND (NOT hide_transfers OR (counterpart_id IS NULL AND kind <> 'payment'))
        AND (query IS NULL OR strpos(lower(concat_ws(' ', description, memo, counterparty, payee)), lower(query)) > 0);
-- +goose StatementEnd

-- A unit's newest price at a moment, from any source (ADR 0020, ADR 0023): `unit_amount` of the unit is worth
-- `twd_amount` of NT$, through its quote unit's own newest price at that moment when that one is in NT$: one step, never
-- a chain; otherwise the NT$ columns are null. A price the owner withdrew counts before it was withdrawn. NT$ is worth
-- itself, with no price of its own. Without a moment, the newest.
--
-- Net worth and the investments call it for every day, account, and unit, so it has to find its prices by the index on
-- (unit_id, as_of): no CTE that two parts read, which Postgres builds in full on each call, and the moment as a bound of
-- the index, which `at IS NULL OR as_of <= at` is not.
-- +goose StatementBegin
CREATE FUNCTION price_at(of_unit BIGINT, at TIMESTAMPTZ)
    RETURNS TABLE (as_of TIMESTAMPTZ, source TEXT, quote TEXT, amount NUMERIC, quote_amount NUMERIC,
                   unit_amount NUMERIC, twd_amount NUMERIC)
    LANGUAGE sql STABLE PARALLEL SAFE
AS $$
    SELECT n.as_of, n.source, q.symbol, n.amount, n.quote_amount,
           CASE WHEN q.symbol = 'TWD' THEN n.amount WHEN qq.symbol = 'TWD' THEN n.amount * qq.amount END,
           CASE WHEN q.symbol = 'TWD' THEN n.quote_amount WHEN qq.symbol = 'TWD' THEN n.quote_amount * qq.quote_amount END
    FROM (
        SELECT p.as_of, p.source, p.amount, p.quote_unit_id, p.quote_amount
        FROM prices p
        WHERE p.unit_id = of_unit
          AND p.as_of <= coalesce(at, 'infinity'::timestamptz)
          AND (p.withdrawn_at IS NULL OR (at IS NOT NULL AND p.withdrawn_at > at))
        ORDER BY p.as_of DESC, p.source
        LIMIT 1
    ) n
    JOIN units q ON q.id = n.quote_unit_id
    LEFT JOIN LATERAL (
        SELECT p.amount, p.quote_amount, u.symbol
        FROM prices p
        JOIN units u ON u.id = p.quote_unit_id
        WHERE p.unit_id = n.quote_unit_id
          AND p.as_of <= coalesce(at, 'infinity'::timestamptz)
          AND (p.withdrawn_at IS NULL OR (at IS NOT NULL AND p.withdrawn_at > at))
        ORDER BY p.as_of DESC, p.source
        LIMIT 1
    ) qq ON true
    UNION ALL
    SELECT NULL, NULL, u.symbol, 1, 1, 1, 1
    FROM units u
    WHERE u.id = of_unit AND u.kind = 'money' AND u.symbol = 'TWD'
$$;
-- +goose StatementEnd

-- Each unit's newest price, whatever its source, and what it comes to in NT$, as price_at says.
CREATE VIEW newest_prices AS
SELECT u.id AS unit_id, p.as_of::timestamptz AS as_of, p.source::text AS source, p.quote::text AS quote,
       p.amount::numeric AS amount, p.quote_amount::numeric AS quote_amount, p.unit_amount::numeric AS unit_amount,
       p.twd_amount::numeric AS twd_amount
FROM units u
CROSS JOIN LATERAL price_at(u.id, NULL) AS p(as_of, source, quote, amount, quote_amount, unit_amount, twd_amount);

-- Each statement balance of an account in a unit with the one before it, and what moved between them.
CREATE VIEW balance_steps AS
SELECT b.account_id, b.unit_id, b.statement_id,
       lag(b.as_of) OVER w AS from_date, b.as_of AS to_date,
       b.amount - lag(b.amount) OVER w AS moved
FROM balances b
WHERE b.statement_id IS NOT NULL
WINDOW w AS (PARTITION BY b.account_id, b.unit_id ORDER BY b.as_of, b.id);

-- The lines that count: every line, but a fill only while the other lines between the two balances it falls between still
-- leave exactly its amount unseen. A statement found later claims its own days: the fill counts for nothing, nothing is
-- counted twice, and the days before and after it show as gaps again rather than staying filled, so the owner sees each
-- amount they accept and a balance misread later never hides behind a fill. A fill set aside is kept, not deleted, so a
-- statement that fails to parse for a while does not take the owner's fill and memo with it. Queries that add up an
-- account's lines read this, not transactions. (t.* is expanded when the view is made: a column added to transactions
-- later needs the view made again.)
CREATE VIEW counted_lines AS
SELECT t.*
FROM transactions t
WHERE t.kind <> 'fill' OR EXISTS (
    SELECT 1
    FROM balance_steps s
    WHERE s.account_id = t.account_id AND s.unit_id = t.unit_id
      AND s.from_date < t.transaction_date AND t.transaction_date <= s.to_date
      AND s.moved - coalesce((SELECT sum(o.amount)
                              FROM transactions o
                              WHERE o.account_id = s.account_id AND o.unit_id = s.unit_id AND o.kind <> 'fill'
                                AND o.transaction_date > s.from_date AND o.transaction_date <= s.to_date), 0) = t.amount);

-- NT$, which every worth is in.
INSERT INTO units (kind, symbol) VALUES ('money', 'TWD');

-- The owner's word that a point of these card programs is worth NT$1, as of long before any bill, so that any later price
-- takes over (ADR 0020). The symbols are the ones the bills print.
INSERT INTO units (kind, symbol)
VALUES ('points', '小樹點(信用卡)'), ('points', 'e point'), ('points', '台新Point(信用卡)');

INSERT INTO prices (unit_id, as_of, amount, quote_unit_id, quote_amount, source)
SELECT u.id, '2000-01-01 00:00+08', 1, twd.id, 1, 'owner'
FROM units u
JOIN units twd ON twd.kind = 'money' AND twd.symbol = 'TWD'
WHERE u.kind = 'points';

-- +goose Down
-- Nothing comes before it.
