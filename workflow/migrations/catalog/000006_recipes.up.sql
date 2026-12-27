-- A private capability key names one immutable signature. A retired
-- implementation cannot be silently replaced under a previously used key.
CREATE TABLE catalog_capabilities (
    owner text NOT NULL,
    key text NOT NULL,
    definition_id uuid NOT NULL,
    binding text NOT NULL CHECK (binding LIKE 'pull:%'),
    ports text[] NOT NULL CHECK (cardinality(ports) BETWEEN 1 AND 32),
    retired_at timestamptz,
    PRIMARY KEY (owner,key),
    FOREIGN KEY (owner,definition_id) REFERENCES catalog_definitions (owner,definition_id)
);

-- The release owns its immutable graph. A recipe cannot diverge from
-- this graph and is usable only while both entries remain active.
CREATE TABLE catalog_recipes (
    owner text NOT NULL,
    recipe_id uuid NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 150),
    version_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz,
    PRIMARY KEY (owner,recipe_id),
    FOREIGN KEY (owner,version_id) REFERENCES catalog_releases (owner,version_id)
);
CREATE UNIQUE INDEX catalog_recipe_per_version ON catalog_recipes (owner,version_id)
    WHERE retired_at IS NULL;
