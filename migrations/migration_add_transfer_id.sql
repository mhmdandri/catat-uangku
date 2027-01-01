ALTER TABLE transactions ADD COLUMN IF NOT EXISTS transfer_id UUID;
CREATE INDEX IF NOT EXISTS idx_transactions_transfer_id ON transactions(transfer_id) WHERE transfer_id IS NOT NULL;

-- Backfill transfer_id untuk pasangan transfer lama (Transfer Out <-> Transfer In) yang belum memiliki transfer_id.
WITH paired AS (
    SELECT DISTINCT ON (e.id)
        e.id AS expense_id,
        i.id AS income_id,
        uuid_generate_v4() AS new_transfer_id
    FROM transactions e
    JOIN transactions i
      ON i.is_transfer = TRUE
     AND i.transfer_id IS NULL
     AND i.type = 'income'
     AND i.created_by_user_id = e.created_by_user_id
     AND i.total_amount = e.total_amount
     AND ABS(EXTRACT(EPOCH FROM (e.date - i.date))) <= 2
     AND ABS(EXTRACT(EPOCH FROM (e.created_at - i.created_at))) <= 10
     AND LOWER(TRIM(REGEXP_REPLACE(e.title, '\s*\(Transfer (Out|In)\)\s*$', '', 'i')))
       = LOWER(TRIM(REGEXP_REPLACE(i.title, '\s*\(Transfer (Out|In)\)\s*$', '', 'i')))
    WHERE e.is_transfer = TRUE
      AND e.transfer_id IS NULL
      AND e.type = 'expense'
    ORDER BY e.id, ABS(EXTRACT(EPOCH FROM (e.created_at - i.created_at))) ASC
),
dedup_paired AS (
    SELECT DISTINCT ON (income_id)
        expense_id,
        income_id,
        new_transfer_id
    FROM paired
    ORDER BY income_id, expense_id
)
UPDATE transactions t
SET transfer_id = p.new_transfer_id
FROM dedup_paired p
WHERE t.id IN (p.expense_id, p.income_id)
  AND t.transfer_id IS NULL;
