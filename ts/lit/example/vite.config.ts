import { areasPlugin } from "./areas.js";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";

const src = (p: string): string => fileURLToPath(new URL(`../src/${p}`, import.meta.url));

// The policy of the built example. Trusted Types make a renderer that writes
// HTML fail instead of running script. The dev server's own scripts break
// these rules, so only the build gets them. Browsers ignore frame-ancestors
// in a meta tag, so it is also sent as a header by the preview server; a
// deployment sends the whole policy as a header.
const directives = [
  "default-src 'self'",
  "script-src 'self'",
  "style-src 'self'",
  "img-src 'self' data:",
  "connect-src 'self'",
  "base-uri 'none'",
  "form-action 'none'",
  "require-trusted-types-for 'script'",
  "trusted-types lit-html",
];
const policy = directives.join("; ");
const headerPolicy = [...directives, "frame-ancestors 'none'"].join("; ");

function csp(): Plugin {
  return {
    name: "halyard-csp",
    apply: "build",
    transformIndexHtml: () => [{ tag: "meta", attrs: { "http-equiv": "Content-Security-Policy", content: policy }, injectTo: "head-prepend" }],
  };
}

export default defineConfig({
  root: fileURLToPath(new URL(".", import.meta.url)),
  resolve: {
    alias: [
      { find: /^@sourcehaven\/halyard-lit\/app$/, replacement: src("app.ts") },
      { find: /^@sourcehaven\/halyard-lit\/inspect$/, replacement: src("overlay.ts") },
      { find: /^@sourcehaven\/halyard-lit\/inspect-edit$/, replacement: src("inspect-edit.ts") },
      { find: /^@sourcehaven\/halyard-lit\/style\.css$/, replacement: fileURLToPath(new URL("../style.css", import.meta.url)) },
      { find: /^@sourcehaven\/halyard-lit$/, replacement: src("index.ts") },
    ],
  },
  plugins: [csp(), areasPlugin()],
  server: {
    host: "localhost",
    port: 5173,
    strictPort: true,
    // The demo server listens on loopback and checks Host and Origin.
    proxy: { "/halyard": { target: "http://127.0.0.1:7730", changeOrigin: true } },
  },
  preview: {
    host: "localhost",
    port: 4173,
    headers: { "Content-Security-Policy": headerPolicy },
    proxy: { "/halyard": { target: "http://127.0.0.1:7730", changeOrigin: true } },
  },
  build: { outDir: "dist", emptyOutDir: true },
});
