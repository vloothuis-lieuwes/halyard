import { Renderers } from "@sourcehaven/halyard-lit";
import "@sourcehaven/halyard-lit/app";
import "@sourcehaven/halyard-lit/style.css";
import "./example.css";
import { registerTasks } from "./renderers.js";

const r = new Renderers();
registerTasks(r);

const app = document.querySelector("halyard-app")!;
app.renderers = r;
app.server = "/halyard";
