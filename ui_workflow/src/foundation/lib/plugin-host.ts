/** Workflow panel contract exposed by the platform Web host. */

import type * as React from "react";

export interface PluginPanelProps {
  workspaceId: string;
  instanceId: string;
}

export interface PluginPanel {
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
