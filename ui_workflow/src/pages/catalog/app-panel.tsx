import { ArrowLeft, RefreshCw, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import i18n from "@/foundation/lib/i18n";
import { PanelCatalog } from "@/foundation/lib/panel-catalog";
import type { AppHost, PanelTarget } from "@/foundation/lib/plugin-host";
import { DraftEditor } from "./draft";
import { WorkflowList } from "./list";
import { Context, type Definition, reduceError, type Summary } from "./model";
import { Metadata, type MetadataTarget } from "./panel-metadata";

type Props = { host: AppHost; target: PanelTarget };
type View = PanelTarget | { kind: "new" } | MetadataTarget;

export function AppPanel({ host, target }: Props) {
  const [client, setClient] = useState<PanelCatalog>();
  useEffect(() => {
    const next = new PanelCatalog(host);
    setClient(next);
    return () => next.close();
  }, [host]);
  return client?.host === host ? (
    <PanelBody host={host} target={target} api={client} />
  ) : null;
}

function PanelBody({ host, target, api }: Props & { api: PanelCatalog }) {
  const { t: tr } = useTranslation(undefined, { i18n });
  const [view, setView] = useState<View>(target);
  const [definitions, setDefinitions] = useState<Definition[]>([]);
  const [drafts, setDrafts] = useState<Summary[]>([]);
  const [search, setSearch] = useState("");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [dirty, markDirty] = useState(false);
  const [failure, setFailure] = useState<unknown>();
  const [notice, notify] = useState("");
  const [reload, setReload] = useState(0);
  const [revoked, revoke] = useState(false);
  const allowed = (action: string) => host.actions.includes(action);
  const home = view.kind === "home";
  const editing = view.kind === "draft" || view.kind === "new";
  const readOnly =
    home || view.kind === "new"
      ? !allowed("draft.create")
      : view.kind !== "draft" || !allowed("draft.save");

  // Detail requests never wait for the home list. Optional reference data
  // is independent of the draft, including when the draft is off-page.
  // biome-ignore lint/correctness/useExhaustiveDependencies: explicitly reload the current page when requested.
  useEffect(() => {
    let active = true;
    if (home) {
      setLoading(true);
      setDrafts([]);
      api
        .list<Summary>("list_workflow_drafts")
        .then((rows) => {
          if (active) setDrafts(rows);
        })
        .catch((error) => {
          if (active) setFailure(error);
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    } else if (editing && host.actions.includes("definition.list")) {
      api
        .list<Definition>("list_definitions")
        .then((rows) => {
          if (active) setDefinitions(rows);
        })
        .catch((error) => {
          if (active) setFailure(error);
        });
    }
    return () => {
      active = false;
    };
  }, [home, editing, api, host, reload]);

  function setDirty(next: boolean) {
    markDirty(next);
    host.onDirtyChange(next);
  }
  function leave() {
    if (dirty && !window.confirm(tr("catalog.discardUnsavedChanges")))
      return false;
    api.discardIntent();
    setDirty(false);
    setFailure(undefined);
    notify("");
    return true;
  }
  function show(next: View) {
    if (!leave()) return;
    revoke(false);
    if (
      (next.kind === "draft" && view.kind !== "releases") ||
      (next.kind === "home" && target.kind !== "home")
    ) {
      host.onNavigate(next);
      return;
    }
    setView(next);
  }
  async function run(work: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setFailure(undefined);
    notify("");
    try {
      await work();
    } catch (error) {
      setFailure(error);
      if (
        error instanceof Error &&
        ["not_found", "unauthorized", "forbidden"].includes(error.message)
      )
        revoke(true);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Context.Provider
      value={{
        api,
        host,
        tr,
        definitions,
        drafts,
        busy,
        run,
        setDirty,
        notify,
        session: { owner: "", read_only: readOnly },
        open: ({ id }) =>
          show(
            id === "new" ? { kind: "new" } : { kind: "draft", workflow_id: id },
          ),
        refresh: async () => setReload((n) => n + 1),
        inspect: async () => {
          throw new Error("forbidden");
        },
      }}
    >
      <div className="media-workflow-ui wf-shell embedded">
        <header className="wf-topbar wf-app-toolbar">
          <nav className="wf-tabs">
            {!home && (
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  show(view.kind === "releases" ? target : { kind: "home" })
                }
              >
                <ArrowLeft />
                {view.kind === "releases"
                  ? tr("catalog.draft")
                  : tr("catalog.workflows")}
              </button>
            )}
            {home && <strong>{tr("catalog.workflows")}</strong>}
            {home && allowed("job.list") && (
              <button type="button" onClick={() => show({ kind: "jobs" })}>
                {tr("runtime.history")}
              </button>
            )}
            {home && allowed("resource.list") && (
              <button type="button" onClick={() => show({ kind: "resources" })}>
                {tr("catalog.resources")}
              </button>
            )}
            {view.kind === "draft" && allowed("release.list") && (
              <button
                disabled={busy}
                type="button"
                onClick={() =>
                  show({ kind: "releases", workflow_id: view.workflow_id })
                }
              >
                {tr("catalog.releases")}
              </button>
            )}
          </nav>
          <span className="wf-spacer" />
          {readOnly && !home && (
            <span className="wf-user">{tr("catalog.readOnly")}</span>
          )}
          {view.kind !== "new" && (
            <button
              type="button"
              disabled={busy}
              aria-label={tr("catalog.reload")}
              onClick={() => {
                if (leave()) {
                  revoke(false);
                  setReload((n) => n + 1);
                }
              }}
            >
              <RefreshCw />
            </button>
          )}
          <button
            type="button"
            disabled={busy}
            aria-label={tr("catalog.closePanel")}
            onClick={() => host.onClose()}
          >
            <X />
          </button>
        </header>
        <div className="wf-work">
          {!!failure && (
            <div role="alert" className="wf-note danger">
              {reduceError(failure, tr)}
            </div>
          )}
          {notice && (
            <div role="status" className="wf-note">
              {notice}
            </div>
          )}
          {!revoked &&
            (home ? (
              <WorkflowList
                kind="draft"
                loading={loading}
                failed={!!failure}
                search={search}
                changeSearch={setSearch}
              />
            ) : (
              <main className="wf-editor" key={reload}>
                {view.kind === "new" ? (
                  <DraftEditor id="new" />
                ) : view.kind === "draft" ? (
                  <DraftEditor
                    id={view.workflow_id}
                    focusNodeKey={view.focusNodeKey}
                  />
                ) : (
                  <Metadata target={view} host={host} />
                )}
              </main>
            ))}
        </div>
      </div>
    </Context.Provider>
  );
}
