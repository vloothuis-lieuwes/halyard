import { createApp } from "@sourcehaven/halyard-lit/app";
import "@sourcehaven/halyard-lit/style.css";
import "./example.css";
import { tasks } from "./renderers.js";

document.querySelector("#app")!.append(createApp({ vocabularies: [tasks], server: "/halyard" }));
