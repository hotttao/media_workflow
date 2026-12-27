CREATE TABLE catalog_workflows (
    owner text NOT NULL,
    workflow_id uuid NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 150),
    revision bigint NOT NULL CHECK (revision > 0),
    draft jsonb NOT NULL CHECK (jsonb_typeof(draft -> 'nodes') IS NOT DISTINCT FROM 'array'),
    PRIMARY KEY (owner, workflow_id)
);

CREATE TABLE catalog_field_refs (
    owner text NOT NULL,
    workflow_id uuid NOT NULL,
    definition_id uuid NOT NULL,
    node_key text NOT NULL CHECK (char_length(node_key) BETWEEN 1 AND 128),
    port text NOT NULL CHECK (char_length(port) BETWEEN 1 AND 128),
    path integer[] NOT NULL CHECK (
        cardinality(path) <= 16 AND array_position(path, NULL) IS NULL AND 0 < ALL(path)
    ),
    kind text NOT NULL CHECK (kind IN ('draft', 'publishing', 'executable')),
    FOREIGN KEY (owner, workflow_id) REFERENCES catalog_workflows (owner, workflow_id),
    FOREIGN KEY (owner, definition_id) REFERENCES catalog_definitions (owner, definition_id)
);

CREATE UNIQUE INDEX catalog_draft_ports ON catalog_field_refs (owner, workflow_id, node_key, port)
    WHERE kind = 'draft';
CREATE INDEX catalog_refs_by_workflow ON catalog_field_refs (owner, workflow_id, kind);
CREATE INDEX catalog_refs_by_definition ON catalog_field_refs (owner, definition_id);
