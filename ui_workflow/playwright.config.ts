import { defineConfig } from "@playwright/test";

const baseURL = "http://127.0.0.1:14173";
export default defineConfig({
  testDir: "./e2e",
  forbidOnly: true,
  outputDir: "e2e/test-results",
  use: {
    baseURL,
    locale: "zh-CN",
    actionTimeout: 10000,
    screenshot: "only-on-failure",
    launchOptions: { executablePath: process.env.E2E_CHROMIUM_EXECUTABLE },
  },
  webServer: {
    command: "npm run preview -- --host 127.0.0.1 --port 14173 --strictPort",
    url: baseURL,
  },
});
