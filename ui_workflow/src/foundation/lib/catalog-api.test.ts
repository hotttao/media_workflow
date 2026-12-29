import { afterEach, expect, test, vi } from "vitest";
import { Catalog } from "./catalog-api";

const owner = { owner: "infra-user", read_only: false };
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
])("identity change clears the prior panel", async (next) => {
  const { send, client, expired } = fixture();
  await client.session();
  send.mockResolvedValueOnce(Response.json(next));
  await client.revalidate();
  expect(expired).toHaveBeenCalledOnce();
});
