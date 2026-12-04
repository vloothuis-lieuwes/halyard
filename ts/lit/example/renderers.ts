// Renderer scaffold written by halyard gen -lit for vocabulary tasks.
// It is your code now: edit the views, and delete the registration of a type
// you do not want to draw. A type that is not registered is not claimed, so
// the server sends its baseline fallback instead.
//
// Show server text only through Lit text bindings, as below. Never use
// unsafeHTML or innerHTML, and never put a server value in an href, src,
// style or on* attribute.

import { html, nothing } from "lit";
import type { BlockItem, Renderers } from "@sourcehaven/halyard-lit";
import * as tasks from "./tasks.gen.js";

/** Registers the views of vocabulary tasks. Tasks and notes for the Halyard demo. */
export function registerTasks(r: Renderers): void {
  r.vocabulary(tasks.manifest);
  r.block("note@1", tasks.decodeNoteV1, viewTasksNoteV1);
  r.block("task@1", tasks.decodeTaskV1, viewTasksTaskV1);
}

/** Block "note@1". A note on a task. */
function viewTasksNoteV1(it: BlockItem<tasks.NoteV1>) {
  // it.props.author: string
  // it.props.pinned: boolean
  // it.props.text: string
  return html`${it.generic()}`;
}

/** Block "task@1". A task. Edited: a priority tag, the due day and the fields. */
function viewTasksTaskV1(it: BlockItem<tasks.TaskV1>) {
  const p = it.props;
  return html`<div class="task">
    <div class="task-title">
      <span class="hy-label"><bdi>${it.label}</bdi></span>
      ${p.priority !== "normal" ? html`<span class="tag tag-${p.priority}">${p.priority}</span>` : nothing}
    </div>
    ${p.due ? html`<div class="hy-caption">Due <bdi>${p.due}</bdi></div>` : nothing}
    <dl class="hy-fields">${p.fields.map((f) => it.field(f))}</dl>
  </div>`;
}
