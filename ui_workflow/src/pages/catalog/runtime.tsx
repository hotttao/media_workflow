import { ArrowRight, Download, Play, RefreshCw, Upload } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { canWrite } from "@/foundation/lib/catalog-api";
import { useCatalog } from "./model";

type Release = {
  version_id: string;
  name: string;
  revision: number;
  status: string;
  created_at: string;
};
type Plan = {
  nodes: {
    definition_id: string;
    key: string;
    binding: string;
    capability: string;
  }[];
};
export type Resource = {
  job_id?: string;
  evidence_kind?: string;
  resource_id: string;
  definition_id: string;
  name: string;
  width: number;
  height: number;
  mime_type: string;
  content_base64: string;
  sha256: string;
};
type Ports = Record<string, string>;
type Step = {
  node_key: string;
  operation_id: string;
  status: string;
  capability: string;
  binding: string;
  inputs: Ports;
  outputs: Ports;
};
export type Job = {
  direct?: boolean;
  job_id: string;
  name: string;
  version_id: string;
  status: string;
  created_at: string;
  updated_at: string;
  steps: Step[];
  inputs: Ports;
  outputs: Ports;
  error?: string;
  retry_of?: string;
};
export type Trace = {
  truncated: boolean;
  edges: {
    job_id: string;
    node_key: string;
    input_resource_id: string;
    output_resource_id: string;
    input_port: string;
    output_port: string;
  }[];
};
type Page<T> = { items: T[]; next_after?: string };
const active = (job: Job) =>
  ["queued", "running", "waiting"].includes(job.status);
const cancellable = (job: Job) => active(job) || job.status === "paused";
const short = (id: string) => id.slice(-8);
const title = (r: Resource) =>
  `${r.name} · ${r.width} × ${r.height} · ${short(r.resource_id)}`;
const saveAs = (r: Resource) => `${r.resource_id}.${r.mime_type.split("/")[1]}`;
const date = (value: string) => new Date(value).toLocaleString();

function read(file: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(",")[1]);
    reader.onerror = () => reject(new Error("invalid_image"));
    reader.readAsDataURL(file);
  });
}

