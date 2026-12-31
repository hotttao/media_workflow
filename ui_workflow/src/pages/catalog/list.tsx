import { ArrowUpRight, Box, GitBranch, Plus } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import {
  ListPagination,
  ListState,
  ResourceListLayout,
} from "@/foundation/components/resource-list-layout";
import { canWrite } from "@/foundation/lib/catalog-api";
import { useCatalog, type View } from "./model";

const PAGE_SIZE = 20;

// Adapt the original workflow list to private draft revisions and live definitions.
// No old publication statuses, ownership or template version requests.
export function WorkflowList({
  kind,
  loading,
  failed,
  search,
  changeSearch,
}: {
  kind: View["kind"];
  loading: boolean;
  failed: boolean;
  search: string;
  changeSearch: (value: string) => void;
}) {
  const { tr, definitions, drafts, session, open, busy, host } = useCatalog();
  const [requested, setPage] = useState(1);
  const schema = kind === "definition";
  const canCreate = schema
    ? canWrite(session, "create_definition", "register_definition")
    : host
      ? host.actions.includes("draft.create")
      : canWrite(session, "save_workflow_draft");
  const Icon = schema ? Box : GitBranch;
  const rows = schema
    ? definitions.map((d) => ({
        id: d.definition_id,
        title: d.key,
        description: d.root_message,
      }))
    : drafts.map((w) => ({
        id: w.workflow_id,
        title: w.name,
        description: tr("catalog.revision") + w.revision,
      }));
  const query = search.toLowerCase().trim();
  const matches = rows.filter((row) =>
    [row.title, row.description].some((value) =>
      value.toLowerCase().includes(query),
    ),
  );
  const page = Math.min(requested, Math.ceil(matches.length / PAGE_SIZE) || 1);
  const items = matches.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);
  return (
    <ResourceListLayout
      title={
        schema
          ? tr("catalog.resourceDefinitions")
          : tr("catalog.workflowDrafts")
      }
      description={
        schema ? tr("catalog.definitionHelp") : tr("catalog.draftHelp")
      }
      search={search}
      onSearch={(value) => {
        changeSearch(value);
        setPage(1);
      }}
      filterLabel=""
      filters={null}
      actions={
        canCreate && (
          <Button
            type="button"
            disabled={busy || loading}
            onClick={() => open({ kind, id: "new" })}
          >
            <Plus className="h-4 w-4" />
            {schema ? tr("catalog.newDefinition") : tr("catalog.newDraft")}
          </Button>
        )
      }
    >
      {loading ? (
        <ListState loading />
      ) : items.length === 0 ? (
        failed ? null : (
          <ListState
            empty={query ? tr("catalog.noMatches") : tr("catalog.noItemsYet")}
          />
        )
      ) : (
        <div className="space-y-3">
          {items.map((item) => (
            <button
              type="button"
              className="media-resource-row flex w-full items-center gap-4 text-left"
              key={item.id}
              disabled={busy || (!!host && !host.actions.includes("draft.get"))}
              onClick={() => open({ kind, id: item.id })}
            >
              <span className="grid h-11 w-11 shrink-0 place-items-center rounded-xl bg-accent/25">
                <Icon className="h-5 w-5" />
              </span>
              <span className="min-w-0 flex-1">
                <strong className="block truncate text-base font-semibold">
                  {item.title}
                </strong>
                <span className="mt-1 block truncate text-xs text-muted-foreground">
                  {item.description}
                </span>
              </span>
              <ArrowUpRight className="h-5 w-5 shrink-0" />
            </button>
          ))}
        </div>
      )}
      {matches.length > PAGE_SIZE && (
        <ListPagination
          total={matches.length}
          page={page}
          pageSize={PAGE_SIZE}
          onPage={setPage}
        />
      )}
    </ResourceListLayout>
  );
}
