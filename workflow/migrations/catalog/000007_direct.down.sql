-- Downgrade refuses to discard video registrations, staged bytes or large resources.
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM catalog_capabilities WHERE video_definition_id IS NOT NULL)
 OR EXISTS (SELECT 1 FROM catalog_video_parts)
 OR EXISTS (SELECT 1 FROM catalog_jobs WHERE state->>'direct'='true')
 THEN RAISE EXCEPTION 'direct workflow data still in use'; END IF;
END $$;
ALTER TABLE catalog_resources DROP CONSTRAINT catalog_resources_content_check,
 ADD CONSTRAINT catalog_resources_content_check CHECK (octet_length(content) BETWEEN 1 AND 4194304);
DROP TABLE catalog_video_parts;
ALTER TABLE catalog_capabilities DROP COLUMN video_definition_id;
