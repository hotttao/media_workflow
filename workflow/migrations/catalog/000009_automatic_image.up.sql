ALTER TABLE catalog_capabilities
    ADD COLUMN automatic_image boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT catalog_automatic_image_signature CHECK (
        NOT automatic_image OR (
            NOT interactive_image AND video_definition_id IS NULL AND ports = ARRAY['images']::text[]
        )
    );
