DROP INDEX IF EXISTS contentitem_site_id_public_id;
ALTER TABLE content_items DROP COLUMN IF EXISTS public_id;
