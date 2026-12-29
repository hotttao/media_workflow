import { createRoot } from "react-dom/client";
import { WorkflowApp } from "@/pages/catalog/workflow";
import "./pages/catalog/runtime.css";
import "./pages/catalog/access.css";
import "./index.css";
import "./pages/catalog/workflow.css";
import "./pages/catalog/canvas.css";

const root = document.getElementById("root");
if (root) createRoot(root).render(<WorkflowApp />);
