import { useEffect, useState } from "react";
import type { CatalogReader } from "@/foundation/lib/catalog-api";
import {
  type AppHost,
  type PanelTarget,
  validId,
} from "@/foundation/lib/plugin-host";
import { type Release, reduceError, useCatalog } from "./model";
import type { Job, Resource, Trace } from "./runtime";

type Detail = Exclude<PanelTarget, { kind: "draft" | "home" }>;
export type MetadataTarget =
  | Detail
  | { kind: "jobs" | "resources" }
  | { kind: "releases"; workflow_id: string };
type Row = Job | Release | Resource;
async function read(
  api: CatalogReader,
  target: MetadataTarget,
): Promise<Row[]> {
  switch (target.kind) {
    case "resources":
      return api.list<Resource>("list_resources");
    case "jobs":
      return api.list<Job>("list_jobs");
    case "releases":
      return api.list<Release>("list_workflow_releases", {
        workflow_id: target.workflow_id,
      });
    case "release":
      return [
        await api.call<Release>("get_workflow_release", {
          version_id: target.version_id,
        }),
      ];
    case "job":
      return [await api.call<Job>("get_job", { job_id: target.job_id })];
    case "resource":
      return [
        await api.call<Resource>("get_resource", {
          resource_id: target.resource_id,
        }),
      ];
  }
}
function reference(row: Row): [Detail, string] {
  if ("resource_id" in row)
    return [
      { kind: "resource", resource_id: row.resource_id },
      row.resource_id,
    ];
  if ("job_id" in row) return [{ kind: "job", job_id: row.job_id }, row.job_id];
  return [{ kind: "release", version_id: row.version_id }, row.version_id];
}

// Fixed releases and runtime objects are metadata views. No media download,
// job mutation, or implicit navigation from a release to a live draft.
export function Metadata({
  target,
  host,
}: {
  target: MetadataTarget;
  host: AppHost;
}) {
  const { api, tr, run, busy } = useCatalog();
  const [rows, setRows] = useState<Row[]>();
  const [failure, setFailure] = useState<unknown>();
  const [lineage, setLineage] = useState<Trace>();
  useEffect(() => {
    let active = true;
    read(api, target)
      .then((items) => {
        if (active) setRows(items);
      })
      .catch((e) => {
        if (active) setFailure(e);
      });
    return () => {
      active = false;
    };
  }, [target, api]);
  const title =
    target.kind === "job" || target.kind === "jobs"
      ? "runtime.history"
      : target.kind === "resource" || target.kind === "resources"
        ? "catalog.resources"
        : "catalog.releases";
  const list =
    target.kind === "jobs" ||
    target.kind === "resources" ||
    target.kind === "releases";
  function link(to: Detail, label: string) {
    return host.actions.includes(to.kind + ".get") ? (
      <button
        type="button"
        className="wf-outline"
        onClick={() => host.onNavigate(to)}
      >
        {label}
      </button>
    ) : (
      <code>{label}</code>
    );
  }
  const resource = (id: string) =>
    link({ kind: "resource", resource_id: id }, id);
  return (
    <section className="wf-page wf-releases">
      <h1>{tr(title)}</h1>
      {failure ? (
        <p role="alert">{reduceError(failure, tr)}</p>
      ) : !rows ? (
        <p>{tr("catalog.loading")}</p>
      ) : rows.length === 0 ? (
        <p>{tr("catalog.noItemsYet")}</p>
      ) : null}
      {rows?.map((row) => {
        const [to, id] = reference(row);
        return (
          <article className="wf-sheet" key={id}>
            <h2>{list ? link(to, row.name || id) : row.name || id}</h2>
            <small>{id}</small>
            {"resource_id" in row ? (
              <>
                <p>
                  {row.mime_type} · {row.width} × {row.height}
                </p>
                {row.evidence_kind === "worker_generated" && (
                  <strong>{tr("runtime.workerGenerated")}</strong>
                )}
                {row.evidence_kind === "user_selection" && (
                  <strong>{tr("runtime.userSelection")}</strong>
                )}
                {!list && row.job_id && validId(row.job_id) && (
                  <p>
                    {tr("runtime.sourceJob")} ·{" "}
                    {link({ kind: "job", job_id: row.job_id }, row.job_id)}
                  </p>
                )}
                {!list && <code>{row.sha256}</code>}
                {!list && host.actions.includes("resource.trace") && (
                  <button
                    type="button"
                    className="wf-outline"
                    disabled={busy}
                    onClick={() =>
                      void run(async () => {
                        setLineage(
                          await api.call<Trace>("trace_resource", {
                            resource_id: id,
                          }),
                        );
                      })
                    }
                  >
                    {tr("runtime.lineage")}
                  </button>
                )}
              </>
            ) : "job_id" in row ? (
              <>
                <p>
                  {tr("runtime." + row.status)} · {row.created_at}
                </p>
                {!list && (
                  <>
                    {validId(row.version_id) &&
                      link(
                        { kind: "release", version_id: row.version_id },
                        tr("catalog.sourceVersion"),
                      )}
                    {row.steps?.map((step) => (
                      <p key={step.node_key}>
                        {step.node_key} · {step.capability} ·{" "}
                        {tr("runtime." + step.status)}
                      </p>
                    ))}
                    {Object.entries(row.outputs ?? {}).map(([port, id]) => (
                      <div key={port}>
                        {port} · {resource(id)}
                      </div>
                    ))}
                  </>
                )}
              </>
            ) : (
              <>
                <p>
                  {tr("catalog.revision") + row.revision} ·{" "}
                  {tr(
                    row.status === "published"
                      ? "catalog.published"
                      : "catalog.retired",
                  )}{" "}
                  · {row.created_at}
                </p>
                {!list && (
                  <>
                    <code>{row.digest}</code>
                    {row.plan?.nodes.map((step) => (
                      <p key={step.key}>
                        {step.key} · {step.capability} · {step.binding}
                      </p>
                    ))}
                  </>
                )}
              </>
            )}
          </article>
        );
      })}
      {lineage && (
        <>
          {!lineage.edges.length && <p>{tr("runtime.noEdges")}</p>}
          {lineage.edges.map((edge, index) => (
            <div className="wf-sheet" key={index}>
              <div>
                {edge.input_port} · {resource(edge.input_resource_id)}
              </div>
              {link({ kind: "job", job_id: edge.job_id }, edge.node_key)}
              <div>
                {edge.output_port} · {resource(edge.output_resource_id)}
              </div>
            </div>
          ))}
          {lineage.truncated && <p>{tr("runtime.truncated")}</p>}
        </>
      )}
    </section>
  );
}
