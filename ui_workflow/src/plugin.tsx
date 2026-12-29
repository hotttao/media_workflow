import { useState } from "react";
import { createPortal } from "react-dom";
import i18n from "@/foundation/lib/i18n";
import {
  hostApi,
  type PluginPanelProps,
  registerPanel,
  validPanel,
} from "@/foundation/lib/plugin-host";
import { AppPanel } from "@/pages/catalog/app-panel";
import { WorkflowApp } from "@/pages/catalog/workflow";
import base from "./index.css?inline";
import access from "./pages/catalog/access.css?inline";
import canvas from "./pages/catalog/canvas.css?inline";
import runtime from "./pages/catalog/runtime.css?inline";
import shell from "./pages/catalog/workflow.css?inline";

const style = [base, access, shell, canvas, runtime].join("\n");

export function WorkflowPanel(props: PluginPanelProps) {
  if (!validPanel(props))
    return <div role="alert">{i18n.t("catalog.invalidInput")}</div>;
  return <PanelSurface {...props} />;
}

function PanelSurface(props: PluginPanelProps) {
  const [root, setRoot] = useState<ShadowRoot | null>(null);
  const { host, workspaceId, instanceId, target } = props;
  return (
    <div
      style={{ height: "100%", overflow: "auto" }}
      ref={(el) => {
        if (el && !root)
          setRoot(el.shadowRoot ?? el.attachShadow({ mode: "open" }));
      }}
    >
      {root &&
        createPortal(
          <>
            <style>{style}</style>
            {host ? (
              <AppPanel
                key={JSON.stringify([instanceId, target, host.actions])}
                host={host}
                target={target ?? { kind: "home" }}
              />
            ) : (
              workspaceId && (
                <WorkflowApp
                  key={JSON.stringify([instanceId, workspaceId])}
                  workspace={workspaceId}
                />
              )
            )}
          </>,
          root,
        )}
    </div>
  );
}
registerPanel({
  id: "media-workflow",
  hostApi,
  label: () => "Media Workflow",
  component: WorkflowPanel,
});
