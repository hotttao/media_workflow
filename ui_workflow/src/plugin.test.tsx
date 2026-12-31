import {
  act,
  cleanup,
  fireEvent,
  render,
  waitFor,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import i18n from "@/foundation/lib/i18n";
import { PanelCatalog } from "@/foundation/lib/panel-catalog";
import {
  type AppHost,
  hostApi,
  type PanelTarget,
  type PluginPanelProps,
  validPanel,
} from "@/foundation/lib/plugin-host";
import { WorkflowPanel } from "./plugin";

vi.mock("@/domains/workflows/components/workflow-graph", () => ({
  WorkflowGraph: () => null,
}));

function required<T>(node: T | undefined | null): T {
  if (node == null) throw new Error("Missing panel control");
  return node;
}
const id = "01234567-9abc-4def-8000-abcdef012345";
const other = "11234567-9abc-4def-8000-abcdef012345";
const target = { kind: "draft", workflow_id: id } as const;
const draft = {
  workflow_id: id,
  name: "Storyboard",
  revision: 1,
  nodes: [
    { key: "opening", inputs: [] },
    { key: "close", inputs: [] },
  ],
};
function makeHost(...actions: string[]) {
  return {
    hostApi,
    actions,
    invoke: vi.fn<AppHost["invoke"]>(),
    onNavigate: vi.fn(),
    onClose: vi.fn(),
    onDirtyChange: vi.fn(),
    onSaved: vi.fn(),
  } satisfies AppHost;
}
const mount = (host: AppHost, target?: PanelTarget) => {
  const result = render(
    <WorkflowPanel host={host} target={target} instanceId="one" />,
  );
  const root = result.container.firstElementChild?.shadowRoot;
  if (!root) throw Error("missing shadow root");
  const name = () => root.querySelector<HTMLInputElement>(".wf-tools input");
  const submit = () =>
    root.querySelector<HTMLButtonElement>("button[type=submit]");
  return { ...result, root, name, submit };
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("rejects missing, mixed, incompatible and invalid targets without standalone fallback", () => {
  const fetch = vi.fn();
  vi.stubGlobal("fetch", fetch);
  const host = makeHost("draft.get");
  const app = { instanceId: "x", host };
  for (const props of [
    {},
    { instanceId: "x" },
    { ...app, workspaceId: "test" },
    { ...app, host: { ...host, hostApi: "future" } },
    { ...app, target: { kind: "draft", workflow_id: "new" } },
    { ...app, target: { kind: "bad" } },
    { ...app, target: { kind: "job" } },
  ]) {
    const bad = props as PluginPanelProps;
    expect(validPanel(bad)).toBe(false);
    render(<WorkflowPanel {...bad} />);
  }
  expect(validPanel({ workspaceId: "workspace", instanceId: "one" })).toBe(
    true,
  );
  expect(host.invoke).not.toHaveBeenCalled();
  expect(fetch).not.toHaveBeenCalled();
});

test("direct read, missing focus and another instance stay isolated with no list or write", async () => {
  const fetch = vi.fn();
  vi.stubGlobal("fetch", fetch);
  const host = makeHost("draft.get", "draft.create", "draft.list");
  host.invoke.mockImplementation(async (action) => {
    if (action !== "draft.get") throw Error();
    return draft;
  });
  const a = mount(host, { ...target, focusNodeKey: "gone" });
  const b = makeHost("draft.get", "draft.save");
  b.invoke.mockResolvedValue(draft);
  const second = mount(b, { ...target, focusNodeKey: "close" });
  await waitFor(() => expect(a.name()?.value).toBe("Storyboard"));
  expect(a.name()?.disabled).toBe(true);
  expect(a.submit()).toBeNull();
  expect(a.root.querySelector(".wf-note")?.textContent).toBe(
    i18n.t("catalog.nodeGone"),
  );
  expect(a.root.querySelector("[data-testid=draft-inspector]")).toBeNull();
  expect(
    second.root.querySelector<HTMLInputElement>(
      "[data-testid=draft-inspector] input",
    )?.value,
  ).toBe("close");
  fireEvent.change(required(second.name()), {
    target: { value: "Local only" },
  });
  expect(a.name()?.value).toBe("Storyboard");
  expect(b.onDirtyChange).toHaveBeenCalledWith(true);
  expect(host.onDirtyChange).not.toHaveBeenCalled();
  expect(host.invoke).toHaveBeenCalledOnce();
  expect(host.invoke).toHaveBeenCalledWith(
    "draft.get",
    { workflow_id: id },
    expect.any(AbortSignal),
  );
  expect(fetch).not.toHaveBeenCalled();
});

test.each([
  { ...draft, revision: 0 },
  { ...draft, workflow_id: other },
  undefined,
])("invalid draft results cannot become new editors", async (row) => {
  const host = makeHost("draft.get", "draft.create", "draft.save");
  host.invoke.mockResolvedValue(row);
  const panel = mount(host, target);
  await waitFor(() =>
    expect(panel.root.querySelector("[role=status]")?.textContent).toBe(
      i18n.t("catalog.requestFailed"),
    ),
  );
  expect(panel.submit()).toBeNull();
  expect(host.invoke).toHaveBeenCalledOnce();
});

test("explicit new draft, lost receipt and manual recovery reuse the same intent", async () => {
  const host = makeHost("draft.list", "draft.create", "draft.get");
  host.invoke
    .mockResolvedValueOnce({ items: [] })
    .mockRejectedValueOnce({ kind: "unknown" })
    .mockResolvedValueOnce(draft);
  const panel = mount(host);
  const button = (key: string) =>
    [...panel.root.querySelectorAll("button")].find(
      (el) => el.textContent?.trim() === i18n.t(key),
    );
  await waitFor(() => expect(button("catalog.newDraft")?.disabled).toBe(false));
  fireEvent.click(required(button("catalog.newDraft")));
  expect(host.invoke).toHaveBeenCalledOnce();
  fireEvent.change(required(panel.name()), { target: { value: "Storyboard" } });
  fireEvent.click(required(panel.submit()));
  await waitFor(() => expect(button("catalog.recoverWrite")).toBeTruthy());
  expect(panel.name()?.disabled).toBe(true);
  expect(host.onSaved).not.toHaveBeenCalled();
  expect(host.invoke).toHaveBeenCalledTimes(2);
  fireEvent.click(required(button("catalog.recoverWrite")));
  await waitFor(() =>
    expect(host.onSaved).toHaveBeenCalledWith({ ...target, revision: 1 }),
  );
  expect(host.onDirtyChange).toHaveBeenLastCalledWith(false);
  expect(host.onNavigate).toHaveBeenCalledWith(target);
  const [, first, retry] = host.invoke.mock.calls;
  expect(first[0]).toBe("draft.create");
  expect(first[1]).toEqual({
    name: "Storyboard",
    nodes: [],
    request_key: expect.any(String),
  });
  expect(retry[1]).toEqual(first[1]);
});

test("save conflict preserves local edits and offers current revision for comparison", async () => {
  const host = makeHost("draft.get", "draft.save");
  host.invoke
    .mockResolvedValueOnce(draft)
    .mockRejectedValueOnce({ kind: "rejected", code: "revision_conflict" })
    .mockResolvedValueOnce({ ...draft, name: "Server", revision: 2 });
  const panel = mount(host, target);
  await waitFor(() => expect(panel.name()?.value).toBe("Storyboard"));
  fireEvent.change(required(panel.name()), { target: { value: "Local" } });
  fireEvent.click(required(panel.submit()));
  await waitFor(() =>
    expect(panel.root.querySelector("pre")?.textContent).toContain("Server"),
  );
  expect(panel.name()?.value).toBe("Local");
  expect(panel.submit()?.disabled).toBe(true);
  expect(host.invoke.mock.calls[1]).toMatchObject([
    "draft.save",
    {
      name: "Local",
      nodes: draft.nodes,
      workflow_id: id,
      expected_revision: 1,
      request_key: expect.any(String),
    },
    expect.any(AbortSignal),
  ]);
  expect(host.onSaved).not.toHaveBeenCalled();
});

test("successful save advances the revision and publishes only a reference", async () => {
  const host = makeHost("draft.get", "draft.save");
  host.invoke
    .mockResolvedValueOnce(draft)
    .mockResolvedValueOnce({ ...draft, revision: 2, name: "Updated" });
  const panel = mount(host, target);
  await waitFor(() => expect(panel.name()?.value).toBe("Storyboard"));
  fireEvent.change(required(panel.name()), { target: { value: "Updated" } });
  fireEvent.click(required(panel.submit()));
  await waitFor(() =>
    expect(host.onSaved).toHaveBeenCalledWith({ ...target, revision: 2 }),
  );
  expect(panel.root.querySelector(".wf-title small")?.textContent).toMatch(
    /2$/,
  );
  expect(host.onDirtyChange).toHaveBeenLastCalledWith(false);
  fireEvent.click(
    required(
      panel.root.querySelector<HTMLButtonElement>(
        ".wf-topbar > button:last-child",
      ),
    ),
  );
  expect(host.onClose).toHaveBeenCalledOnce();
});

test("a resource-specific read grant can narrow host actions", async () => {
  const host = makeHost("draft.get", "draft.save", "draft.create");
  host.invoke.mockResolvedValue({ ...draft, actions: ["draft.get"] });
  const panel = mount(host, target);
  await waitFor(() => expect(panel.name()?.disabled).toBe(true));
  expect(panel.submit()).toBeNull();
  expect(host.invoke).toHaveBeenCalledOnce();
});

test("cancel a new draft without writing and keep language switches local to the view", async () => {
  const host = makeHost("draft.list", "draft.get", "draft.create");
  host.invoke.mockResolvedValue({ items: [] });
  const panel = mount(host);
  const button = () =>
    [...panel.root.querySelectorAll("button")].find(
      (el) => el.textContent?.trim() === i18n.t("catalog.newDraft"),
    );
  await waitFor(() => expect(button()?.disabled).toBe(false));
  fireEvent.click(required(button()));
  const initial = i18n.language;
  await act(async () => {
    await i18n.changeLanguage(initial === "en-US" ? "zh-CN" : "en-US");
  });
  expect(panel.submit()?.textContent).toContain(i18n.t("catalog.saveDraft"));
  await act(async () => {
    await i18n.changeLanguage(initial);
  });
  fireEvent.click(required(panel.root.querySelector("nav button")));
  await waitFor(() => expect(button()?.disabled).toBe(false));
  expect(host.invoke.mock.calls.map((call) => call[0])).toEqual([
    "draft.list",
    "draft.list",
  ]);
});

test.each([
  [
    "release.get",
    { kind: "release", version_id: id },
    {
      version_id: id,
      name: "Release",
      revision: 2,
      status: "retired",
      plan: { nodes: [] },
    },
  ],
  [
    "resource.get",
    { kind: "resource", resource_id: id },
    { resource_id: id, name: "Image", mime_type: "image/jpeg" },
  ],
  [
    "job.get",
    { kind: "job", job_id: id },
    { job_id: id, name: "Render", status: "succeeded", steps: [] },
  ],
] as const)("exact %s targets never fall back to a mutable draft", async (action, where, data) => {
  const host = makeHost(action, "draft.get", "draft.save");
  host.invoke.mockResolvedValue(data);
  const panel = mount(host, where);
  await waitFor(() =>
    expect(panel.root.querySelector("article h2")?.textContent).toBe(data.name),
  );
  expect(host.invoke.mock.calls.map((call) => call[0])).toEqual([action]);
  expect(panel.submit()).toBeNull();
});

test("manual selection remains linked to its job even without source images", async () => {
  const host = makeHost("resource.get", "resource.trace", "job.get");
  const image = {
    resource_id: id,
    name: "Cup",
    mime_type: "image/png",
    job_id: other,
    evidence_kind: "user_selection",
  };
  host.invoke.mockResolvedValueOnce(image).mockResolvedValueOnce({
    resources: [image],
    edges: [],
  });
  const { root } = mount(host, { kind: "resource", resource_id: id });
  await waitFor(() =>
    expect(root.textContent).toContain(i18n.t("runtime.userSelection")),
  );
  const click = (label: string) =>
    fireEvent.click(
      required(
        Array.from(root.querySelectorAll("button")).find(
          (b) => b.textContent === label,
        ),
      ),
    );
  click(i18n.t("runtime.lineage"));
  await waitFor(() =>
    expect(root.textContent).toContain(i18n.t("runtime.noEdges")),
  );
  click(other);
  expect(host.onNavigate).toHaveBeenCalledWith({ kind: "job", job_id: other });
});

test("switching target disposes the prior client and ignores late results", async () => {
  const host = makeHost("draft.get");
  let finish!: (value: unknown) => void;
  const prior = new Promise<unknown>((resolve) => {
    finish = resolve;
  });
  host.invoke
    .mockReturnValueOnce(prior)
    .mockResolvedValueOnce({ ...draft, workflow_id: other, name: "Other" });
  const panel = mount(host, target);
  panel.rerender(
    <WorkflowPanel
      instanceId="one"
      host={host}
      target={{ kind: "draft", workflow_id: other }}
    />,
  );
  await waitFor(() => expect(panel.name()?.value).toBe("Other"));
  await act(async () => {
    finish(draft);
    await prior;
  });
  expect(host.invoke.mock.calls[0][2].aborted).toBe(true);
  expect(panel.name()?.value).toBe("Other");
});

test("only explicit actions can reach the App and late replies fail after disposal", async () => {
  const host = makeHost(
    "draft.get",
    "draft.create",
    "draft.save",
    "workflow.publish",
    "resource.get",
  );
  const api = new PanelCatalog(host);
  await expect(
    api.call("save_workflow_draft", { name: "x", nodes: [] }, true),
  ).rejects.toThrow("invalid_input");
  await expect(
    api.call(
      "create_workflow_draft",
      { name: "x", nodes: [], workflow_id: id },
      true,
    ),
  ).rejects.toThrow("invalid_input");
  await expect(
    api.call("publish_workflow", { workflow_id: id }, true),
  ).rejects.toThrow("forbidden");
  await expect(
    api.call("get_resource", { resource_id: id, include_content: true }),
  ).rejects.toThrow("invalid_input");
  await expect(api.list("list_jobs")).rejects.toThrow("forbidden");
  expect(host.invoke).not.toHaveBeenCalled();
  host.invoke.mockResolvedValue(draft);
  const pending = api.call("get_workflow_draft", { workflow_id: id });
  api.close();
  await expect(pending).rejects.toThrow();
  expect(host.invoke.mock.calls[0][2].aborted).toBe(true);
});

function mountWorkspace(writes: string[], rows: Record<string, unknown> = {}) {
  const calls: { name: string; input: unknown; request_key?: string }[] = [];
  vi.stubGlobal("fetch", async (url: string, request: RequestInit) => {
    if (url === "/_saas/media-workflow/session")
      return Response.json({
        owner: "viewer",
        read_only: false,
        write_operations: writes,
      });
    const query = JSON.parse(String(request.body));
    calls.push(query);
    const data: Record<string, unknown> = {
      list_workflow_drafts: { items: [draft] },
      get_workflow_draft: draft,
      ...rows,
    };
    return Object.hasOwn(data, query.name)
      ? Response.json({ data: data[query.name] })
      : Response.json({ code: "forbidden" }, { status: 403 });
  });
  const { container } = render(
    <WorkflowPanel workspaceId="workspace" instanceId="one" />,
  );
  const root = required(container.firstElementChild?.shadowRoot);
  const button = (key: string) =>
    [...root.querySelectorAll("button")].find(
      (button) => button.textContent?.trim() === i18n.t(key),
    );
  return { root, button, calls };
}

test.each([
  ["save_workflow_draft", true, false, false],
  ["publish_workflow", false, true, false],
  ["delete_workflow_draft", false, false, true],
])("a panel with only %s keeps its draft list when definitions are denied", async (write, save, publish, remove) => {
  const { root, button, calls } = mountWorkspace([write]);
  await waitFor(() => expect(root.textContent).toContain(draft.name));
  expect(root.querySelector("[role=alert]")).toBeNull();
  expect(!!button("catalog.newDraft")).toBe(save);
  fireEvent.click(required(root.querySelector(".media-resource-row")));
  await waitFor(() =>
    expect(root.querySelector(".wf-title h1")?.textContent).toBe(draft.name),
  );
  expect(!!button("catalog.saveDraft")).toBe(save);
  expect(!!button("catalog.publish")).toBe(publish);
  expect(!!button("catalog.deleteDraft")).toBe(remove);
  expect(
    root.querySelector<HTMLInputElement>(".wf-tools input")?.disabled,
  ).toBe(!save);
  if (save) {
    fireEvent.click(required(button("catalog.saveDraft")));
    await waitFor(() =>
      expect(calls.find((c) => c.name === write)).toEqual({
        name: write,
        input: {
          workflow_id: id,
          expected_revision: 1,
          name: draft.name,
          nodes: draft.nodes,
        },
        request_key: expect.any(String),
      }),
    );
    await waitFor(() =>
      expect(button("catalog.saveDraft")?.disabled).toBe(false),
    );
    expect(root.querySelector("[role=alert]")).toBeTruthy();
  }
});

test("Infra starts a draft with save and no target even when optional lookups are denied", async () => {
  const { root, button, calls } = mountWorkspace(["save_workflow_draft"]);
  await waitFor(() => expect(button("catalog.newDraft")?.disabled).toBe(false));
  fireEvent.click(required(button("catalog.newDraft")));
  fireEvent.change(required(root.querySelector(".wf-tools input")), {
    target: { value: "New" },
  });
  fireEvent.click(required(button("catalog.saveDraft")));
  await waitFor(() =>
    expect(calls.filter((c) => c.request_key)).toEqual([
      {
        name: "save_workflow_draft",
        input: { name: "New", nodes: [] },
        request_key: expect.any(String),
      },
    ]),
  );
});

test("an unrelated writing grant does not enable schema registration, recipe edits or retries", async () => {
  const { root, button } = mountWorkspace(["save_workflow_draft"], {
    list_workflow_recipes: {
      items: [
        {
          recipe_id: id,
          version_id: other,
          name: "Shared recipe",
          status: "published",
        },
      ],
    },
    list_jobs: {
      items: [
        {
          job_id: id,
          version_id: other,
          name: "Failed job",
          status: "failed",
          steps: [],
          inputs: {},
          outputs: {},
        },
      ],
    },
  });
  await waitFor(() => expect(root.textContent).toContain(draft.name));
  const openTab = (key: string) =>
    fireEvent.click(
      required(
        [...root.querySelectorAll("nav button")].find((el) =>
          el.textContent?.includes(i18n.t(key)),
        ),
      ),
    );
  openTab("catalog.definitions");
  expect(button("catalog.newDefinition")).toBeUndefined();
  expect(root.querySelector("[role=alert]")?.textContent).toContain(
    i18n.t("catalog.permissionDenied"),
  );
  openTab("catalog.library");
  await waitFor(() => expect(root.textContent).toContain("Shared recipe"));
  expect(button("catalog.copyRecipe")).toBeUndefined();
  expect(button("catalog.withdrawRecipe")).toBeUndefined();
  openTab("catalog.runtime");
  await waitFor(() => expect(root.textContent).toContain("Failed job"));
  expect(button("runtime.retry")).toBeUndefined();
});

test("automatic image signatures appear in the library and stay out of the canvas", async () => {
  const base = { binding: "pull:device", output: "image", ports: ["images"] };
  const { root, button, calls } = mountWorkspace(["save_workflow_draft"], {
    list_workflow_capabilities: {
      items: [
        { ...base, key: "example.auto", automatic_image: true },
        { ...base, key: "example.manual", interactive_image: true },
        { ...base, key: "example.transform", ports: ["image"] },
      ],
    },
  });
  await waitFor(() => expect(root.textContent).toContain(draft.name));
  fireEvent.click(required(root.querySelector(".media-resource-row")));
  await waitFor(() =>
    expect(
      root.querySelector('option[value="example.transform"]'),
    ).toBeTruthy(),
  );
  expect(root.querySelector('option[value="example.auto"]')).toBeNull();
  expect(root.querySelector('option[value="example.manual"]')).toBeNull();
  fireEvent.click(required(button("catalog.library")));
  await waitFor(() =>
    expect(root.textContent).toContain(i18n.t("catalog.automaticImage")),
  );
  expect(root.textContent).toContain(i18n.t("catalog.interactiveImage"));
  expect(calls.some((c) => c.request_key)).toBe(false);
});

test("automatic delivery is identified separately from user selection", async () => {
  const host = makeHost("resource.get");
  host.invoke.mockResolvedValue({
    resource_id: id,
    name: "Result",
    mime_type: "image/png",
    job_id: other,
    evidence_kind: "worker_generated",
  });
  const { root } = mount(host, { kind: "resource", resource_id: id });
  await waitFor(() =>
    expect(root.textContent).toContain(i18n.t("runtime.workerGenerated")),
  );
  expect(root.textContent).not.toContain(i18n.t("runtime.userSelection"));
});
