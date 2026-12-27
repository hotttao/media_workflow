CREATE TABLE catalog_definitions (
    owner text NOT NULL,
    definition_id uuid NOT NULL,
    key text NOT NULL CHECK (char_length(key) BETWEEN 1 AND 128),
    root_message text NOT NULL CHECK (char_length(root_message) BETWEEN 1 AND 1024),
    descriptor_set bytea NOT NULL CHECK (octet_length(descriptor_set) BETWEEN 1 AND 262144),
    digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    PRIMARY KEY (owner, definition_id),
    UNIQUE (owner, key)
);
