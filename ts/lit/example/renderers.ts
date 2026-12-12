// Renderer scaffold written by halyard gen -lit for vocabulary tasks.
// It is your code now: edit the views, and delete the registration of a type
// you do not want to draw. A type that is not registered is not claimed, so
// the server sends its baseline fallback instead.
//
// Show server text only through Lit text bindings, as below. Never use
// unsafeHTML or innerHTML, and never put a server value in an href, src,
// style or on* attribute.

import { html, nothing } from "lit";
import { deckLens, deckOptions, type BlockItem, type Renderers, type Vocabulary } from "@sourcehaven/halyard-lit";
import * as gen from "./tasks.gen.js";

/** Vocabulary tasks: tasks and notes for the Halyard demo. Pass it to createApp. */
export const tasks: Vocabulary = { manifest: gen.manifest, renderers: registerTasks };

/** Registers the views of vocabulary tasks. */
function registerTasks(r: Renderers): void {
  r.lens("tasks.deck@1", gen.decodeDeckV1, deckLens, deckOptions);
  r.block("tasks.note@1", gen.decodeNoteV1, viewTasksNoteV1);
  r.block("tasks.task@1", gen.decodeTaskV1, viewTasksTaskV1);
}

/** Block "tasks.note@1". A note on a task. */
function viewTasksNoteV1(it: BlockItem<gen.NoteV1>) {
  // it.props.author: string
  // it.props.pinned: boolean
  // it.props.text: string
  return html`${it.generic()}`;
}

/** Block "tasks.task@1". A task. Edited: a priority tag, the due day and the fields. */
function viewTasksTaskV1(it: BlockItem<gen.TaskV1>) {
  const p = it.props;
  return html`<div class="task">
    <div class="task-title">
      <span class="hy-label"><bdi>${it.name ?? ""}</bdi></span>
      ${p.priority !== "normal" ? html`<span class="tag tag-${p.priority}">${p.priority}</span>` : nothing}
    </div>
    ${p.due ? html`<div class="hy-caption">Due <bdi>${p.due}</bdi></div>` : nothing}
    <dl class="hy-fields">${p.fields.map((f) => it.field(f))}</dl>
  </div>`;
}
