import { createApp } from "@sourcehaven/halyard-lit/app";
import "@sourcehaven/halyard-lit/style.css";
import "./example.css";
import { tasks } from "./renderers.js";

const demo = new URLSearchParams(location.search).get("areas");
const root = document.querySelector("#app")!;
if (demo && ["planner", "dashboard", "embedded", "selected"].includes(demo)) {
  root.classList.add("areas-demo", demo);
  root.append(createApp({ routing: "memory", server: "/area-demo/" + demo, vocabularies: [{
    manifest: { halyardManifest: 1, vocabulary: "areas", regions: { "panel@1": { props: {} } } },
    renderers: (r) => r.region("areas.panel@1", {
      placement: "trailing", rule: "push", transient: true,
      area: (id) => ({
        block: id, type: "halyard.entry@1",
        drill: (width) => id.endsWith("-detail") && width < 840,
        initialAction: id === "tasks-detail" ? "selected" : undefined,
      }),
    }),
  }] }));
} else root.append(createApp({ vocabularies: [tasks], server: "/halyard" }));

// The inspection toolbar with edit mode, in development only.
if (import.meta.env.DEV) void import("@sourcehaven/halyard-lit/inspect-edit");
