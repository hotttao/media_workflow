export type Session = {
  owner: string;
  read_only: boolean;
  write_operations?: string[];
};
export function canWrite(session: Session, ...names: string[]) {
  return (
    !session.read_only &&
    Array.isArray(session.write_operations) &&
    names.some((name) => session.write_operations?.includes(name))
  );
}

type Page<T> = { items: T[]; next_after?: string };
export class RequestError extends Error {
  readonly details?: unknown;
  constructor(publicCode: string, details?: unknown) {
    super(publicCode);
    this.details = details;
  }
}
export abstract class CatalogReader {
  abstract call<T>(name: string, input?: object, write?: boolean): Promise<T>;
  async list<T>(name: string, extra: object = {}): Promise<T[]> {
    const all: T[] = [];
    let after: string | undefined;
    do {
      const page: Page<T> = await this.call(name, {
        ...extra,
        limit: 50,
        ...(after ? { after } : {}),
      });
      all.push(...page.items);
      if (page.next_after && after === page.next_after)
        throw new RequestError("bad_response");
      after = page.next_after;
    } while (after);
    return all;
  }
}

export class Catalog extends CatalogReader {
  private readonly base: string;
  private readonly embedded: boolean;
  private identity?: Session;
  private checking?: Promise<void>;
  private readonly headers: Record<string, string>;
  private readonly aborted = new AbortController();
  private readonly expired: () => void;
  private readonly retries = new Map<string, string>();
  constructor(expired: () => void, workspace?: string) {
    super();
    this.expired = expired;
    this.embedded = !!workspace;
    this.base = workspace ? "/_saas/media-workflow" : "/api";
    this.headers = workspace ? { "X-Workspace-ID": workspace } : {};
  }
  close() {
    this.aborted.abort();
    this.retries.clear();
    this.identity = undefined;
  }
  private expire() {
    if (this.aborted.signal.aborted) return;
    if (this.embedded) this.close();
    this.expired();
  }
  async session(method = "GET", token?: string): Promise<Session> {
    if (this.embedded && method !== "GET") throw new RequestError("forbidden");
    const current: Session = await this.request(
      "/session",
      method,
      token ? { token } : undefined,
    );
    if (this.embedded) {
      if (
        !current?.owner ||
        typeof current.read_only !== "boolean" ||
        (this.identity &&
          (this.identity.owner !== current.owner ||
            this.identity.read_only !== current.read_only ||
            JSON.stringify(this.identity.write_operations) !==
              JSON.stringify(current.write_operations)))
      ) {
        this.expire();
        throw new RequestError("unauthorized");
      }
      this.identity = current;
    }
    return current;
  }
  // Recheck without replacing an active editor on ordinary focus changes.
  revalidate() {
    if (!this.embedded || !this.identity || this.aborted.signal.aborted) return;
    this.checking ??= this.session()
      .then(
        () => undefined,
        () => undefined,
      )
      .finally(() => {
        this.checking = undefined;
      });
    return this.checking;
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

    this.aborted.signal.throwIfAborted();
    if (response.status === 401 || (path === "/session" && method !== "GET"))
      this.retries.clear();
    if (response.status === 401) this.expire();
    if (this.embedded && [403, 404].includes(response.status)) {
      // A denied operation alone does not invalidate the entire session.
      if (path === "/session") this.expire();
      else await this.revalidate();
    }
    // The proxy may have lost the response after a committed write.
    if (path === "/catalog" && response.status >= 500)
      throw new RequestError("internal_error");
    if (response.status === 204) return;
    const item = await response.json().catch(() => ({ code: "bad_response" }));
    if (response.ok) this.aborted.signal.throwIfAborted();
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
}
