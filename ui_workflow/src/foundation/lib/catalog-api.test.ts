import { afterEach, expect, test, vi } from "vitest";
import { Catalog, canWrite } from "./catalog-api";

const owner = {
  owner: "infra-user",
  read_only: false,
  write_operations: ["save_workflow_draft"],
};
function fixture() {
  const send = vi.fn();
  vi.stubGlobal("fetch", send);
  const expired = vi.fn();
  const client = new Catalog(expired, "bound-workspace");
  send.mockResolvedValueOnce(Response.json(owner));
  return { send, expired, client };
}

afterEach(() => vi.unstubAllGlobals());

test("the panel cannot log in or log out directly", async () => {
  const { send, client } = fixture();
  await expect(client.session("POST", "ignored")).rejects.toThrow("forbidden");
  await expect(client.session("DELETE")).rejects.toThrow("forbidden");
  expect(send).not.toHaveBeenCalled();
  expect(await client.session()).toEqual(owner);
  expect(send).toHaveBeenCalledWith(
    "/_saas/media-workflow/session",
    expect.objectContaining({
      method: "GET",
      headers: expect.objectContaining({ "X-Workspace-ID": "bound-workspace" }),
    }),
  );
});

test("focus and missing business objects preserve the same editor", async () => {
  const { send, client, expired } = fixture();
  await client.session();
  send.mockResolvedValueOnce(Response.json(owner));
  await Promise.all([client.revalidate(), client.revalidate()]);
  expect(send).toHaveBeenCalledTimes(2);
  send
    .mockResolvedValueOnce(
      Response.json({ code: "unknown_tool" }, { status: 404 }),
    )
    .mockResolvedValueOnce(Response.json(owner));
  await expect(client.call("missing", {})).rejects.toThrow("unknown_tool");
  expect(expired).not.toHaveBeenCalled();
  expect(send).toHaveBeenCalledTimes(4);
});

test.each([
  401, 403, 404,
])("session loss %i aborts stale responses", async (status) => {
  const { send, client, expired } = fixture();
  await client.session();
  let finish!: (reply: Response) => void;
  const slow = new Promise<Response>((resolve) => {
    finish = resolve;
  });
  send
    .mockReturnValueOnce(slow)
    .mockResolvedValueOnce(Response.json({ code: "denied" }, { status }));
  const pending = client.call("list_definitions", {});
  await client.revalidate();
  finish(Response.json({ data: "private" }));
  await expect(pending).rejects.toThrow();
  expect(expired).toHaveBeenCalledOnce();
});

test.each([
  { ...owner, owner: "other" },
  { ...owner, read_only: true },
  { ...owner, write_operations: ["delete_workflow_draft"] },
])("identity change clears the prior panel", async (next) => {
  const { send, client, expired } = fixture();
  await client.session();
  send.mockResolvedValueOnce(Response.json(next));
  await client.revalidate();
  expect(expired).toHaveBeenCalledOnce();
});

test("no write action follows from read_only=false alone", () => {
  expect(
    canWrite({ owner: owner.owner, read_only: false }, "save_workflow_draft"),
  ).toBe(false);
  expect(canWrite({ ...owner, read_only: true }, "save_workflow_draft")).toBe(
    false,
  );
});

test("an unknown proxy outcome keeps the panel request key until success", async () => {
  const { send, client } = fixture();
  await client.session();
  send
    .mockResolvedValueOnce(
      Response.json({ code: "upstream_timeout" }, { status: 504 }),
    )
    .mockResolvedValueOnce(Response.json({ data: { revision: 1 } }))
    .mockResolvedValueOnce(Response.json({ data: { revision: 1 } }));
  const create = () =>
    client.call("save_workflow_draft", { name: "Draft", nodes: [] }, true);
  await expect(create()).rejects.toThrow("internal_error");
  await create();
  await create();
  const [original, retry, next] = send.mock.calls
    .slice(1)
    .map(([, req]) => JSON.parse(req.body).request_key);
  expect(original).toBeTruthy();
  expect(retry).toBe(original);
  expect(next).not.toBe(original);
});
