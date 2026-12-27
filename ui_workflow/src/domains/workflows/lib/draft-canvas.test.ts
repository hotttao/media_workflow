import { describe, expect, it } from "vitest";
import {
  draftNodeId,
  draftToFlowDocument,
  firstNodeIssue,
} from "./draft-canvas";

describe("draft canvas", () => {
  it("adds no synthetic nodes or dependencies to empty or multi-step drafts", () => {
    expect(draftToFlowDocument(0)).toEqual({ nodes: [], edges: [] });
    const { nodes, edges } = draftToFlowDocument(7);
    expect(edges).toEqual([]);
    expect(nodes).toHaveLength(7);
    expect(new Set(nodes.map((n) => n.id)).size).toBe(7);
    expect(
      new Set(nodes.map((n) => JSON.stringify(n.meta?.position))).size,
    ).toBe(7);
    expect(nodes.map((n) => n.id)).toEqual(nodes.map((_, i) => draftNodeId(i)));
  });
  it("allows repeated edits to keys without aliasing the selection", () => {
    const nodes = [
      { key: "write", inputs: [] },
      { key: "write", inputs: [] },
    ];
    const issue = firstNodeIssue(nodes);
    expect(issue).toEqual({ index: 1, message: "catalog.duplicateNodeKey" });
    const view = draftToFlowDocument(nodes.length);
    expect(view.nodes[0].id).not.toBe(view.nodes[1].id);
    nodes[1].key = "";
    expect(firstNodeIssue(nodes)?.index).toBe(1);
    nodes[1].key = "写".repeat(128);
    expect(firstNodeIssue(nodes)).toBeUndefined();
    expect(draftToFlowDocument(nodes.length)).toEqual(view);
  });

  it.each([
    "input",
    "node.field",
    " end",
    "start ",
  ])("flags a hidden invalid node %s", (key) => {
    expect(
      firstNodeIssue([
        { key, inputs: [] },
        { key: "selected", inputs: [] },
      ]),
    ).toEqual({ index: 0, message: "catalog.invalidNodeKey" });
  });

  it("checks input completeness and port uniqueness within each node only", () => {
    const input = { port: "input", definition_id: "source" };
    const first = { key: "first", inputs: [input] };
    const second = { key: "last", inputs: [input] };
    expect(firstNodeIssue([first, second])).toBeUndefined();
    second.inputs.push({ ...input, definition_id: "" });
    expect(firstNodeIssue([first, second])).toEqual({
      index: 1,
      message: "catalog.missingDefinition",
    });
    second.inputs[1].definition_id = "other";
    expect(firstNodeIssue([first, second])).toEqual({
      index: 1,
      message: "catalog.invalidPort",
    });
    second.inputs[1].port = "another";
    expect(firstNodeIssue([first, second])).toBeUndefined();
  });
});

describe("draft links", () => {
  it("ranks a merge after both parents and draws only actual edges", () => {
    const view = draftToFlowDocument(3, [[1, 2], [], []]);
    expect(view.edges).toEqual(
      [1, 2].map((index) => ({
        sourceNodeID: draftNodeId(index),
        targetNodeID: draftNodeId(0),
      })),
    );
    expect(view.nodes[0].meta?.position?.x).toBeGreaterThan(
      view.nodes[2].meta?.position?.x ?? 0,
    );
  });
  it("checks cycles, input types and duplicate assignments before saving", () => {
    const a = {
      key: "a",
      inputs: [],
      definition_id: "x",
      links: [{ source: "b", port: "image" }],
    };
    const b = {
      key: "b",
      inputs: [],
      definition_id: "x",
      links: [{ source: "a", port: "image" }],
    };
    expect(firstNodeIssue([a, b])?.message).toBe("catalog.cycle");
    expect(firstNodeIssue([a, { ...b, definition_id: "y" }])?.message).toBe(
      "catalog.invalidSource",
    );
    expect(
      firstNodeIssue([{ ...a, links: [...a.links, ...a.links] }, b])?.message,
    ).toBe("catalog.invalidPort");
  });
});
