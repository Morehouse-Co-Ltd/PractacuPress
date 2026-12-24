DROP INDEX IF EXISTS contentitem_site_id_numeric_id;
ALTER TABLE content_items DROP COLUMN IF EXISTS numeric_id;
