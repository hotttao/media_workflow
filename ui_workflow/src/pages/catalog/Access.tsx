import {
  ArrowRight,
  Cuboid,
  GitFork,
  KeyRound,
  Layers3,
  Workflow,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Catalog, type Session } from "@/foundation/lib/catalog-api";
import i18n from "@/foundation/lib/i18n";

export function Access({
  workspace,
  children,
}: {
  workspace?: string;
  children: (
    api: Catalog,
    session: Session,
    logout: () => Promise<void>,
  ) => React.ReactNode;
}) {
  const { t: tr } = useTranslation(undefined, { i18n });
  const connectionError = tr("catalog.offline");
  const [user, setUser] = useState<Session | null>();
  const [error, setError] = useState("");
  const [offline, setOffline] = useState(false);
  const [busy, setBusy] = useState(false);
  const [client, setClient] = useState<Catalog>();
  const channel = useRef<BroadcastChannel | null>(null);
  useEffect(() => {
    if (workspace || typeof BroadcastChannel === "undefined") return;
    const updates = new BroadcastChannel("media-workflow-session");
    channel.current = updates;
    updates.onmessage = (event) => {
      if (event.data === "logout") {
        setUser(null);
        setError("");
      }
    };
    return () => {
      channel.current = null;
      updates.close();
    };
  }, [workspace]);
  useEffect(() => {
    let active = true;
    const api = new Catalog(() => {
      if (active) setUser(null);
    }, workspace);
    setClient(api);
    api
      .session()
      .then((session) => {
        if (active) setUser(session);
      })
      .catch((e) => {
        if (!active) return;
        setUser(null);
        if (e.message !== "unauthorized") setOffline(true);
      });
    const check = () => {
      if (document.visibilityState === "visible") void api.revalidate();
    };
    if (workspace) {
      window.addEventListener("focus", check);
      document.addEventListener("visibilitychange", check);
    }
    return () => {
      active = false;
      window.removeEventListener("focus", check);
      document.removeEventListener("visibilitychange", check);
      api.close();
    };
  }, [workspace]);
  if (!client || user === undefined)
    return <div className="ma-wait">{tr("catalog.connecting")}</div>;
  const logout = async () => {
    try {
      await client.session("DELETE");
      channel.current?.postMessage("logout");
      setUser(null);
      setError("");
    } catch {
      setError(tr("catalog.logoutFailed"));
    }
  };

  if (user)
    return (
      <>
        {error && <div role="alert">{error}</div>}
        {children(client, user, logout)}
      </>
    );
  if (workspace)
    return <div className="ma-wait">{tr("catalog.authorizationRequired")}</div>;
  const Brand = Workflow;
  const icons = [Cuboid, GitFork, Layers3];
  return (
    <main className="ma-access">
      <aside>
        <strong>
          <Brand size={24} />
          Media Workflow
        </strong>
        <div className="ma-art" aria-hidden="true">
          <div className="ma-orbit" />
          <div className="ma-orbit small" />
          <span>
            <Brand size={58} strokeWidth={1.45} />
          </span>
          {icons.map((Icon, i) => (
            <i key={i}>
              <Icon size={26} strokeWidth={1.6} />
            </i>
          ))}
        </div>
        <section>
          <h2>{tr("catalog.fromFieldsToWorkflows")}</h2>
          <p>{tr("catalog.loginDescription")}</p>
        </section>
      </aside>
      <div className="ma-login">
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (busy) return;
            const form = e.currentTarget;
            const token = String(new FormData(form).get("access") ?? "").trim();
            setOffline(false);
            setBusy(true);
            setError("");
            try {
              setUser(await client.session("POST", token));
              form.reset();
            } catch (e) {
              setError(
                e instanceof Error && e.message === "unauthorized"
                  ? tr("catalog.invalidOrRevokedAccessToken")
                  : tr("catalog.loginFailed"),
              );
            } finally {
              setBusy(false);
            }
          }}
        >
          <div className="ma-sign">
            <Brand size={23} />
            Media Workflow
          </div>
          <h1>{tr("catalog.signInToWorkflow")}</h1>
          <p>{tr("catalog.tokenHelp")}</p>
          <label>
            {tr("catalog.accessToken")}
            <span>
              <KeyRound size={17} />
              <input
                type="password"
                required
                name="access"
                autoComplete="off"
                placeholder={tr("catalog.pasteAccessToken")}
              />
            </span>
          </label>
          {(offline || error) && (
            <small role="alert">{offline ? connectionError : error}</small>
          )}
          <button type="submit" disabled={busy}>
            {busy ? tr("catalog.connectingLabel") : tr("catalog.signIn")}{" "}
            <ArrowRight size={18} />
          </button>
        </form>
      </div>
    </main>
  );
}
