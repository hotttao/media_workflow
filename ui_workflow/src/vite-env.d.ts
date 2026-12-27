/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Build target: 'standalone' (default) or 'plugin'. */
  readonly VITE_TARGET?: "standalone" | "plugin";
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
