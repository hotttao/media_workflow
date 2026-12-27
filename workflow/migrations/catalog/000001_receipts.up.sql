CREATE TABLE catalog_receipts (
    owner text NOT NULL,
    tool text NOT NULL,
    request_key text NOT NULL,
    digest text NOT NULL,
    result jsonb NOT NULL,
    PRIMARY KEY (owner, tool, request_key)
);
