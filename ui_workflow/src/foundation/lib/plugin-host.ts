/** Workflow panel contract exposed by the platform Web host. */

import type * as React from "react";

export const hostApi = "nap.panel/v1";

export type PanelTarget =
  | { kind: "home" }
  | { kind: "draft"; workflow_id: string; focusNodeKey?: string }
  | { kind: "release"; version_id: string }
  | { kind: "job"; job_id: string }
  | { kind: "resource"; resource_id: string };

export interface AppHost {
  hostApi: typeof hostApi;
  actions: readonly string[];
  invoke(action: string, input: object, signal: AbortSignal): Promise<unknown>;
  onNavigate(target: PanelTarget): void;
  onClose(): void;
  onDirtyChange(dirty: boolean): void;
  onSaved(ref: { kind: "draft"; workflow_id: string; revision: number }): void;
}

export type PluginPanelProps = { instanceId: string } & (
  | { workspaceId: string; host?: never; target?: never }
  | { workspaceId?: never; host: AppHost; target?: PanelTarget }
);

export function validId(id: unknown): id is string {
  return (
    typeof id === "string" &&
    id !== "00000000-0000-0000-0000-000000000000" &&
    /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(id)
  );
}

function validTarget(target: PanelTarget) {
  switch (target?.kind) {
    case "home":
      return Object.keys(target).length === 1;
    case "draft":
      return (
        validId(target.workflow_id) &&
        (target.focusNodeKey === undefined ||
          (typeof target.focusNodeKey === "string" &&
            target.focusNodeKey.trim().length > 0 &&
            target.focusNodeKey.length <= 128))
      );
    case "release":
      return validId(target.version_id);
    case "job":
      return validId(target.job_id);
    case "resource":
      return validId(target.resource_id);
    default:
      return false;
  }
}

// The standalone site has its own entry. Never infer it from missing props.
export function validPanel(props: PluginPanelProps): boolean {
  if (typeof props.instanceId !== "string" || !props.instanceId.trim())
    return false;
  if ("workspaceId" in props)
    return (
      typeof props.workspaceId === "string" &&
      !!props.workspaceId.trim() &&
      !("host" in props || "target" in props)
    );
  const { host, target } = props;
  return (
    host?.hostApi === hostApi &&
    Array.isArray(host.actions) &&
    host.actions.every((action) => typeof action === "string") &&
    [
      host.invoke,
      host.onNavigate,
      host.onClose,
      host.onDirtyChange,
      host.onSaved,
    ].every((fn) => typeof fn === "function") &&
    (target === undefined || validTarget(target))
  );
}

export interface PluginPanel {
  hostApi: typeof hostApi;
  /** Must match `ui_panel` on an mcp_catalog entry for the tab to show. */
  id: string;
  /** Localized label, called every render so plugin i18n can react. */
  label: () => string;
  component: React.ComponentType<PluginPanelProps>;
}

export interface NapHost {
  version: string;
  React: typeof React;
  ReactDOM: typeof import("react-dom");
  ReactJSXRuntime: typeof import("react/jsx-runtime");
  registerPanel: (panel: PluginPanel) => void;
  events: {
    on: (event: "lang.change", cb: (lng: string) => void) => () => void;
  };
}

declare global {
  interface Window {
    tos?: NapHost;
  }
}

/** True when running inside the agent-platform host (plugin mode). */
export function isPluginHost(): boolean {
  return typeof window !== "undefined" && !!window.tos;
}

/** Get the host surface; throws if accessed outside plugin mode. */
export function getTos(): NapHost {
  const tos = typeof window !== "undefined" ? window.tos : undefined;
  if (!tos) {
    throw new Error(
      "window.tos is not available - running outside agent-platform host (plugin mode only).",
    );
  }
  return tos;
}

/** Register a panel with the host. No-op outside plugin mode. */
export function registerPanel(panel: PluginPanel): void {
  if (isPluginHost()) {
    window.tos?.registerPanel(panel);
  }
}
