import { createContext, useContext } from "react";
import type { CatalogReader, Session } from "@/foundation/lib/catalog-api";
import type { AppHost } from "@/foundation/lib/plugin-host";

export type Definition = {
  definition_id: string;
  key: string;
  root_message: string;
  digest: string;
};
export type Field = {
  path: number[];
  name: string;
  type: string;
  repeated: boolean;
};
export type TypeInfo = Definition & { fields: Field[]; truncated: boolean };
export type Link = {
  usage?: string;
  port: string;
  definition_id: string;
  path: number[];
};
export type GraphNode = {
  key: string;
  inputs: Link[];
  definition_id?: string;
  capability?: string;
  binding?: string;
  params?: { size?: number; angle?: number };
  links?: { port: string; source: string; output: "image" }[];
};
export type Capability = {
  interactive_image?: boolean;
  automatic_image?: boolean;
  key: string;
  binding: string;
  ports: string[];
  definition_id?: string;
  output: string;
};
export type Release = Summary & {
  version_id: string;
  digest: string;
  created_at: string;
  retired_at?: string;
  status: "published" | "retired";
  plan?: { nodes: GraphNode[] };
};
export type Draft = {
  actions?: string[];
  name: string;
  workflow_id: string;
  revision: number;
  nodes: GraphNode[];
};
export type Summary = Omit<Draft, "nodes">;
export type Target = { definition: TypeInfo; field: Field };
export type Impact = {
  digest: string;
  can_delete: boolean;
  confirmation?: string;
  impacts: {
    workflow_id: string;
    name?: string;
    revision?: number;
    active_versions?: string[];
    locations: {
      usage?: string;
      version_id?: string;
      node_key: string;
      port: string;
      kind: string;
      path: number[];
    }[];
  }[];
};
export type View = {
  kind: "definition" | "draft" | "runtime" | "releases" | "library";
  id: string;
  focusNodeKey?: string;
};
export type Translate = (key: string) => string;
type Model = {
  tr: Translate;
  api: CatalogReader;
  host?: AppHost;
  session: Session;
  definitions: Definition[];
  drafts: Summary[];
  open: (view: View) => void;
  refresh: () => Promise<void>;
  setDirty: (v: boolean) => void;
  run: (job: () => Promise<void>) => Promise<void>;
  busy: boolean;
  inspect: (target: Target) => Promise<void>;
  notify: (text: string) => void;
};
export const Context = createContext<Model | null>(null);
export function useCatalog() {
  const value = useContext(Context);
  if (!value) throw Error("Missing catalog context");
  return value;
}
export const pathText = (path: number[]) =>
  path.map((n) => `#${n}`).join(" / ");
export const isSamePath = (a: number[], b: number[]) =>
  a.join(".") === b.join(".");
export function reduceError(e: unknown, tr: Translate) {
  const codes: Record<string, string> = {
    revision_conflict: tr("catalog.revisionConflict"),
    request_conflict: tr("catalog.requestConflict"),
    already_registered: tr("catalog.alreadyRegistered"),
    capability_unavailable: tr("catalog.capabilityUnavailable"),
    recipe_retired: tr("catalog.recipeRetired"),
    unbound_node: tr("catalog.unbound"),
    confirmation_changed: tr("catalog.changed"),
    invalid_input: tr("catalog.invalidInput"),
    not_found: tr("catalog.notFoundOrUnavailable"),
    forbidden: tr("catalog.permissionDenied"),
    workflow_in_use: tr("catalog.retireActivePublicationsFirst"),
    definition_conflict: tr("catalog.definitionConflict"),
    unsupported_field_removal: tr("catalog.unsupportedRemoval"),
    unauthorized: tr("catalog.signInAgain"),
    field_in_use: tr("catalog.referencesStillExistCheckAgain"),
  };
  return (
    (e instanceof Error && codes[e.message]) || tr("catalog.requestFailed")
  );
}
