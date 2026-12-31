import { Box, Copy, Plus, Save, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { canWrite } from "@/foundation/lib/catalog-api";
import {
  type Definition,
  pathText,
  reduceError,
  type TypeInfo,
  useCatalog,
} from "./model";

function blank(number: number) {
  return { name: "", number, type: "string", repeated: false };
}
export function DefinitionEditor({ id }: { id: string }) {
  const {
    api,
    session,
    tr,
    busy,
    refresh,
    run,
    notify,
    setDirty,
    inspect,
    open,
  } = useCatalog();
  const [current, setCurrent] = useState<TypeInfo>();
  const [error, setError] = useState("");
  const [key, setKey] = useState("");
  const [root, setRoot] = useState("");
  const [fields, setFields] = useState([blank(1)]);
  const [file, setFile] = useState<File>();
  const canCreate = canWrite(session, "create_definition");
  const canRegister = canWrite(session, "register_definition");
  const canSubmit = file ? canRegister : canCreate;
  useEffect(() => {
    if (id === "new") return;
    let ignore = false;
    api
      .call<TypeInfo>("describe_definition", { definition_id: id })
      .then((d) => {
        if (!ignore) setCurrent(d);
      })
      .catch((e) => {
        if (!ignore) setError(reduceError(e, tr));
      });
    return () => {
      ignore = true;
    };
  }, [id, api, tr]);
  if (error && id !== "new") return <p role="alert">{error}</p>;
  if (id !== "new" && !current) return <p>{tr("catalog.loading")}</p>;
  if (current)
    return (
      <section className="wf-page">
        <div className="wf-title">
          <span className="wf-stamp">
            <Box />
          </span>
          <div>
            <small>{tr("catalog.definition")}</small>
            <h1>{current.key}</h1>
          </div>
        </div>
        <div className="wf-sheet">
          <div className="wf-title">
            <h2>{current.root_message}</h2>
            <button
              type="button"
              className="wf-outline"
              onClick={() =>
                void run(async () => {
                  await navigator.clipboard.writeText(id);
                  notify(tr("catalog.definitionIDCopied"));
                })
              }
            >
              <Copy />
              {tr("catalog.copyID")}
            </button>
          </div>
          <code>{id}</code>
          {current.truncated && <p>{tr("catalog.truncatedPaths")}</p>}
          <div className="wf-fields">
            {current.fields.map((field) => (
              <div className="wf-field" key={field.path.join(".")}>
                <code>{pathText(field.path)}</code>
                <strong>{field.name}</strong>
                <span>
                  {field.type}
                  {field.repeated ? "[]" : ""}
                </span>
                {canWrite(
                  session,
                  "remove_definition_field",
                  "cascade_remove_definition_field",
                ) && (
                  <button
                    type="button"
                    className="risk"
                    disabled={busy}
                    onClick={() => void inspect({ definition: current, field })}
                  >
                    <Trash2 />
                    {tr("catalog.checkRemoval")}
                  </button>
                )}
              </div>
            ))}
          </div>
          {!current.fields.length && (
            <p>{tr("catalog.noFieldsInThisDefinition")}</p>
          )}
        </div>
      </section>
    );

  return (
    <form
      className="wf-page"
      onChange={() => setDirty(true)}
      onSubmit={(e) => {
        e.preventDefault();
        if (!canSubmit) return;
        setError("");
        void run(async () => {
          const payload = { key: key.trim(), root_message: root.trim() };
          let created: Definition;
          if (file) {
            if (file.size > 262144) {
              setError(tr("catalog.fileTooLarge"));
              return;
            }
            let bytes = "";
            for (const n of new Uint8Array(await file.arrayBuffer()))
              bytes += String.fromCharCode(n);
            created = await api.call(
              "register_definition",
              { ...payload, descriptor_set: btoa(bytes) },
              true,
            );
          } else {
            created = await api.call(
              "create_definition",
              { ...payload, fields },
              true,
            );
          }
          open({ kind: "definition", id: created.definition_id });
          notify(tr("catalog.definitionRegistered"));
          await refresh();
        });
      }}
    >
      <div className="wf-title">
        <h1>{tr("catalog.newDefinition")}</h1>
        <button className="primary" disabled={busy || !canSubmit} type="submit">
          <Save />
          {tr("catalog.register")}
        </button>
      </div>
      <fieldset disabled={busy} className="wf-sheet">
        <div className="wf-pair">
          <label>
            {tr("catalog.definitionName")}
            <input
              required
              maxLength={128}
              placeholder={tr("catalog.exampleDefinition")}
              value={key}
              onChange={(e) => setKey(e.target.value)}
            />
          </label>
          <label>
            {tr("catalog.rootMessage")}
            <input
              required
              placeholder="example.Request"
              value={root}
              onChange={(e) => setRoot(e.target.value)}
            />
          </label>
        </div>
        {error && <p role="alert">{error}</p>}
        {canCreate && !file && <h2>{tr("catalog.fields")}</h2>}
        {canCreate &&
          !file &&
          fields.map((f, i) => {
            const edit = (patch: Partial<typeof f>) =>
              setFields((prev) =>
                prev.map((item, n) => (i === n ? { ...item, ...patch } : item)),
              );
            return (
              <div className="wf-row wf-line" key={i}>
                <label>
                  {tr("catalog.number")}
                  <input
                    type="number"
                    min={1}
                    max={536870911}
                    required
                    value={f.number || ""}
                    onChange={(e) => edit({ number: Number(e.target.value) })}
                  />
                </label>
                <label>
                  {tr("catalog.fieldName")}
                  <input
                    required
                    pattern="[A-Za-z_][A-Za-z_0-9]*"
                    value={f.name}
                    placeholder="name"
                    onChange={(e) => edit({ name: e.target.value })}
                  />
                </label>
                <label>
                  {tr("catalog.type")}
                  <select
                    value={f.type}
                    onChange={(e) => edit({ type: e.target.value })}
                  >
                    {[
                      "string",
                      "int32",
                      "int64",
                      "double",
                      "bool",
                      "bytes",
                    ].map((s) => (
                      <option key={s}>{s}</option>
                    ))}
                  </select>
                </label>
                <label className="wf-check">
                  <input
                    type="checkbox"
                    checked={f.repeated}
                    onChange={(e) => edit({ repeated: e.target.checked })}
                  />
                  {tr("catalog.list")}
                </label>
                <button
                  type="button"
                  title={tr("catalog.removeField")}
                  disabled={fields.length < 2}
                  onClick={() => {
                    setFields((prev) => prev.filter((_, n) => n !== i));
                    setDirty(true);
                  }}
                >
                  <Trash2 />
                </button>
              </div>
            );
          })}
        {canCreate && !file && (
          <button
            type="button"
            className="add"
            disabled={fields.length >= 512}
            onClick={() => {
              setFields((prev) => [
                ...prev,
                blank(Math.max(...prev.map((f) => f.number)) + 1),
              ]);
              setDirty(true);
            }}
          >
            <Plus />
            {tr("catalog.addField")}
          </button>
        )}
        {canRegister && (
          <details open={!canCreate}>
            <summary>{tr("catalog.orImportProtobufDescriptor")}</summary>
            <p>{tr("catalog.descriptorHelp")}</p>
            <input
              type="file"
              onChange={(e) => {
                setError("");
                setFile(e.target.files?.[0]);
              }}
            />
          </details>
        )}
      </fieldset>
    </form>
  );
}
