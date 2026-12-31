import { Box, Layers3, Plus, Save, Trash2, X } from "lucide-react";
import { useEffect, useState } from "react";
import { WorkflowGraph } from "@/domains/workflows/components/workflow-graph";
import {
  draftNodeId,
  firstNodeIssue,
} from "@/domains/workflows/lib/draft-canvas";
import { canWrite } from "@/foundation/lib/catalog-api";
import {
  type Capability,
  type Draft,
  type GraphNode,
  isSamePath,
  pathText,
  reduceError,
  type TypeInfo,
  useCatalog,
} from "./model";

import { NodeSettings } from "./node-settings";
import { Publish } from "./releases";

export function DraftEditor({
  id,
  focusNodeKey,
}: {
  id: string;
  focusNodeKey?: string;
}) {
  const {
    api,
    host,
    tr,
    definitions,
    session,
    open,
    setDirty,
    run,
    busy,
    refresh,
    notify,
  } = useCatalog();
  const [capabilities, setCapabilities] = useState<Capability[]>([]);
  const [draft, setDraft] = useState<Draft>({
    name: "",
    revision: 0,
    workflow_id: "",
    nodes: [],
  });
  const [index, setSelectedStep] = useState(-1);
  const [dirty, markDirty] = useState(false);
  const [validation, setValidation] = useState("");
  const [loaded, setLoaded] = useState(id === "new");
  const [missingNode, setMissingNode] = useState(false);
  const [unknown, setUnknown] = useState(false);
  const [latest, setLatest] = useState<Draft>();
  const [schemas, setSchemas] = useState<Record<string, TypeInfo>>({});
  const [failure, setError] = useState<unknown>();
  const error = failure ? reduceError(failure, tr) : "";
  const denied =
    (host ? session.read_only : !canWrite(session, "save_workflow_draft")) ||
    (!!host &&
      id !== "new" &&
      draft.actions !== undefined &&
      !draft.actions.includes("draft.save"));
  const read = denied || unknown;
  useEffect(() => {
    if (!loaded || read || (host && !host.actions.includes("capability.list")))
      return;
    let ignore = false;
    api
      .list<Capability>("list_workflow_capabilities")
      .then((items) => {
        if (!ignore)
          setCapabilities(
            items.filter(
              (c) =>
                c.binding !== "local" &&
                !c.interactive_image &&
                !c.automatic_image &&
                c.output !== "video",
            ),
          );
      })
      .catch((err) => {
        if (!ignore) setError(err);
      });
    return () => {
      ignore = true;
    };
  }, [api, read, host, loaded]);
  useEffect(() => {
    if (id === "new") return;
    let ignore = false;
    api
      .call<Draft>("get_workflow_draft", { workflow_id: id })
      .then((row) => {
        if (!ignore) {
          setDraft(row);
          const focus = row.nodes.findIndex(
            (step) => step.key === focusNodeKey,
          );
          setMissingNode(!!focusNodeKey && focus < 0);
          setSelectedStep(
            focus >= 0 ? focus : !focusNodeKey && row.nodes.length ? 0 : -1,
          );
          setLoaded(true);
        }
      })
      .catch((e) => {
        if (!ignore) setError(e);
      });
    return () => {
      ignore = true;
    };
  }, [api, id, focusNodeKey]);
  const used = Array.from(
    new Set(draft.nodes.flatMap((n) => n.inputs.map((i) => i.definition_id))),
  )
    .filter(Boolean)
    .sort()
    .join(",");
  useEffect(() => {
    let ignore = false;
    setError("");
    if (used && (!host || host.actions.includes("definition.get")))
      for (const definition_id of used.split(",")) {
        api
          .call<TypeInfo>("describe_definition", { definition_id })
          .then((info) => {
            if (!ignore) setSchemas((s) => ({ ...s, [definition_id]: info }));
          })
          .catch((e) => {
            if (!ignore) setError(e);
          });
      }
    return () => {
      ignore = true;
    };
  }, [used, api, host]);
  function edit(patch: Partial<Draft>) {
    if (read || busy) return;
    setDraft({ ...draft, ...patch });
    setValidation("");
    markDirty(true);
    setDirty(true);
  }
  function change(index: number, patch: Partial<GraphNode>) {
    edit({
      nodes: draft.nodes.map((n, j) => {
        if (j === index) return { ...n, ...patch };
        if (patch.key === undefined || !n.links) return n;
        const key = patch.key;
        return {
          ...n,
          links: n.links.map((link) =>
            link.source === draft.nodes[index].key
              ? { ...link, source: key }
              : link,
          ),
        };
      }),
    });
  }
  function addNode() {
    setSelectedStep(draft.nodes.length);
    let n = draft.nodes.length + 1;
    while (draft.nodes.some((x) => x.key === `step_${n}`)) n++;
    edit({ nodes: [...draft.nodes, { key: `step_${n}`, inputs: [] }] });
  }
  const expected = draft.revision
    ? { workflow_id: draft.workflow_id, expected_revision: draft.revision }
    : {};
  function save() {
    if (busy || denied || !loaded || latest) return;
    const issue = firstNodeIssue(draft.nodes);
    if (issue) {
      setSelectedStep(issue.index);
      setValidation(issue.message);
      return;
    }
    void run(async () => {
      const creating = !!host && id === "new";
      let saved: Draft;
      try {
        saved = await api.call<Draft>(
          creating ? "create_workflow_draft" : "save_workflow_draft",
          { ...expected, name: draft.name, nodes: draft.nodes },
          true,
        );
      } catch (error) {
        if (host && error instanceof Error) {
          if (error.message === "write_unknown") {
            setUnknown(true);
            setDirty(true);
            return;
          }
          setUnknown(false);
          if (error.message === "revision_conflict" && !creating) {
            setLatest(
              await api.call<Draft>("get_workflow_draft", { workflow_id: id }),
            );
            return;
          }
        }
        throw error;
      }
      if (host) {
        const { workflow_id, revision } = saved;
        markDirty(false);
        setDirty(false);
        setUnknown(false);
        host.onSaved({ kind: "draft", workflow_id, revision });
        if (creating) {
          host.onNavigate({ kind: "draft", workflow_id });
        } else {
          setDraft({
            ...draft,
            revision,
            name: saved.name ?? draft.name,
            actions: saved.actions ?? draft.actions,
          });
          notify(tr("catalog.draftSaved"));
        }
        return;
      }
      open({ kind: "draft", id: saved.workflow_id, focusNodeKey: node?.key });
      notify(tr("catalog.draftSaved"));
      await refresh();
    });
  }
  function remove() {
    if (!window.confirm(tr("catalog.permanentlyDeleteThisDraft"))) return;
    void run(async () => {
      await api.call(
        "delete_workflow_draft",
        { ...expected, confirm: true },
        true,
      );
      open({ kind: "draft", id: "" });
      notify(tr("catalog.draftDeleted"));
      await refresh();
    });
  }
  const node = draft.nodes[index];
  const definitionNames = new Map(
    definitions.map((d) => [d.definition_id, d.key]),
  );
  const draftCards = draft.nodes.map(({ key, inputs, links, capability }) => {
    const input = inputs[0];
    let subtitle = tr("editorUI.noBindings");
    if (input) {
      const info = schemas[input.definition_id];
      const source =
        definitionNames.get(input.definition_id) ??
        info?.key ??
        (input.definition_id || tr("catalog.select"));
      const field = input.path.length
        ? (info?.fields.find((f) => isSamePath(input.path, f.path))?.name ??
          pathText(input.path))
        : tr("catalog.entireMessage");
      subtitle = `${source} · ${field} → ${input.port}`;
    }
    return {
      title: key,
      subtitle: capability || subtitle,
      bindingCount: inputs.length + (links?.length ?? 0),
      sources: links?.map((link) =>
        draft.nodes.findIndex((step) => step.key === link.source),
      ),
    };
  });
  function update(j: number, changes: Partial<GraphNode["inputs"][number]>) {
    change(index, {
      inputs: node.inputs.map((v, k) => (k === j ? { ...v, ...changes } : v)),
    });
  }
  function removeStep() {
    const nodes = draft.nodes
      .filter((_, i) => i !== index)
      .map((step) => ({
        ...step,
        links: step.links?.filter((link) => link.source !== node.key),
      }));
    edit({ nodes });
    setSelectedStep(Math.min(index, nodes.length - 1));
  }
  if (!loaded) return <p role="status">{error || tr("catalog.loading")}</p>;
  return (
    <form
      className="wf-page wf-draft"
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <div className="wf-title">
        <div>
          <small>
            {draft.revision
              ? tr("catalog.revision") + draft.revision
              : tr("catalog.newDraft")}
          </small>
          <h1 title={draft.name}>
            {draft.name || tr("catalog.untitledWorkflow")}
          </h1>
        </div>
        <div className="wf-row">
          {host && denied && <small>{tr("catalog.readOnly")}</small>}
          {!host && <Publish draft={draft} dirty={dirty} />}
          {!host &&
            canWrite(session, "delete_workflow_draft") &&
            draft.revision > 0 && (
              <button
                className="risk"
                type="button"
                title={tr("catalog.deleteDraft")}
                disabled={busy}
                onClick={remove}
              >
                <Trash2 />
                {tr("catalog.deleteDraft")}
              </button>
            )}
          {!read && (
            <button
              className="primary"
              type="submit"
              disabled={busy || !!latest}
            >
              <Save />
              {tr("catalog.saveDraft")}
            </button>
          )}
        </div>
      </div>
      {error && <p role="alert">{error}</p>}
      {missingNode && (
        <p role="status" className="wf-note">
          {tr("catalog.nodeGone")}
        </p>
      )}
      {unknown && (
        <div role="alert" className="wf-note">
          {tr("catalog.writeUnknown")}
          <button
            type="button"
            className="wf-outline"
            disabled={busy}
            onClick={save}
          >
            {tr("catalog.recoverWrite")}
          </button>
        </div>
      )}
      {latest && (
        <div role="alert" className="wf-note">
          <details className="wf-releases">
            <summary>
              {tr("catalog.compareDraft")} ·{" "}
              {tr("catalog.revision") + draft.revision} → {latest.revision}
            </summary>
            <pre>
              {JSON.stringify(
                { name: latest.name, nodes: latest.nodes },
                null,
                2,
              )}
            </pre>
          </details>
          <button
            type="button"
            className="wf-outline"
            onClick={() => {
              if (window.confirm(tr("catalog.mergeConfirm"))) {
                edit({ revision: latest.revision });
                setLatest(undefined);
              }
            }}
          >
            {tr("catalog.mergeDraft")}
          </button>
        </div>
      )}
      <section className="wf-studio">
        <div className="wf-tools">
          <label>
            {tr("catalog.workflowName")}
            <input
              required
              disabled={busy || read}
              maxLength={150}
              placeholder={tr("catalog.enterAName")}
              value={draft.name}
              onChange={(e) => edit({ name: e.target.value })}
            />
          </label>
          {draft.nodes.length > 0 && (
            <>
              <label>
                {tr("studio.locateNode")}
                <select
                  value={node ? index : ""}
                  onChange={(e) => setSelectedStep(Number(e.target.value))}
                >
                  <option value="" disabled>
                    {tr("editor.selectNode")}
                  </option>
                  {draft.nodes.map((step, i) => (
                    <option key={i} value={i}>
                      {i + 1} · {step.key.trim() || tr("graphUI.unnamed")}
                    </option>
                  ))}
                </select>
              </label>
              {!read && (
                <button
                  type="button"
                  className="wf-outline"
                  disabled={busy}
                  onClick={addNode}
                >
                  <Plus />
                  {tr("catalog.addNode")}
                </button>
              )}
            </>
          )}
        </div>
        {validation && (
          <p className="wf-validation" role="alert">
            {tr(validation)}
          </p>
        )}
        <div
          className={
            node ? "workflow-workbench has-selection" : "workflow-workbench"
          }
        >
          <div className="workflow-workbench-canvas">
            {draft.nodes.length ? (
              <WorkflowGraph
                model={{ draftCards }}
                selectedNodeId={node ? draftNodeId(index) : undefined}
                onNodeSelect={(nodeId) => {
                  const selected = draft.nodes.findIndex(
                    (_, i) => draftNodeId(i) === nodeId,
                  );
                  if (selected >= 0) setSelectedStep(selected);
                }}
              />
            ) : (
              <div className="wf-canvas-empty">
                <span className="wf-stamp">
                  <Layers3 />
                </span>
                <h2>{tr("catalog.emptyCanvas")}</h2>
                {!read && (
                  <>
                    <p>{tr("catalog.draftHelp")}</p>
                    <button
                      type="button"
                      className="primary"
                      disabled={busy}
                      onClick={addNode}
                    >
                      <Plus />
                      {tr("catalog.addNode")}
                    </button>
                  </>
                )}
              </div>
            )}
          </div>
          {node && (
            <aside
              className="workflow-workbench-panel"
              data-testid="draft-inspector"
              aria-label={tr("editorUI.configuration")}
              key={index}
            >
              <div className="wf-row">
                <h2>{tr("editorUI.configuration")}</h2>
                <span className="wf-spacer" />
                <button
                  type="button"
                  title={tr("editor.closePanel")}
                  aria-label={tr("editor.closePanel")}
                  onClick={() => setSelectedStep(-1)}
                >
                  <X />
                </button>
              </div>
              <fieldset disabled={busy || read}>
                <div className="wf-row">
                  <label>
                    {tr("catalog.nodeKey")}
                    <input
                      required
                      maxLength={128}
                      value={node.key}
                      onChange={(e) => change(index, { key: e.target.value })}
                    />
                  </label>
                  {!read && (
                    <button
                      className="risk"
                      type="button"
                      title={tr("catalog.removeNode")}
                      aria-label={tr("catalog.removeNode")}
                      onClick={removeStep}
                    >
                      <Trash2 />
                    </button>
                  )}
                </div>
                <NodeSettings
                  readOnly={read}
                  capabilities={capabilities}
                  node={node}
                  nodes={draft.nodes}
                  change={(patch) => change(index, patch)}
                />
                {node.inputs.map((v, j) => {
                  const info = schemas[v.definition_id];
                  return (
                    <div className="wf-port" key={j}>
                      <div className="wf-row">
                        <Box />
                        <strong>
                          {tr("editorUI.bindings")} · {j + 1}
                        </strong>
                        <span className="wf-spacer" />
                        {!read && (
                          <button
                            type="button"
                            className="risk"
                            aria-label={tr("catalog.removeReference")}
                            title={tr("catalog.removeReference")}
                            onClick={() =>
                              change(index, {
                                inputs: node.inputs.filter((_, k) => k !== j),
                              })
                            }
                          >
                            <Trash2 />
                          </button>
                        )}
                      </div>
                      <label>
                        {tr("catalog.definition")}
                        <select
                          required
                          value={v.definition_id}
                          onChange={(e) =>
                            update(j, {
                              definition_id: e.target.value,
                              path: [],
                            })
                          }
                        >
                          <option value="">{tr("catalog.select")}</option>
                          {v.definition_id &&
                            !definitionNames.has(v.definition_id) && (
                              <option value={v.definition_id}>
                                {info?.key ?? v.definition_id}
                              </option>
                            )}
                          {definitions.map((d) => (
                            <option
                              key={d.definition_id}
                              value={d.definition_id}
                            >
                              {d.key}
                            </option>
                          ))}
                        </select>
                      </label>
                      <label>
                        {tr("catalog.sourceField")}
                        <select
                          value={v.path.join(".")}
                          onChange={(e) =>
                            update(j, {
                              path: e.target.value
                                ? e.target.value.split(".").map(Number)
                                : [],
                            })
                          }
                        >
                          <option value="">
                            {tr("catalog.entireMessage")}
                          </option>
                          {v.path.length > 0 &&
                            !info?.fields.some((f) =>
                              isSamePath(f.path, v.path),
                            ) && (
                              <option value={v.path.join(".")}>
                                {pathText(v.path)}
                              </option>
                            )}
                          {info?.fields.map((f) => (
                            <option
                              value={f.path.join(".")}
                              key={f.path.join(".")}
                            >
                              {f.name} · {pathText(f.path)}
                            </option>
                          ))}
                        </select>
                        {info?.truncated && (
                          <small>{tr("catalog.partialFieldList")}</small>
                        )}
                      </label>

                      <label>
                        {tr("catalog.usage")}
                        <select
                          value={v.usage ?? "input"}
                          onChange={(e) => update(j, { usage: e.target.value })}
                        >
                          {[
                            "input",
                            "template",
                            "condition",
                            "constraint",
                            "recipe",
                            "output",
                          ].map((usage) => (
                            <option key={usage} value={usage}>
                              {tr("catalog.use_" + usage)}
                            </option>
                          ))}
                        </select>
                      </label>
                      <label>
                        {tr("catalog.inputPort")}
                        <input
                          required
                          maxLength={128}
                          value={v.port}
                          onChange={(e) => update(j, { port: e.target.value })}
                        />
                      </label>
                    </div>
                  );
                })}
                {!read && (
                  <button
                    className="wf-new"
                    type="button"
                    onClick={() => {
                      let n = node.inputs.length + 1;
                      while (node.inputs.some((v) => v.port === `input_${n}`))
                        n++;
                      change(index, {
                        inputs: [
                          ...node.inputs,
                          { port: `input_${n}`, definition_id: "", path: [] },
                        ],
                      });
                    }}
                  >
                    <Plus />
                    {tr("catalog.addInput")}
                  </button>
                )}
              </fieldset>
            </aside>
          )}
        </div>
      </section>
    </form>
  );
}
