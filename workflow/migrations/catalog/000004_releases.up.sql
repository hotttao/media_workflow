-- A release survives draft deletion and field changes. The plan owns all
-- descriptor bytes required to interpret its references.
CREATE TABLE catalog_releases (
    owner text NOT NULL,
    version_id uuid NOT NULL,
    workflow_id uuid NOT NULL,
    name text NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    status text NOT NULL CHECK (status IN ('published', 'retired')),
    plan jsonb NOT NULL CHECK (jsonb_typeof(plan -> 'nodes') IS NOT DISTINCT FROM 'array'),
    digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz,
    PRIMARY KEY (owner, version_id),
    CHECK ((status = 'retired') = (retired_at IS NOT NULL))
);
CREATE INDEX catalog_release_history ON catalog_releases (owner, workflow_id, version_id);
CREATE UNIQUE INDEX catalog_active_revision ON catalog_releases (owner, workflow_id, revision)
    WHERE status = 'published';
