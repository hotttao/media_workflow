ALTER TABLE catalog_capabilities ADD COLUMN video_definition_id uuid,
 ADD FOREIGN KEY(owner,video_definition_id) REFERENCES catalog_definitions(owner,definition_id);
ALTER TABLE catalog_resources DROP CONSTRAINT catalog_resources_content_check,
 ADD CONSTRAINT catalog_resources_content_check CHECK (octet_length(content) BETWEEN 1 AND 33554432);
CREATE TABLE catalog_video_parts(
 owner text NOT NULL, job_id uuid NOT NULL, operation_id uuid NOT NULL, lease_id uuid NOT NULL,
 part integer NOT NULL CHECK (part BETWEEN 0 AND 63),
 content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 524288),
 PRIMARY KEY(owner,job_id,operation_id,lease_id,part),
 FOREIGN KEY(owner,job_id) REFERENCES catalog_jobs(owner,job_id)
);
