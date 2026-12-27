import { useState } from "react";
import { createPortal } from "react-dom";
import {
  type PluginPanelProps,
  registerPanel,
} from "@/foundation/lib/plugin-host";
import { WorkflowApp } from "@/pages/catalog/workflow";
import base from "./index.css?inline";
import access from "./pages/catalog/access.css?inline";
import canvas from "./pages/catalog/canvas.css?inline";
import runtime from "./pages/catalog/runtime.css?inline";
import shell from "./pages/catalog/workflow.css?inline";

const style = [base, access, shell, canvas, runtime].join("\n");

function WorkflowPanel({ workspaceId }: PluginPanelProps) {
  const [root, setRoot] = useState<ShadowRoot | null>(null);
  return (
    <div
      style={{ height: "100%", overflow: "auto" }}
      ref={(el) => {
        if (el && !root)
          setRoot(el.shadowRoot ?? el.attachShadow({ mode: "open" }));
      }}
    >
      {root &&
        workspaceId &&
        createPortal(
          <>
            <style>{style}</style>
            <WorkflowApp key={workspaceId} workspace={workspaceId} />
          </>,
          root,
        )}
    </div>
  );
}
registerPanel({
  id: "media-workflow",
  label: () => "Media Workflow",
  component: WorkflowPanel,
});
