-- Plain permalink public key for content items.
--
-- The plain /?p=<key> permalink must not expose the content table's ULID primary
-- key. New content receives an 18-character random letters-and-digits key when it is
-- created. This change set adds the column, gives every existing row a random key,
-- and indexes the site-scoped lookup used when resolving ?p=<key>.

ALTER TABLE content_items ADD COLUMN public_id VARCHAR(18) NOT NULL DEFAULT '';

UPDATE content_items
SET public_id = lower(hex(randomblob(9)))
WHERE public_id = '';

CREATE INDEX contentitem_site_id_public_id
    ON content_items (site_id, public_id);
