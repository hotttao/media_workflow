-- Preserve the distinction between automatic and human-selected deliveries.
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM catalog_capabilities WHERE automatic_image)
       OR EXISTS (SELECT 1 FROM catalog_jobs WHERE snapshot @> '{"nodes":[{"automatic_image":true}]}'::jsonb)
       OR EXISTS (SELECT 1 FROM catalog_resources WHERE metadata->>'evidence_kind'='worker_generated')
    THEN RAISE EXCEPTION 'automatic image data still in use'; END IF;
END $$;
ALTER TABLE catalog_capabilities DROP COLUMN automatic_image;
