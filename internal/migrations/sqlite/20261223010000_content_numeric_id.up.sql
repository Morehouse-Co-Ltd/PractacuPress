-- Random decimal public key for the numeric /archives/<id> permalink.
--
-- Numeric permalinks used the content table's opaque ULID before this change set.
-- New content receives an eight-digit random letters-free key at creation. Backfill
-- existing rows and index the site-scoped lookup used while resolving the path.

ALTER TABLE content_items ADD COLUMN numeric_id VARCHAR(8) NOT NULL DEFAULT '';

UPDATE content_items
SET numeric_id = CAST(10000000 + (abs(random()) % 90000000) AS TEXT)
WHERE numeric_id = '';

CREATE INDEX contentitem_site_id_numeric_id
    ON content_items (site_id, numeric_id);
