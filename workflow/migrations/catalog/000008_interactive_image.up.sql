-- An interactive image uses the registered declaration for both references and output.
ALTER TABLE catalog_capabilities
    ADD COLUMN interactive_image boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT catalog_interactive_image_signature CHECK (
        NOT interactive_image OR (video_definition_id IS NULL AND ports = ARRAY['images']::text[])
    );
