/** Self-contained examples for the Vite dev and preview servers. No project required. */
import type { Connect, Plugin } from "vite";
import type { Page, Action, Block } from "@sourcehaven/halyard";

const entry = (id: string, label: string): Block => ({ id, label, type: "halyard.entry@1" });
const projects: Record<string, string> = { renewal: "Renew certificate", backup: "Review backups", accounts: "Check access" };
const regions = "areas.panel@1";
function fixture(demo: string, path: string): Page | undefined {
  const page: Page = { halyard: "2.1", position: "1", path, title: "", blocks: [] };
  const open: Action = { id: "choose", kind: "open", to: "/tasks/{id}", label: "Review", scope: { level: "block" }, region: "tasks-detail" };
  if (path === "/") {
    const dashboard = demo === "dashboard";
    page.title = dashboard ? "Team dashboard" : "Weekly planner";
    page.blocks = [entry("tasks-list", "Tasks"), entry("tasks-detail", "Details"), entry("workload", "Weekly capacity · 18 of 25 hours assigned")];
    page.regions = [
      { id: "tasks-list", type: regions, path: "/tasks" },
      { id: "tasks-detail", type: regions, path: "/summary" },
    ];
    if (dashboard) {
      page.blocks.push(entry("risks-list", "Risks"), entry("risks-detail", "Risk details"));
      page.regions.push({ id: "risks-list", type: regions, path: "/risks" }, { id: "risks-detail", type: regions, path: "/risk-summary" });
    }
    if (demo === "selected") page.actions = [{ ...open, id: "selected", scope: { level: "page" }, to: "/tasks/renewal", label: "Review certificate" }];
  } else if (path === "/tasks") {
    page.blocks = Object.entries(projects).map(([id, name]) => entry(id, name));
    page.actions = [open];
  } else if (path === "/risks") {
    page.blocks = [entry("expiry", "Certificate expiry"), entry("retention", "Backup retention")];
    page.actions = [{ ...open, region: "risks-detail", to: "/risks/{id}" }];
  } else if (path === "/summary" || path === "/risk-summary" || path.startsWith("/risks/")) {
    const [title, body] = path === "/summary" ? ["Team summary", "Three tasks due this week"] :
      path === "/risk-summary" ? ["Risk summary", "Two open risks"] :
      path === "/risks/expiry" ? ["Certificate expiry", "Expiry in 12 days"] : ["Backup retention", "Review scheduled for Friday"];
    page.title = title!;
    page.blocks = [entry("summary", body!)];
  } else if (path.startsWith("/tasks/") && Object.hasOwn(projects, path.slice(7))) {
    page.title = projects[path.slice(7)]!;
    page.blocks = [
      { id: "name", type: "halyard.input@1", label: "Task", props: { name: "name", value: page.title, required: true } },
      entry("blockers", "Waiting for team approval"),
    ];
    page.markup = [{ id: "edit", kind: "halyard.form@1", start: "name", end: "name", label: "Edit task" }];
    page.actions = [{ id: "save", label: "Save", kind: "submit", form: "edit", scope: { level: "markup", target: "edit" }, props: { "halyard.saveBeforeLeave": true } }];
  } else return;
  return page;
}

export function areasPlugin(): Plugin {
  const attach = (server: { middlewares: Connect.Server }) => {
    server.middlewares.use("/area-demo", (req, res) => {
      const url = new URL(req.url ?? "/", "http://localhost");
      const [, demo, endpoint] = url.pathname.split("/");
      const json = (body: unknown) => {
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify(body));
      };
      switch (endpoint) {
        case "caps": return json({ caps: "demo" });
        case "shell": return json({ halyard: "2.1", title: "Operations", home: "/" });
        case "stream": res.statusCode = 204; return res.end();
        case "page": {
          const page = fixture(demo!, url.searchParams.get("path") ?? "");
          if (page) return json(page);
          break;
        }
        case "submit": {
          // Simulate persistence and a refusal without writing anything to disk.
          let body = "";
          req.on("data", (chunk) => { if (body.length < 8192) body += String(chunk); });
          req.on("end", () => {
            try {
              const { path, values } = JSON.parse(body);
              const id = String(path).slice(7);
              if (Object.hasOwn(projects, id) && typeof values?.name === "string" && values.name && values.name !== "reject") {
                projects[id] = values.name;
                return json({ outcome: "stored" });
              }
            } catch { /* malformed form */ }
            json({ outcome: "refused", refused: [{ code: "invalid", detail: "Choose another task name.", path: "/values/name" }] });
          });
          return;
        }
      }
      res.statusCode = 404;
      json({ code: "not_found" });
    });
  };
  return { name: "area-examples", configureServer: attach, configurePreviewServer: attach };
}
