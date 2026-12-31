import { Archive, Send } from "lucide-react";
import { useEffect, useState } from "react";
import { canWrite } from "@/foundation/lib/catalog-api";
import { RegisterRecipe } from "./library";
import { type Draft, type Release, reduceError, useCatalog } from "./model";

export function Publish({ draft, dirty }: { draft: Draft; dirty: boolean }) {
  const { api, run, tr, session, busy, notify, open } = useCatalog();
  if (!draft.revision || !canWrite(session, "publish_workflow")) return null;
  function publish() {
    void run(async () => {
      const released = await api.call<Release>(
        "publish_workflow",
        { workflow_id: draft.workflow_id, expected_revision: draft.revision },
        true,
      );
      open({ kind: "releases", id: draft.workflow_id });
      notify(
        tr("catalog.published") +
          " · " +
          released.name +
          " · " +
          released.version_id.slice(0, 8),
      );
    });
  }
  return (
    <button
      className="wf-outline"
      type="button"
      disabled={busy || dirty}
      title={dirty ? tr("catalog.saveFirst") : tr("catalog.publish")}
      onClick={publish}
    >
      <Send />
      {tr("catalog.publish")}
    </button>
  );
}

export function ReleaseHistory({ id }: { id: string }) {
  const { api, session, tr, run, notify, open, busy, drafts } = useCatalog();
  const [releases, setReleases] = useState<Release[]>();
  const [failure, setFailure] = useState<unknown>();
  const [details, setDetails] = useState<Release>();
  useEffect(() => {
    let ignore = false;
    api
      .list<Release>("list_workflow_releases", id ? { workflow_id: id } : {})
      .then((rows) => {
        if (!ignore)
          setReleases(
            rows.sort(
              (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at),
            ),
          );
      })
      .catch((err) => {
        if (!ignore) setFailure(err);
      });
    return () => {
      ignore = true;
    };
  }, [api, id]);
  function retire(row: Release) {
    if (
      !window.confirm(
        tr("catalog.confirmRetire") + "\n" + row.name + " · " + row.version_id,
      )
    )
      return;
    void run(async () => {
      const changed = await api.call<Release>(
        "retire_workflow",
        { version_id: row.version_id, confirm: true },
        true,
      );
      setReleases((prev) =>
        prev?.map((item) =>
          item.version_id === row.version_id ? changed : item,
        ),
      );
      notify(tr("catalog.retired"));
    });
  }
  return (
    <section className="wf-page wf-releases">
      <div className="wf-title">
        <div>
          <h1>{tr("catalog.releases")}</h1>
          <p>{tr("catalog.releaseHelp")}</p>
        </div>
        {id && (
          <button
            type="button"
            className="wf-outline"
            onClick={() => open({ kind: "releases", id: "" })}
          >
            {tr("catalog.showAll")}
          </button>
        )}
      </div>
      {failure ? (
        <p role="alert">{reduceError(failure, tr)}</p>
      ) : !releases ? (
        <p>{tr("catalog.loading")}</p>
      ) : !releases.length ? (
        <p>{tr("catalog.noItemsYet")}</p>
      ) : null}
      {releases?.map((row) => {
        const active = row.status === "published";
        const expanded = details?.version_id === row.version_id;
        return (
          <article className="wf-sheet" key={row.version_id}>
            <div className="wf-row">
              <h2>
                {row.name} · {tr("catalog.revision")}
                {row.revision}
              </h2>
              <span className={active ? "wf-live" : "wf-retired"}>
                {tr(active ? "catalog.published" : "catalog.retired")}
              </span>
            </div>
            <small>
              {new Date(row.created_at).toLocaleString()} · {row.version_id}
            </small>
            <div className="wf-row">
              <button
                type="button"
                className="wf-outline"
                disabled={busy}
                aria-expanded={expanded}
                onClick={() =>
                  expanded
                    ? setDetails(undefined)
                    : void run(async () =>
                        setDetails(
                          await api.call<Release>("get_workflow_release", {
                            version_id: row.version_id,
                          }),
                        ),
                      )
                }
              >
                {tr("catalog.snapshot")}
              </button>
              {drafts.some((d) => d.workflow_id === row.workflow_id) && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => open({ kind: "draft", id: row.workflow_id })}
                >
                  {tr("catalog.editWorkflow")}
                </button>
              )}
              {active && canWrite(session, "retire_workflow") && (
                <button
                  type="button"
                  className="risk"
                  disabled={busy}
                  onClick={() => retire(row)}
                >
                  <Archive />
                  {tr("catalog.retire")}
                </button>
              )}
            </div>
            {active && canWrite(session, "register_workflow_recipe") && (
              <RegisterRecipe release={row} />
            )}
            {expanded && (
              <div className="wf-hit">
                <small>SHA-256 · {row.digest}</small>
                {details.plan?.nodes.map((node, i) => (
                  <div key={node.key}>
                    <strong>
                      {i + 1} · {node.key}
                    </strong>{" "}
                    · {node.capability} · {node.binding}
                    <p>
                      {node.links
                        ?.map((l) => l.source + "." + l.output + " → " + l.port)
                        .join(" · ") || tr("catalog.jobInput")}
                    </p>
                  </div>
                ))}
                <pre>{JSON.stringify(details.plan?.nodes, null, 2)}</pre>
              </div>
            )}
          </article>
        );
      })}
    </section>
  );
}
