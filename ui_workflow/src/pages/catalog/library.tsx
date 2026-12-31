import { Archive, CopyPlus, Plus, Search } from "lucide-react";
import { useEffect, useState } from "react";
import { canWrite } from "@/foundation/lib/catalog-api";
import {
  type Capability,
  type Draft,
  type Release,
  reduceError,
  useCatalog,
} from "./model";

type Recipe = Pick<Release, "name" | "version_id" | "status" | "digest"> & {
  recipe_id: string;
  definition_id: string;
};

export function RegisterRecipe({ release }: { release: Release }) {
  const { api, tr, run, open, busy, notify } = useCatalog();
  const [name, setName] = useState(release.name);
  return (
    <details className="wf-add-recipe">
      <summary>{tr("catalog.registerRecipe")}</summary>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void run(async () => {
            await api.call(
              "register_workflow_recipe",
              { version_id: release.version_id, name },
              true,
            );
            open({ kind: "library", id: "" });
            notify(tr("catalog.recipeRegistered"));
          });
        }}
      >
        <label>
          {tr("catalog.recipeName")}
          <input
            value={name}
            maxLength={150}
            required
            disabled={busy}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <button className="primary" disabled={busy} type="submit">
          <Plus />
          {tr("catalog.registerRecipe")}
        </button>
      </form>
    </details>
  );
}

function PublishCapability({ refresh }: { refresh: () => void }) {
  const { api, tr, definitions, run, busy, notify } = useCatalog();
  const [interactive, setInteractive] = useState(false);
  return (
    <details className="wf-add-recipe">
      <summary>{tr("catalog.publishCapability")}</summary>
      <p>
        {tr(interactive ? "catalog.interactiveHelp" : "catalog.signatureHelp")}
      </p>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const data = new FormData(form);
          void run(async () => {
            await api.call(
              "publish_workflow_capability",
              {
                key: data.get("key"),
                definition_id: data.get("definition"),
                binding: `pull:${data.get("device")}`,
                ...(interactive
                  ? { interactive_image: true, ports: ["images"] }
                  : {
                      ports: String(data.get("ports"))
                        .split(",")
                        .map((port) => port.trim()),
                    }),
              },
              true,
            );
            form.reset();
            setInteractive(false);
            refresh();
            notify(tr("catalog.capabilityRegistered"));
          });
        }}
      >
        <label>
          {tr("catalog.executionMode")}
          <select
            disabled={busy}
            value={interactive ? "interactive" : "transform"}
            onChange={(e) => setInteractive(e.target.value === "interactive")}
          >
            <option value="transform">{tr("catalog.transform")}</option>
            <option value="interactive">
              {tr("catalog.interactiveImage")}
            </option>
          </select>
        </label>
        <label>
          {tr("catalog.capabilityKey")}
          <input
            name="key"
            required
            maxLength={96}
            placeholder={interactive ? "chatgpt.image" : "comfy.image"}
            disabled={busy}
          />
        </label>
        <label>
          {tr("catalog.device")}
          <input
            name="device"
            required
            maxLength={96}
            placeholder={interactive ? "chatgpt" : "comfy"}
            disabled={busy}
          />
        </label>
        <label>
          {tr("catalog.imageType")}
          <select name="definition" required disabled={busy}>
            <option value="">{tr("catalog.select")}</option>
            {definitions.map((def) => (
              <option key={def.definition_id} value={def.definition_id}>
                {def.key}
              </option>
            ))}
          </select>
        </label>
        {!interactive && (
          <label>
            {tr("catalog.inPorts")}
            <input name="ports" required defaultValue="image" disabled={busy} />
          </label>
        )}
        <button type="submit" className="primary" disabled={busy}>
          <Plus />
          {tr("catalog.publishCapability")}
        </button>
      </form>
    </details>
  );
}

