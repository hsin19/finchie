-- +goose Up

-- The last day a statement lists every line of, when it is not its closing date (ADR 0026): a monthly
-- securities statement's trades end with the month, while it closes on its holdings date, a few days into
-- the next. Null: its period ends on its closing date.
ALTER TABLE statements
    ADD COLUMN period_end DATE,
    ADD CONSTRAINT statements_period_end_check
        CHECK (period_end IS NULL OR period_start IS NOT NULL AND period_start <= period_end AND period_end <= closing_date);

-- Every securities statement stored so far is Shin Kong Securities' monthly statement, its period a month.
UPDATE statements
SET period_end = (date_trunc('month', period_start) + '1 month - 1 day'::interval)::date
WHERE kind = 'securities';

-- +goose Down
ALTER TABLE statements DROP COLUMN period_end;
