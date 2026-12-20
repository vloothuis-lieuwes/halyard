import { defineConfig } from "@playwright/test";

// These independent in-memory stores start from the same five tasks.
export default defineConfig({
  testDir: "./journeys",
  workers: 1,
  use: { baseURL: "http://localhost:4173", locale: "en-US", viewport: { width: 1100, height: 900 } },
  webServer: [
    ...[7730, 7731, 7732, 7733, 7734].map(port => ({
      command: `cd ../../go && go run ./cmd/halyard-demo -addr 127.0.0.1:${port} -chaos 0`,
      port, timeout: 120000,
    })),
    { command: "npm run example:preview -- --strictPort", url: "http://localhost:4173" },
  ],
});