export function Library() {
  const { api, tr, session, run, busy, open, notify, definitions, refresh } =
    useCatalog();
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("");
  const [retired, setRetired] = useState(false);
  const [error, setError] = useState<unknown>();
  const [data, setData] = useState<{
    recipes?: Recipe[];
    capabilities?: Capability[];
  }>();
  useEffect(() => {
    let ignore = false;
    setError(undefined);
    const options = { definition_id: filter || undefined };
    Promise.allSettled([
      api.list<Recipe>("list_workflow_recipes", {
        ...options,
        include_retired: retired,
      }),
      api.list<Capability>("list_workflow_capabilities", options),
    ])
      .then(([recipes, capabilities]) => {
        if (ignore) return;
        setData({
          recipes: recipes.status === "fulfilled" ? recipes.value : undefined,
          capabilities:
            capabilities.status === "fulfilled"
              ? capabilities.value
              : undefined,
        });
        if (recipes.status === "rejected") setError(recipes.reason);
        else if (capabilities.status === "rejected")
          setError(capabilities.reason);
      })
      .catch((err) => {
        if (!ignore) setError(err);
      });
    return () => {
      ignore = true;
    };
  }, [api, filter, retired]);
  const reload = () => open({ kind: "library", id: "" });
  const matches = (s: string) =>
    s.toLowerCase().includes(query.trim().toLowerCase());
  const recipes = data?.recipes?.filter((r) => matches(r.name));
  const capabilities = data?.capabilities?.filter((c) => matches(c.key));
  const typeName = (id?: string) =>
    definitions.find((d) => d.definition_id === id)?.key ??
    id ??
    tr("catalog.allImages");
  function withdraw(item: Recipe | Capability) {
    const isRecipe = "recipe_id" in item;
    if (
      !window.confirm(
        tr(
          isRecipe
            ? "catalog.withdrawRecipeHelp"
            : "catalog.withdrawCapabilityHelp",
        ) +
          "\n" +
          (isRecipe ? item.name : item.key),
      )
    )
      return;
    void run(async () => {
      if (isRecipe)
        await api.call(
          "retire_workflow_recipe",
          { recipe_id: item.recipe_id, confirm: true },
          true,
        );
      else
        await api.call(
          "retire_workflow_capability",
          { key: item.key, confirm: true },
          true,
        );
      reload();
      notify(tr("catalog.retired"));
    });
  }
  function copy(item: Recipe) {
    void run(async () => {
      const draft = await api.call<Draft>(
        "create_draft_from_recipe",
        { recipe_id: item.recipe_id },
        true,
      );
      open({ kind: "draft", id: draft.workflow_id });
      notify(tr("catalog.copySaved"));
      await refresh();
    });
  }
  return (
    <section className="wf-page wf-releases wf-library">
      <div className="wf-title">
        <div>
          <h1>{tr("catalog.library")}</h1>
          <p>{tr("catalog.libraryHelp")}</p>
        </div>
        <button
          type="button"
          className="wf-outline"
          disabled={busy}
          onClick={() => open({ kind: "releases", id: "" })}
        >
          {tr("catalog.releases")}
        </button>
      </div>
      <div className="wf-filter">
        <label>
          <span>
            <Search /> {tr("catalog.findEntry")}
          </span>
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
        <label>
          {tr("catalog.imageType")}
          <select
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value);
              setData(undefined);
            }}
          >
            <option value="">{tr("catalog.allImages")}</option>
            {definitions.map((def) => (
              <option key={def.definition_id} value={def.definition_id}>
                {def.key}
              </option>
            ))}
          </select>
        </label>
        <label className="wf-row">
          <input
            type="checkbox"
            checked={retired}
            onChange={(e) => {
              setRetired(e.target.checked);
              setData(undefined);
            }}
          />
          {tr("catalog.showRetired")}
        </label>
      </div>
      {error ? (
        <p role="alert">{reduceError(error, tr)}</p>
      ) : !data ? (
        <p role="status">{tr("catalog.loading")}</p>
      ) : null}
      {recipes?.length === 0 && <p>{tr("catalog.noRecipes")}</p>}
      {recipes?.map((item) => (
        <article className="wf-sheet" key={item.recipe_id}>
          <div className="wf-row">
            <h2>{item.name}</h2>
            <span
              className={item.status === "published" ? "wf-live" : "wf-retired"}
            >
              {tr(`catalog.${item.status}`)}
            </span>
          </div>
          <small>
            {typeName(item.definition_id)} · {tr("catalog.sourceVersion")}{" "}
            {item.version_id}
          </small>
          {item.status === "published" && (
            <div className="wf-row">
              {canWrite(session, "create_draft_from_recipe") && (
                <button
                  type="button"
                  disabled={busy}
                  className="primary"
                  onClick={() => copy(item)}
                >
                  <CopyPlus />
                  {tr("catalog.copyRecipe")}
                </button>
              )}
              {canWrite(session, "retire_workflow_recipe") && (
                <button
                  type="button"
                  disabled={busy}
                  className="risk"
                  onClick={() => withdraw(item)}
                >
                  <Archive />
                  {tr("catalog.withdrawRecipe")}
                </button>
              )}
            </div>
          )}
        </article>
      ))}
      <h2>{tr("catalog.capabilities")}</h2>
      {canWrite(session, "publish_workflow_capability") && (
        <PublishCapability refresh={reload} />
      )}
      {capabilities?.map((item) => (
        <div className="wf-hit" key={item.key}>
          <strong>
            {item.key} ·{" "}
            {item.binding === "local" ? tr("catalog.local") : item.binding}
          </strong>
          <small>
            {typeName(item.definition_id)} ·{" "}
            {item.interactive_image
              ? tr("catalog.interactiveImage")
              : item.automatic_image
                ? tr("catalog.automaticImage")
                : item.ports.join(" + ")}{" "}
            → {item.output}
          </small>
          {canWrite(session, "retire_workflow_capability") &&
            item.binding !== "local" && (
              <button
                className="risk"
                type="button"
                disabled={busy}
                onClick={() => withdraw(item)}
              >
                {tr("catalog.withdrawCapability")}
              </button>
            )}
        </div>
      ))}
    </section>
  );
}