export function Runtime() {
  const { api, tr, busy, run, session, definitions } = useCatalog();
  const [error, setError] = useState("");
  const [releases, setReleases] = useState<Release[]>([]);
  const [version, setVersion] = useState("");
  const [plan, setPlan] = useState<Plan>();
  const [images, setImages] = useState<Resource[]>([]);
  const [input, setInput] = useState("");
  const [jobs, setJobs] = useState<Job[]>([]);
  const [after, setAfter] = useState<string>();
  const [selected, setSelected] = useState("");
  const [preview, setPreview] = useState("");
  const [resource, setResource] = useState<Resource>();
  const [unsupported, setUnsupported] = useState("");
  const [trace, setTrace] = useState<Trace>();
  const [reload, setReload] = useState(0);
  const upload = useRef<HTMLInputElement>(null);
  const job = jobs.find((j) => j.job_id === selected);
  const definition = plan?.nodes[0]?.definition_id;
  const external = plan?.nodes.some((n) => n.binding !== "local");
  const tracking = jobs.some(active);
  const canImport = canWrite(session, "import_resource");
  const t = tr;
  const showError = (e: unknown) =>
    setError(
      e instanceof Error &&
        [
          "image_too_large",
          "invalid_image",
          "definition_mismatch",
          "release_retired",
        ].includes(e.message)
        ? e.message
        : "error",
    );
  const refresh = () => {
    setReload((n) => n + 1);
    setError("");
  };
  function attempt(action: () => Promise<void>) {
    void run(async () => {
      setError("");
      try {
        await action();
      } catch (e) {
        showError(e);
      }
    });
  }
  function selectJob(j: Job) {
    setSelected(j.job_id);
    setPreview(Object.values(j.outputs)[0] ?? Object.values(j.inputs)[0] ?? "");
  }
  function upsert(j: Job) {
    setJobs((items) => [j, ...items.filter((old) => old.job_id !== j.job_id)]);
    selectJob(j);
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: keep selection while refreshing only on demand.
  useEffect(() => {
    let live = true;
    Promise.allSettled([
      api.list<Release>("list_workflow_releases"),
      api.call<Page<Job>>("list_jobs"),
    ])
      .then(([versions, history]) => {
        if (!live) return;
        if (versions.status === "rejected" || history.status === "rejected")
          setError("error");
        const all = versions.status === "fulfilled" ? versions.value : [];
        const page: Page<Job> =
          history.status === "fulfilled" ? history.value : { items: [] };
        const ready = all
          .filter((r) => r.status === "published")
          .sort((a, b) => b.created_at.localeCompare(a.created_at));
        setReleases(ready);
        setVersion((prev) =>
          ready.some((r) => r.version_id === prev)
            ? prev
            : (ready[0]?.version_id ?? ""),
        );
        setJobs(page.items);
        setAfter(page.next_after);
        const latest =
          page.items.find((j) => j.job_id === selected) ?? page.items[0];
        if (latest) selectJob(latest);
      })
      .catch(() => {
        if (live) setError("error");
      });
    return () => {
      live = false;
    };
  }, [api, reload]);
  useEffect(() => {
    let live = true;
    setPlan(undefined);
    setInput("");
    if (version)
      api
        .call<{ plan: Plan }>("get_workflow_release", { version_id: version })
        .then((v) => {
          if (live) setPlan(v.plan);
        })
        .catch(() => {
          if (live) setError("error");
        });
    return () => {
      live = false;
    };
  }, [api, version]);
  const finished = jobs.filter((j) => j.status === "succeeded").length;
  // biome-ignore lint/correctness/useExhaustiveDependencies: a completed job adds a reusable resource.
  useEffect(() => {
    let live = true;
    setImages([]);
    if (definition)
      api
        .list<Resource>("list_resources", { definition_id: definition })
        .then((all) => {
          if (live)
            setImages(all.filter((r) => r.mime_type.startsWith("image/")));
        })
        .catch(() => {
          if (live) setError("error");
        });
    return () => {
      live = false;
    };
  }, [api, definition, reload, finished]);
  useEffect(() => {
    if (!tracking) return;
    let live = true;
    const handle = window.setTimeout(async () => {
      try {
        const updates = await Promise.all(
          jobs
            .filter(active)
            .map((j) => api.call<Job>("get_job", { job_id: j.job_id })),
        );
        if (!live) return;
        setJobs((prev) =>
          prev.map((j) => updates.find((x) => x.job_id === j.job_id) ?? j),
        );
        const done = updates.find(
          (j) => j.job_id === selected && j.status === "succeeded",
        );
        if (done) setPreview(Object.values(done.outputs)[0]);
      } catch {
        if (live) setError("error");
      }
    }, 1300);
    return () => {
      live = false;
      window.clearTimeout(handle);
    };
  }, [api, jobs, selected, tracking]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: new outputs change downstream lineage.
  useEffect(() => {
    let live = true;
    setResource(undefined);
    setTrace(undefined);
    if (preview)
      Promise.allSettled([
        api.call<Resource>("get_resource", {
          resource_id: preview,
          include_content: true,
        }),
        api.call<Trace>("trace_resource", { resource_id: preview }),
      ])
        .then(([r, lineage]) => {
          if (live) {
            if (r.status === "fulfilled") setResource(r.value);
            if (lineage.status === "fulfilled") setTrace(lineage.value);
            if (r.status === "rejected" || lineage.status === "rejected")
              setError("error");
          }
        })
        .catch(() => {
          if (live) setError("error");
        });
    return () => {
      live = false;
    };
  }, [api, preview, reload, finished]);
  function choose(id: string) {
    setInput(id);
    setPreview(id);
  }
  async function add(file: File) {
    if (file.size > 1048576) throw new Error("image_too_large");
    const img = await api.call<Resource>(
      "import_resource",
      {
        definition_id: definition,
        content_base64: await read(file),
        name: file.name,
      },
      true,
    );
    setImages((items) => [
      img,
      ...items.filter((i) => i.resource_id !== img.resource_id),
    ]);
    choose(img.resource_id);
  }
  async function submit() {
    if (external && !window.confirm(t("runtime.external"))) return;
    upsert(
      await api.call<Job>(
        "submit_job",
        { version_id: version, inputs: { image: input } },
        true,
      ),
    );
  }
  async function update(j: Job) {
    if (
      cancellable(j)
        ? !window.confirm(t("runtime.stop"))
        : j.steps.some((s) => s.binding !== "local") &&
          !window.confirm(t("runtime.external"))
    )
      return;
    upsert(
      await api.call<Job>(
        cancellable(j) ? "cancel_job" : "retry_job",
        { job_id: j.job_id },
        true,
      ),
    );
  }
  async function more() {
    const page = await api.call<Page<Job>>("list_jobs", { after });
    setJobs((prev) => [
      ...prev,
      ...page.items.filter((j) => !prev.some((p) => p.job_id === j.job_id)),
    ]);
    setAfter(page.next_after);
  }
  const data = resource
    ? `data:${resource.mime_type};base64,${resource.content_base64}`
    : "";
  const ports = (values: Ports, label: string) =>
    Object.entries(values).map(([port, id]) => (
      <button
        type="button"
        key={port}
        aria-pressed={preview === id}
        onClick={() => setPreview(id)}
      >
        {label} · {port} <code>{short(id)}</code>
      </button>
    ));
  return (
    <main className="wf-editor">
      <div className="wf-page wf-runtime">
        <div className="wf-title">
          <h1>{t("runtime.title")}</h1>
          <button type="button" disabled={busy} onClick={refresh}>
            <RefreshCw />
            {t("runtime.reload")}
          </button>
        </div>
        {error && (
          <div role="alert" className="wf-note danger">
            {t(`runtime.${error}`)}
          </div>
        )}
        <section className="wf-sheet">
          {releases.length > 0 ? (
            <>
              <div className="rt-submit">
                <label>
                  {t("runtime.release")}
                  <select
                    disabled={busy}
                    value={version}
                    onChange={(e) => setVersion(e.target.value)}
                  >
                    {releases.map((r) => (
                      <option key={r.version_id} value={r.version_id}>
                        {r.name} · v{r.revision} · {short(r.version_id)}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  {t("runtime.input")}
                  <select
                    disabled={busy || !definition}
                    value={input}
                    onChange={(e) => choose(e.target.value)}
                  >
                    <option value="">{t("runtime.noImage")}</option>
                    {images.map((r) => (
                      <option key={r.resource_id} value={r.resource_id}>
                        {title(r)}
                      </option>
                    ))}
                  </select>
                </label>
                {canImport && (
                  <>
                    <input
                      hidden
                      ref={upload}
                      type="file"
                      accept="image/png,image/jpeg,image/gif"
                      onChange={(e) => {
                        const file = e.target.files?.[0];
                        e.target.value = "";
                        if (file) attempt(() => add(file));
                      }}
                    />
                    <button
                      type="button"
                      disabled={busy || !definition}
                      onClick={() => upload.current?.click()}
                    >
                      <Upload />
                      {t("runtime.import")}
                    </button>
                  </>
                )}
                {canWrite(session, "submit_job") && (
                  <button
                    type="button"
                    className="primary"
                    disabled={busy || !input || !definition}
                    onClick={() => attempt(submit)}
                  >
                    <Play />
                    {t("runtime.start")}
                  </button>
                )}
              </div>
              <div className="rt-hints">
                <strong>
                  {definitions.find((d) => d.definition_id === definition)?.key}
                </strong>
                {plan?.nodes.map((n) => (
                  <small key={n.key}>
                    {n.key} · {n.capability} / {n.binding}
                  </small>
                ))}
                {canImport && <small>{t("runtime.limit")}</small>}
              </div>
            </>
          ) : (
            <p>{t("runtime.empty")}</p>
          )}
        </section>
        <div className="rt-body">
          <section className="wf-sheet rt-history">
            <h2>{t("runtime.history")}</h2>
            {!jobs.length && <p>{t("runtime.noJob")}</p>}
            {jobs.map((j) => (
              <button
                type="button"
                key={j.job_id}
                aria-pressed={selected === j.job_id}
                onClick={() => selectJob(j)}
              >
                <strong>{j.name}</strong>
                <small data-status={j.status}>{t(`runtime.${j.status}`)}</small>
                <small>{date(j.created_at)}</small>
                <code>{short(j.job_id)}</code>
              </button>
            ))}
            {after && (
              <button
                type="button"
                disabled={busy}
                onClick={() => attempt(more)}
              >
                {t("runtime.more")}
              </button>
            )}
          </section>
          <section className="wf-sheet rt-steps">
            <h2>{t("runtime.step")}</h2>
            {job ? (
              <>
                <strong>
                  {job.name} · {t(`runtime.${job.status}`)}
                </strong>
                <code>{job.job_id}</code>
                {job.retry_of && (
                  <small>
                    {t("runtime.retryOf")} · {short(job.retry_of)}
                  </small>
                )}
                {job.error && (
                  <p className="risk">{t(`runtime.${job.error}`)}</p>
                )}
                {canWrite(session, "resume_job") &&
                  job.direct &&
                  job.status === "paused" &&
                  (job.error === "login_required" ||
                    job.error === "browser_unavailable") && (
                    <button
                      type="button"
                      className="primary"
                      disabled={busy}
                      onClick={() =>
                        attempt(async () => {
                          if (window.confirm(t("runtime.resumeCheck")))
                            upsert(
                              await api.call<Job>(
                                "resume_job",
                                { job_id: job.job_id },
                                true,
                              ),
                            );
                        })
                      }
                    >
                      {t("runtime.resume")}
                    </button>
                  )}
                {(cancellable(job)
                  ? canWrite(session, "cancel_job")
                  : canWrite(session, "retry_job") &&
                    job.version_id &&
                    job.status !== "succeeded") && (
                  <button
                    type="button"
                    className={cancellable(job) ? "risk" : "primary"}
                    disabled={busy}
                    onClick={() => attempt(() => update(job))}
                  >
                    {cancellable(job)
                      ? t("runtime.cancel")
                      : t("runtime.retry")}
                  </button>
                )}
                {job.steps.map((step) => (
                  <article key={step.node_key}>
                    <div>
                      <strong>{step.node_key}</strong>
                      <small data-status={step.status}>
                        {t(`runtime.${step.status}`)}
                      </small>
                    </div>
                    <small>
                      {step.capability} · {step.binding}
                    </small>
                    <div>
                      {ports(step.inputs, t("runtime.source"))}
                      {ports(step.outputs, t("runtime.target"))}
                    </div>
                  </article>
                ))}
              </>
            ) : (
              <p>{t("runtime.noJob")}</p>
            )}
          </section>
          <section className="wf-sheet rt-preview">
            <h2>{t("runtime.preview")}</h2>
            {resource ? (
              <>
                <div className="rt-media">
                  {resource.mime_type === "video/mp4" ? (
                    <>
                      <video
                        src={data}
                        controls
                        muted
                        playsInline
                        preload="metadata"
                        onError={() => setUnsupported(resource.resource_id)}
                      />
                      {unsupported === resource.resource_id && (
                        <p>{t("runtime.videoFallback")}</p>
                      )}
                    </>
                  ) : (
                    <img alt={resource.name} src={data} />
                  )}
                </div>
                <strong>{title(resource)}</strong>
                <code>{resource.resource_id}</code>
                {resource.evidence_kind === "worker_generated" && (
                  <strong>{t("runtime.workerGenerated")}</strong>
                )}
                {resource.evidence_kind === "user_selection" && (
                  <strong>{t("runtime.userSelection")}</strong>
                )}
                {resource.job_id && (
                  <code>
                    {t("runtime.sourceJob")} · {resource.job_id}
                  </code>
                )}
                <div className="wf-row">
                  <a download={saveAs(resource)} href={data}>
                    <Download />
                    {t("runtime.download")}
                  </a>
                  {resource.definition_id === definition &&
                    resource.mime_type.startsWith("image/") && (
                      <button
                        type="button"
                        onClick={() => choose(resource.resource_id)}
                      >
                        {t("runtime.reuse")}
                      </button>
                    )}
                </div>
                {trace && <h2>{t("runtime.lineage")}</h2>}
                {trace && !trace.edges.length && (
                  <p>
                    {t(resource.job_id ? "runtime.noEdges" : "runtime.origin")}
                  </p>
                )}
                {trace?.edges.map((edge) => (
                  <article
                    key={[edge.job_id, edge.node_key, edge.input_port].join(
                      ".",
                    )}
                  >
                    <small>
                      {edge.node_key} · {short(edge.job_id)}
                    </small>
                    <div>
                      {ports(
                        { [edge.input_port]: edge.input_resource_id },
                        t("runtime.source"),
                      )}
                      <ArrowRight />
                      {ports(
                        { [edge.output_port]: edge.output_resource_id },
                        t("runtime.target"),
                      )}
                    </div>
                  </article>
                ))}
                {trace?.truncated && <p>{t("runtime.truncated")}</p>}
              </>
            ) : (
              <p>{t("runtime.noPreview")}</p>
            )}
          </section>
        </div>
      </div>
    </main>
  );
}
