CREATE TABLE catalog_jobs (
    owner text NOT NULL,
    job_id uuid NOT NULL,
    version_id uuid,
    snapshot jsonb NOT NULL,
    state jsonb NOT NULL,
    binding text NOT NULL,
    lease_id uuid,
    expires_at timestamptz,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (owner,job_id),
    FOREIGN KEY (owner,version_id) REFERENCES catalog_releases (owner,version_id),
    CHECK ((lease_id IS NULL) = (expires_at IS NULL))
);
CREATE INDEX catalog_job_queue ON catalog_jobs (binding, changed_at) WHERE binding <> '';
CREATE INDEX catalog_job_versions ON catalog_jobs (owner,version_id,job_id);

CREATE TABLE catalog_resources (
    owner text NOT NULL,
    resource_id uuid NOT NULL,
    definition_id uuid NOT NULL,
    job_id uuid,
    node_key text,
    port text,
    metadata jsonb NOT NULL,
    content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 4194304),
    PRIMARY KEY (owner,resource_id),
    FOREIGN KEY (owner,definition_id) REFERENCES catalog_definitions (owner,definition_id),
    FOREIGN KEY (owner,job_id) REFERENCES catalog_jobs (owner,job_id),
    UNIQUE (owner,job_id,node_key,port),
    CHECK ((job_id IS NULL) = (node_key IS NULL) AND (job_id IS NULL) = (port IS NULL))
);
CREATE INDEX catalog_resource_types ON catalog_resources (owner,definition_id,resource_id);

CREATE TABLE catalog_resource_refs (
    owner text NOT NULL,
    reference text NOT NULL,
    resource_id uuid NOT NULL,
    PRIMARY KEY (owner,reference),
    FOREIGN KEY (owner,resource_id) REFERENCES catalog_resources (owner,resource_id)
);

CREATE TABLE catalog_edges (
    owner text NOT NULL,
    job_id uuid NOT NULL,
    node_key text NOT NULL,
    input_port text NOT NULL,
    input_resource_id uuid NOT NULL,
    output_port text NOT NULL,
    output_resource_id uuid NOT NULL,
    PRIMARY KEY (owner,job_id,node_key,input_port,output_port),
    FOREIGN KEY (owner,input_resource_id) REFERENCES catalog_resources (owner,resource_id),
    FOREIGN KEY (owner,output_resource_id) REFERENCES catalog_resources (owner,resource_id),
    FOREIGN KEY (owner,job_id,node_key,output_port) REFERENCES catalog_resources (owner,job_id,node_key,port),
    CHECK (input_resource_id <> output_resource_id)
);
CREATE INDEX catalog_inputs ON catalog_edges (owner,input_resource_id);
CREATE INDEX catalog_outputs ON catalog_edges (owner,output_resource_id);
