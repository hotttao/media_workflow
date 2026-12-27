import { Plus, X } from "lucide-react";
import { type Capability, type GraphNode, useCatalog } from "./model";

const operations = ["copy", "crop", "flip", "grayscale", "rotate"];
export function NodeSettings({
  node,
  capabilities,
  nodes,
  change,
}: {
  node: GraphNode;
  capabilities: Capability[];
  nodes: GraphNode[];
  change: (patch: Partial<GraphNode>) => void;
}) {
  const { definitions, tr, session } = useCatalog();
  const pull = node.binding?.startsWith("pull:");
  const builtin = node.capability?.replace(/^builtin\./, "");
  const custom =
    !!node.capability &&
    (!node.capability.startsWith("builtin.") ||
      !operations.includes(builtin ?? ""));
  const signature = capabilities.find((c) => c.key === node.capability);
  const links = node.links ?? [];
  const options = nodes.filter((other) => other !== node && other.key);
  const sources = options.map((other, i) => (
    <option key={i} value={other.key}>
      {other.key} · image
    </option>
  ));
  function setSource(source: string, index: number) {
    const from = options.find((other) => other.key === source);
    const next = [...links];
    if (!source) next.splice(index, 1);
    else
      next[index] = {
        source,
        output: "image",
        port: links[index]?.port ?? signature?.ports[index] ?? "image",
      };
    change({
      links: next,
      definition_id: node.definition_id || from?.definition_id,
    });
  }
  return (
    <>
      <label>
        {tr("catalog.sourceImage")}
        <select
          value={links[0]?.source ?? ""}
          onChange={(e) => setSource(e.target.value, 0)}
        >
          <option value="">{tr("catalog.jobInput")}</option>
          {sources}
        </select>
      </label>
      <label>
        {tr("catalog.imageType")}
        <select
          value={node.definition_id ?? ""}
          onChange={(e) =>
            change({ definition_id: e.target.value || undefined })
          }
        >
          <option value="">{tr("catalog.select")}</option>
          {definitions.map((d) => (
            <option key={d.definition_id} value={d.definition_id}>
              {d.key}
            </option>
          ))}
        </select>
      </label>
      <label>
        {tr("catalog.operation")}
        <select
          value={node.capability ?? ""}
          onChange={(e) => {
            const value = e.target.value;
            const cap = capabilities.find((c) => c.key === value);
            change({
              capability: value || undefined,
              params: undefined,
              ...(cap
                ? {
                    definition_id: cap.definition_id,
                    binding: cap.binding,
                    links: links.map((link, i) => ({
                      ...link,
                      port: cap.ports[i] ?? link.port,
                    })),
                  }
                : {}),
            });
          }}
        >
          <option value="">{tr("catalog.select")}</option>
          {operations.map((op) => (
            <option key={op} value={"builtin." + op}>
              {tr("catalog.op_" + op)}
            </option>
          ))}
          {capabilities.map((c) => (
            <option key={c.key} value={c.key}>
              {c.key} · {c.binding}
            </option>
          ))}
          {custom && !signature && (
            <option value={node.capability}>{node.capability}</option>
          )}
        </select>
      </label>
      {signature && (
        <small>
          {signature.ports.join(" + ")} → {signature.output}
        </small>
      )}
      {custom && !signature && !session.read_only && (
        <small>{tr("catalog.capabilityUnavailable")}</small>
      )}
      {builtin === "crop" && (
        <label>
          {tr("catalog.cropSize")}
          <input
            type="number"
            min="1"
            max="4096"
            value={node.params?.size ?? ""}
            placeholder={tr("catalog.autoSize")}
            onChange={(e) =>
              change({
                params: e.target.value
                  ? { size: Number(e.target.value) }
                  : undefined,
              })
            }
          />
        </label>
      )}
      {builtin === "rotate" && (
        <label>
          {tr("catalog.angle")}
          <select
            value={node.params?.angle ?? 90}
            onChange={(e) =>
              change({ params: { angle: Number(e.target.value) } })
            }
          >
            {[90, 180, 270].map((n) => (
              <option key={n} value={n}>
                {n}°
              </option>
            ))}
          </select>
        </label>
      )}
      <label>
        {tr("catalog.executor")}
        <select
          value={pull ? "pull" : (node.binding ?? "")}
          onChange={(e) =>
            change({
              binding:
                e.target.value === "pull"
                  ? "pull:"
                  : e.target.value || undefined,
            })
          }
        >
          <option value="">{tr("catalog.unconfigured")}</option>
          <option value="local" disabled={custom || links.length > 1}>
            {tr("catalog.local")}
          </option>
          <option value="pull">{tr("catalog.pull")}</option>
        </select>
      </label>
      {pull && (
        <>
          <label>
            {tr("catalog.device")}
            <input
              required
              maxLength={96}
              readOnly={!!signature}
              value={node.binding?.slice(5)}
              placeholder="device-01"
              onChange={(e) => change({ binding: "pull:" + e.target.value })}
            />
          </label>
          {links.map((link, i) => (
            <div className="wf-port" key={i}>
              {i > 0 && (
                <div className="wf-row">
                  <select
                    aria-label={tr("catalog.sourceImage") + " " + (i + 1)}
                    value={link.source}
                    onChange={(e) => setSource(e.target.value, i)}
                  >
                    {sources}
                  </select>
                  {!session.read_only && (
                    <button
                      type="button"
                      aria-label={tr("catalog.unlink")}
                      onClick={() => setSource("", i)}
                    >
                      <X />
                    </button>
                  )}
                </div>
              )}
              <label>
                {tr("catalog.targetPort")} {i + 1}
                <input
                  value={link.port}
                  maxLength={128}
                  onChange={(e) =>
                    change({
                      links: links.map((item, k) =>
                        k === i ? { ...item, port: e.target.value } : item,
                      ),
                    })
                  }
                />
              </label>
            </div>
          ))}
          {!session.read_only &&
            links.length > 0 &&
            links.length < 32 &&
            options.length > 0 && (
              <button
                type="button"
                className="wf-outline"
                onClick={() =>
                  change({
                    links: [
                      ...links,
                      {
                        port:
                          signature?.ports[links.length] ??
                          "image_" + (links.length + 1),
                        source: options[0].key,
                        output: "image",
                      },
                    ],
                  })
                }
              >
                <Plus />
                {tr("catalog.addSource")}
              </button>
            )}
        </>
      )}
    </>
  );
}
