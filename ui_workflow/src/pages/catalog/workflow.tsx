import {
  BookOpen,
  ChevronRight,
  Database,
  GitFork,
  History,
  Languages,
  LogOut,
  Play,
  RefreshCw,
  Workflow,
  X,
} from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  type Catalog,
  canWrite,
  RequestError,
  type Session,
} from "@/foundation/lib/catalog-api";
import i18n from "@/foundation/lib/i18n";
import { Access } from "./Access";
import { DefinitionEditor } from "./definition";
import { DraftEditor } from "./draft";
import { Library } from "./library";
import { WorkflowList } from "./list";
import {
  Context,
  type Definition,
  type Impact,
  reduceError,
  type Summary,
  type Target,
  type Translate,
  type View,
} from "./model";
import { ReleaseHistory } from "./releases";
import { Runtime } from "./runtime";

export function WorkflowApp({ workspace }: { workspace?: string }) {
  const { t: tr } = useTranslation(undefined, { i18n });
  return (
    <Access workspace={workspace}>
      {(api, session, logout) => (
        <Workspace
          api={api}
          session={session}
          embedded={!!workspace}
          logout={logout}
          tr={tr}
        />
      )}
    </Access>
  );
}
type WorkspaceProps = {
  api: Catalog;
  session: Session;
  embedded: boolean;
  logout: () => Promise<void>;
  tr: Translate;
};
function Workspace({ api, session, embedded, logout, tr }: WorkspaceProps) {
  const [defs, setDefs] = useState<Definition[]>([]);
  const [drafts, setDrafts] = useState<Summary[]>([]);
  const [view, setView] = useState<View>({ kind: "draft", id: "" });
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [query, setQuery] = useState("");
  const [error, setError] = useState("");
  const [notice, notify] = useState("");
  const [listErrors, setListErrors] = useState<{
    draft?: unknown;
    definition?: unknown;
  }>({});
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState<Target>();
  const [report, setReport] = useState<Impact>();
  const [reload, setReload] = useState(0);
  const [confirm, setConfirm] = useState(false);
  const refresh = useCallback(async () => {
    // A panel may have access to drafts without the schema catalog, or vice versa.
    const [items, graphs] = await Promise.allSettled([
      api.list<Definition>("list_definitions"),
      api.list<Summary>("list_workflow_drafts"),
    ]);
    setDefs(items.status === "fulfilled" ? items.value : []);
    setDrafts(graphs.status === "fulfilled" ? graphs.value : []);
    setListErrors({
      definition: items.status === "rejected" ? items.reason : undefined,
      draft: graphs.status === "rejected" ? graphs.reason : undefined,
    });
  }, [api]);
  useEffect(() => {
    refresh()
      .catch((e) => setError(reduceError(e, tr)))
      .finally(() => setLoading(false));
  }, [refresh, tr]);
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  const canLeave = () =>
    !dirty || window.confirm(tr("catalog.discardUnsavedChanges"));
  function open(next: View, force = false) {
    if (!force && !canLeave()) return;
    setView(next);
    notify("");
    setDirty(false);
    setError("");
    if (view.kind !== next.kind) setQuery("");
    setReport(undefined);
    setConfirm(false);
    setReload((n) => n + 1);
  }
  async function run(job: () => Promise<void>) {
    if (busy) return;
    setError("");
    notify("");
    setBusy(true);
    try {
      await job();
    } catch (e) {
      setError(reduceError(e, tr));
    } finally {
      setBusy(false);
    }
  }
  async function inspect(target: Target) {
    await run(async () => {
      const check = await api.call<Impact>("inspect_field_removal", {
        definition_id: target.definition.definition_id,
        path: target.field.path,
      });
      if (check.digest !== target.definition.digest) {
        setPending(undefined);
        setReport(undefined);
        await refresh();
        throw new RequestError("revision_conflict");
      }
      setPending(target);
      setReport(check);
      setConfirm(false);
    });
  }
  async function remove(target: Target, report: Impact) {
    if (!confirm || (!report.can_delete && !report.confirmation)) return;
    const cascade = !report.can_delete;
    await run(async () => {
      try {
        await api.call(
          cascade
            ? "cascade_remove_definition_field"
            : "remove_definition_field",
          {
            definition_id: target.definition.definition_id,
            path: target.field.path,
            expected_digest: report.digest,
            ...(cascade
              ? { confirmation: report.confirmation, confirm: true }
              : {}),
          },
          true,
        );
      } catch (e) {
        setConfirm(false);
        if (
          e instanceof RequestError &&
          (e.message === "field_in_use" ||
            e.message === "confirmation_changed") &&
          e.details
        ) {
          setReport(e.details as Impact);
          if (e.message === "confirmation_changed")
            setError(tr("catalog.changed"));
          await refresh();
          return;
        }
        if (e instanceof RequestError && e.message === "revision_conflict") {
          setReport(undefined);
          setPending(undefined);
          await refresh();
        }
        throw e;
      }
      setPending(undefined);
      open({ kind: "definition", id: target.definition.definition_id }, true);
      notify(tr("catalog.fieldRemoved"));
      await refresh();
    });
  }
  const schema = view.kind === "definition";
  const listError =
    !view.id &&
    (view.kind === "draft" || view.kind === "definition") &&
    listErrors[view.kind];
  const problem = error || (listError ? reduceError(listError, tr) : "");
  const feedback = problem || notice;
  const messages = feedback ? (
    <div
      className={problem ? "wf-note danger" : "wf-note"}
      role={problem ? "alert" : "status"}
    >
      {feedback}
      <button
        type="button"
        aria-label={tr("catalog.dismiss")}
        onClick={() => {
          setError("");
          if (listError)
            setListErrors({ ...listErrors, [view.kind]: undefined });
          notify("");
        }}
      >
        <X />
      </button>
    </div>
  ) : null;
  return (
    <Context.Provider
      value={{
        api,
        tr,
        definitions: defs,
        drafts,
        session,
        open: (v) => open(v, true),
        refresh,
        run,
        busy,
        setDirty,
        notify,
        inspect,
      }}
    >
      <div
        className={`media-workflow-ui wf-shell${embedded ? " embedded" : ""}`}
      >
        <header className="wf-topbar">
          <div className="wf-mark">
            <Workflow />
          </div>
          <strong>Media Workflow</strong>
          <nav className="wf-tabs">
            <button
              type="button"
              disabled={busy}
              aria-pressed={view.kind === "draft"}
              onClick={() => open({ kind: "draft", id: "" })}
            >
              <GitFork />
              {tr("catalog.workflows")} <small>{drafts.length}</small>
            </button>
            <button
              type="button"
              disabled={busy}
              aria-pressed={schema}
              onClick={() => open({ kind: "definition", id: "" })}
            >
              <Database />
              {tr("catalog.definitions")} <small>{defs.length}</small>
            </button>
            <button
              type="button"
              disabled={busy}
              aria-pressed={view.kind === "releases"}
              onClick={() => open({ kind: "releases", id: "" })}
            >
              <History />
              {tr("catalog.releases")}
            </button>
            <button
              type="button"
              disabled={busy}
              aria-pressed={view.kind === "library"}
              onClick={() => open({ kind: "library", id: "" })}
            >
              <BookOpen />
              {tr("catalog.library")}
            </button>
            <button
              type="button"
              disabled={busy}
              aria-pressed={view.kind === "runtime"}
              onClick={() => open({ kind: "runtime", id: "" })}
            >
              <Play />
              {tr("catalog.runtime")}
            </button>
          </nav>
          <button
            type="button"
            aria-label={tr("catalog.reload")}
            title={tr("catalog.reload")}
            disabled={busy}
            onClick={() => {
              if (canLeave()) {
                open(view, true);
                void run(refresh);
              }
            }}
          >
            <RefreshCw />
          </button>
          <span className="wf-spacer" />
          {!embedded && (
            <button
              type="button"
              title={tr("catalog.language")}
              onClick={() =>
                void i18n.changeLanguage(
                  i18n.language.startsWith("en") ? "zh-CN" : "en-US",
                )
              }
            >
              <Languages />
            </button>
          )}
          <span className="wf-user">
            {session.owner}
            {session.read_only ? ` · ${tr("catalog.readOnly")}` : ""}
          </span>
          {!embedded && (
            <button
              type="button"
              className="wf-signout"
              disabled={busy}
              onClick={() => {
                if (canLeave()) void logout();
              }}
            >
              <LogOut aria-hidden="true" />
              {tr("catalog.signOut")}
            </button>
          )}
        </header>
        <div className="wf-work">
          <div className="wf-feedback">
            {!report && messages}
            {pending && !report && (
              <div className="wf-note">
                {tr("catalog.pendingRemoval")} · {pending.definition.key} /{" "}
                {pending.field.name}
                <button
                  type="button"
                  disabled={busy || dirty}
                  onClick={() => void inspect(pending)}
                >
                  {tr("catalog.checkAgain")}
                  <ChevronRight />
                </button>
                <button
                  type="button"
                  aria-label={tr("catalog.cancelRemoval")}
                  onClick={() => setPending(undefined)}
                >
                  <X />
                </button>
              </div>
            )}
          </div>
          {view.kind === "library" ? (
            <main className="wf-editor">
              <Library key={reload} />
            </main>
          ) : view.kind === "runtime" ? (
            <Runtime key={reload} />
          ) : view.kind === "releases" ? (
            <main className="wf-editor">
              <ReleaseHistory key={reload} id={view.id} />
            </main>
          ) : !view.id ? (
            <WorkflowList
              key={view.kind}
              kind={view.kind}
              loading={loading}
              failed={!!problem}
              search={query}
              changeSearch={setQuery}
            />
          ) : (
            <main className="wf-editor">
              {schema ? (
                <DefinitionEditor key={reload} id={view.id} />
              ) : (
                <DraftEditor
                  key={reload}
                  id={view.id}
                  focusNodeKey={view.focusNodeKey}
                />
              )}
            </main>
          )}
        </div>
        {report && pending && (
          <div className="wf-shade">
            <section
              className="wf-modal"
              role="dialog"
              aria-modal="true"
              aria-label={tr("catalog.removeFieldLabel")}
            >
              {messages}
              <h2>
                {tr("catalog.removeFieldLabel")} · {pending.field.name}
              </h2>
              <p>
                {pending.definition.key} / #{pending.field.path.join(" / #")}
              </p>
              {report.can_delete ? (
                <>
                  <p>{tr("catalog.noWorkflowUsesThisField")}</p>
                  {canWrite(session, "remove_definition_field") && (
                    <label className="wf-row">
                      <input
                        type="checkbox"
                        checked={confirm}
                        onChange={(e) => setConfirm(e.target.checked)}
                      />
                      {tr("catalog.permanentlyRemoveThisField")}
                    </label>
                  )}
                </>
              ) : (
                <>
                  <p>{tr("catalog.editBeforeRemoval")}</p>
                  {report.impacts.map((hit) => (
                    <div key={hit.workflow_id} className="wf-hit">
                      <strong>
                        {hit.name ??
                          drafts.find((d) => d.workflow_id === hit.workflow_id)
                            ?.name ??
                          hit.workflow_id}
                      </strong>
                      <small>
                        {hit.workflow_id} · {tr("catalog.revision")}
                        {hit.revision}
                      </small>
                      {hit.active_versions?.map((id) => (
                        <small key={id}>
                          {tr("catalog.retire")} · {id}
                        </small>
                      ))}
                      {hit.locations.map((loc, i) => (
                        <small key={i}>
                          {loc.node_key} / {loc.port} ·{" "}
                          {loc.kind === "draft"
                            ? tr("catalog.draft")
                            : tr("catalog.publication")}
                          {loc.usage
                            ? " · " + tr("catalog.use_" + loc.usage)
                            : ""}{" "}
                          ·{" "}
                          {loc.path.length
                            ? "#" + loc.path.join(".")
                            : tr("catalog.entireMessage")}{" "}
                          {loc.version_id?.slice(0, 8)}
                        </small>
                      ))}
                      <button
                        type="button"
                        className="wf-outline"
                        disabled={busy}
                        onClick={() =>
                          open({
                            kind: "draft",
                            id: hit.workflow_id,
                            focusNodeKey: hit.locations.find(
                              (loc) => loc.kind === "draft",
                            )?.node_key,
                          })
                        }
                      >
                        {tr("catalog.editWorkflow")} <ChevronRight />
                      </button>
                      {!!hit.active_versions?.length && (
                        <button
                          type="button"
                          disabled={busy}
                          className="wf-outline"
                          onClick={() =>
                            open({ kind: "releases", id: hit.workflow_id })
                          }
                        >
                          {tr("catalog.releases")} <ChevronRight />
                        </button>
                      )}
                    </div>
                  ))}
                  {report.confirmation &&
                    canWrite(session, "cascade_remove_definition_field") && (
                      <label className="wf-row wf-cascade">
                        <input
                          type="checkbox"
                          checked={confirm}
                          onChange={(e) => setConfirm(e.target.checked)}
                        />
                        {tr("catalog.cascadeWarning")}
                      </label>
                    )}
                </>
              )}
              <footer>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    setReport(undefined);
                    setPending(undefined);
                    setError("");
                  }}
                >
                  {tr("catalog.cancel")}
                </button>
                {!report.can_delete &&
                  report.confirmation &&
                  confirm &&
                  canWrite(session, "cascade_remove_definition_field") && (
                    <button
                      type="button"
                      className="danger"
                      disabled={busy}
                      onClick={() => void remove(pending, report)}
                    >
                      {tr("catalog.cascade")}
                    </button>
                  )}
                {report.can_delete &&
                canWrite(session, "remove_definition_field") ? (
                  <button
                    type="button"
                    className="danger"
                    disabled={busy || !confirm}
                    onClick={() => void remove(pending, report)}
                  >
                    {tr("catalog.removeFieldLabel")}
                  </button>
                ) : (
                  <button
                    type="button"
                    className="primary"
                    disabled={busy}
                    onClick={() => void inspect(pending)}
                  >
                    {tr("catalog.checkAgain")}
                  </button>
                )}
              </footer>
            </section>
          </div>
        )}
      </div>
    </Context.Provider>
  );
}
