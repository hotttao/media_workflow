-- Retired signatures still describe jobs admitted under the original contract.
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM catalog_capabilities WHERE interactive_image)
       OR EXISTS (SELECT 1 FROM catalog_jobs WHERE snapshot @> '{"nodes":[{"interactive_image":true}]}'::jsonb)
       OR EXISTS (SELECT 1 FROM catalog_resources WHERE metadata->>'evidence_kind'='user_selection')
    THEN RAISE EXCEPTION 'interactive image data still in use'; END IF;
END $$;
ALTER TABLE catalog_capabilities DROP COLUMN interactive_image;
