import type { WorkflowJSON } from "@flowgram.ai/free-layout-editor";

export type DraftCard = {
  title: string;
  subtitle: string;
  bindingCount: number;
  sources?: number[];
};

// Keys are editable and can temporarily be blank or collide. The graph is
// rebuilt on insertion/removal, while text edits keep the same canvas IDs.
export function draftNodeId(index: number) {
  return `draft-${index}`;
}

// Map stable editor indices to real edges. Rank children after their
// sources even when a draft lists the downstream node first.
export function draftToFlowDocument(
  count: number,
  sources: number[][] = [],
): WorkflowJSON {
  const edges: WorkflowJSON["edges"] = [];
  const depth = new Map<number, number>();
  const rows = new Map<number, number>();
  function level(index: number): number {
    if (depth.has(index)) return depth.get(index) ?? 0;
    // Invalid intermediate states should never recurse forever.
    depth.set(index, 0);
    const value = Math.max(
      0,
      ...(sources[index] ?? []).map((source) => level(source) + 1),
    );
    depth.set(index, value);
    return value;
  }
  sources.forEach((links, index) => {
    for (const source of new Set(links)) {
      if (source >= 0 && source < count && source !== index)
        edges.push({
          sourceNodeID: draftNodeId(source),
          targetNodeID: draftNodeId(index),
        });
    }
  });
  const columns = Math.ceil(Math.sqrt(count));
  return {
    nodes: Array.from({ length: count }, (_, index) => {
      const rank = edges.length ? level(index) : index % columns;
      const row = rows.get(rank) ?? 0;
      rows.set(rank, row + 1);
      return {
        id: draftNodeId(index),
        type: "draft_step",
        meta: { position: { x: 64 + rank * 320, y: 56 + row * 170 } },
        data: { index },
      };
    }),
    edges,
  };
}

type DraftNode = {
  key: string;
  links?: { source: string; port: string }[];
  definition_id?: string;
  inputs: { port: string; definition_id: string }[];
};

function invalidKey(value: string) {
  return !value || value.trim() !== value || value.includes(".");
}

// Only the selected step has form controls. Check the others as well, so
// saving can reopen the first invalid step without losing any pending edits.
export function firstNodeIssue(nodes: DraftNode[]) {
  const keys = new Set<string>();
  for (const [index, node] of nodes.entries()) {
    if (invalidKey(node.key) || node.key === "input")
      return { index, message: "catalog.invalidNodeKey" };
    if (keys.has(node.key))
      return { index, message: "catalog.duplicateNodeKey" };
    keys.add(node.key);
    const ports = new Set<string>();
    for (const link of node.links ?? []) {
      if (invalidKey(link.port) || ports.has(link.port))
        return { index, message: "catalog.invalidPort" };
      ports.add(link.port);
      const source = nodes.find((n) => n.key === link.source);
      if (
        !source ||
        source === node ||
        (node.definition_id &&
          source.definition_id &&
          node.definition_id !== source.definition_id)
      )
        return { index, message: "catalog.invalidSource" };
    }
    if (node.definition_id) ports.add("image");
    for (const { port, definition_id } of node.inputs) {
      if (!definition_id)
        return { index, message: "catalog.missingDefinition" };
      if (invalidKey(port) || ports.has(port))
        return { index, message: "catalog.invalidPort" };
      ports.add(port);
    }
  }

  const seen = new Set<string>();
  const path = new Set<string>();
  const byKey = new Map(nodes.map((node) => [node.key, node]));
  function visit(key: string): boolean {
    if (path.has(key)) return true;
    if (seen.has(key)) return false;
    path.add(key);
    if (byKey.get(key)?.links?.some((link) => visit(link.source))) return true;
    path.delete(key);
    seen.add(key);
    return false;
  }
  for (const [index, node] of nodes.entries())
    if (visit(node.key)) return { index, message: "catalog.cycle" };
}
