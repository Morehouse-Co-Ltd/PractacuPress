-- Random decimal public key for the numeric /archives/<id> permalink.
-- See the SQLite change set for the rationale.

ALTER TABLE content_items ADD COLUMN numeric_id VARCHAR(8) NOT NULL DEFAULT '';

UPDATE content_items
SET numeric_id = CAST(FLOOR(10000000 + RAND() * 90000000) AS CHAR)
WHERE numeric_id = '';

CREATE INDEX contentitem_site_id_numeric_id
    ON content_items (site_id, numeric_id);
