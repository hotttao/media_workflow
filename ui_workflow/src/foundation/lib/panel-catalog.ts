import { CatalogReader, RequestError } from "./catalog-api";
import { type AppHost, validId } from "./plugin-host";

// Closed set of commands. There is deliberately no generic proxy, login or
// fetch fallback on the App path.
const actions = new Map([
  ["list_workflow_drafts", "draft.list"],
  ["get_workflow_draft", "draft.get"],
  ["create_workflow_draft", "draft.create"],
  ["save_workflow_draft", "draft.save"],
  ["list_definitions", "definition.list"],
  ["describe_definition", "definition.get"],
  ["list_workflow_capabilities", "capability.list"],
  ["list_workflow_releases", "release.list"],
  ["get_workflow_release", "release.get"],
  ["list_jobs", "job.list"],
  ["get_job", "job.get"],
  ["list_resources", "resource.list"],
  ["get_resource", "resource.get"],
  ["trace_resource", "resource.trace"],
]);
const ids: Record<string, string> = {
  "draft.get": "workflow_id",
  "definition.get": "definition_id",
  "release.get": "version_id",
  "job.get": "job_id",
  "resource.get": "resource_id",
  "resource.trace": "resource_id",
};
type Row = Record<string, unknown>;
function revision(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0;
}

function validResponse(action: string, input: Row, data: Row) {
  if (!data || typeof data !== "object" || Array.isArray(data) || data.code)
    return false;
  if (action === "draft.list")
    return (
      Array.isArray(data.items) &&
      data.items.every(
        (row) =>
          validId(row?.workflow_id) &&
          revision(row.revision) &&
          typeof row.name === "string",
      )
    );
  if (action.endsWith(".list")) return Array.isArray(data.items);
  if (action === "resource.trace")
    return (
      Array.isArray(data.edges) &&
      Array.isArray(data.resources) &&
      data.resources[0]?.resource_id === input.resource_id
    );
  const id = ids[action];
  if (id && input[id] !== data[id]) return false;
  switch (action) {
    case "draft.create":
      return validId(data.workflow_id) && data.revision === 1;
    case "draft.save":
      return (
        data.workflow_id === input.workflow_id &&
        revision(input.expected_revision) &&
        data.revision === input.expected_revision + 1
      );
    case "draft.get":
      return (
        revision(data.revision) &&
        typeof data.name === "string" &&
        (data.actions === undefined || Array.isArray(data.actions)) &&
        Array.isArray(data.nodes) &&
        data.nodes.every(
          (node) =>
            typeof node?.key === "string" &&
            Array.isArray(node.inputs) &&
            node.inputs.every((port: Row) => Array.isArray(port?.path)),
        )
      );
    case "resource.get":
      return !("content_base64" in data);
    default:
      return true;
  }
}

export class PanelCatalog extends CatalogReader {
  readonly host: AppHost;
  private readonly controller = new AbortController();
  private pending?: { signature: string; key: string };
  constructor(host: AppHost) {
    super();
    this.host = host;
  }
  close() {
    this.controller.abort();
    this.discardIntent();
  }
  discardIntent() {
    this.pending = undefined;
  }
  async call<T>(name: string, payload: object = {}, write = false): Promise<T> {
    const action = actions.get(name);
    const input = payload as Row;
    const signal = this.controller.signal;
    signal.throwIfAborted();
    if (
      !action ||
      !this.host.actions.includes(action) ||
      write !== (action === "draft.create" || action === "draft.save")
    )
      throw new RequestError("forbidden");
    if (
      (ids[action] && !validId(input[ids[action]])) ||
      "include_content" in input ||
      "request_key" in input
    )
      throw new RequestError("invalid_input");
    let body = payload;
    if (write) {
      const update = action === "draft.save";
      const fields = update
        ? ["workflow_id", "expected_revision", "name", "nodes"]
        : ["name", "nodes"];
      if (
        Object.keys(input).some((field) => !fields.includes(field)) ||
        typeof input.name !== "string" ||
        !Array.isArray(input.nodes) ||
        (update &&
          (!validId(input.workflow_id) || !revision(input.expected_revision)))
      )
        throw new RequestError("invalid_input");
      // Freeze the intent until a definitive response. Only an explicit
      // retry of the same body may reuse a key after lost acknowledgement.
      const signature = JSON.stringify([name, input]);
      if (this.pending && this.pending.signature !== signature)
        throw new RequestError("write_unknown");
      this.pending ??= { signature, key: crypto.randomUUID() };
      body = { ...input, request_key: this.pending.key };
    }
    try {
      const data = await this.host.invoke(action, body, signal);
      signal.throwIfAborted();
      if (!validResponse(action, input, data as Row))
        throw new RequestError("bad_response");
      if (write) this.pending = undefined;
      return data as T;
    } catch (error) {
      signal.throwIfAborted();
      const e = error as {
        kind?: string;
        code?: string;
        details?: unknown;
        status?: number;
      };
      if (write && e?.kind !== "rejected")
        throw new RequestError("write_unknown");
      if (write) this.pending = undefined;
      if (error instanceof RequestError) throw error;
      const byStatus: Record<number, string> = {
        401: "unauthorized",
        403: "forbidden",
        404: "not_found",
      };
      throw new RequestError(
        byStatus[e?.status ?? 0] ?? e?.code ?? "request_failed",
        e?.details,
      );
    }
  }
}
