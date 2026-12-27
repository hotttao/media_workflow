export type Session = { owner: string; read_only: boolean };
type Page<T> = { items: T[]; next_after?: string };
export class RequestError extends Error {
  readonly details?: unknown;
  constructor(publicCode: string, details?: unknown) {
    super(publicCode);
    this.details = details;
  }
}
export class Catalog {
  private readonly base: string;
  private readonly headers: Record<string, string>;
  private readonly aborted = new AbortController();
  private readonly expired: () => void;
  private readonly retries = new Map<string, string>();
  constructor(expired: () => void, workspace?: string) {
    this.expired = expired;
    this.base = workspace ? "/_saas/media-workflow" : "/api";
    this.headers = workspace ? { "X-Workspace-ID": workspace } : {};
  }
  close() {
    this.aborted.abort();
  }
  async session(method = "GET", token?: string): Promise<Session> {
    return this.request("/session", method, token ? { token } : undefined);
  }
  private async request(path: string, method: string, payload?: unknown) {
    const response = await fetch(this.base + path, {
      method,
      credentials: "same-origin",
      headers: {
        ...this.headers,
        Accept: "application/json",
        ...(payload ? { "Content-Type": "application/json" } : {}),
      },
      signal: this.aborted.signal,
      body: payload ? JSON.stringify(payload) : undefined,
    });

    if (response.status === 401 || (path === "/session" && method !== "GET"))
      this.retries.clear();
    if (response.status === 401) this.expired();
    if (response.status === 204) return;
    const item = await response.json().catch(() => ({ code: "bad_response" }));
    if (!response.ok || item.code)
      throw new RequestError(item.code || "request_failed", item.details);
    return item;
  }
  async call<T>(name: string, input: object = {}, write = false): Promise<T> {
    // Keep a retry key only for an indeterminate write, never for a new user decision.
    const signature = write ? JSON.stringify([name, input]) : "";
    const key = write
      ? (this.retries.get(signature) ?? crypto.randomUUID())
      : undefined;
    if (key) this.retries.set(signature, key);
    try {
      const row = await this.request("/catalog", "POST", {
        name,
        input,
        request_key: key,
      });
      if (!row || !("data" in row)) throw new RequestError("bad_response");
      this.retries.delete(signature);
      return row.data;
    } catch (e) {
      if (
        e instanceof RequestError &&
        !["internal_error", "bad_response"].includes(e.message)
      )
        this.retries.delete(signature);
      throw e;
    }
  }
  async list<T>(name: string, extra: object = {}): Promise<T[]> {
    const all: T[] = [];
    let after: string | undefined;
    do {
      const page: Page<T> = await this.call(name, {
        ...extra,
        limit: 50,
        after,
      });
      all.push(...page.items);
      if (page.next_after && after === page.next_after)
        throw new RequestError("bad_response");
      after = page.next_after;
    } while (after);
    return all;
  }
}
