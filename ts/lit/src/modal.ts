/** Open a Lit dialog once attached. Backdrop dismissal follows the same
 * cancel path as Escape, including any unsaved-change checks. */
export function openModal(el: Element | undefined): void {
  if (!(el instanceof HTMLDialogElement)) return;
  const open = (): void => {
    if (!el.isConnected || el.open) return;
    if ("closedBy" in el) el.setAttribute("closedby", "any");
    else enableBackdrop(el);
    el.showModal();
  };
  if (el.isConnected) open();
  else queueMicrotask(open);
}

// Older webviews retarget backdrop events to the dialog itself. Check both
// ends of the click so selecting text and dragging outside never cancels.
function enableBackdrop(dialog: HTMLDialogElement): void {
  function outside(e: MouseEvent): boolean {
    if (e.target !== dialog || e.button !== 0) return false;
    const r = dialog.getBoundingClientRect();
    return e.clientX < r.left || e.clientX >= r.right || e.clientY < r.top || e.clientY >= r.bottom;
  }
  let pressed = false;
  const down = (e: PointerEvent) => { pressed = outside(e); };
  const click = (e: MouseEvent) => {
    const dismiss = pressed && outside(e);
    pressed = false;
    if (!dismiss || !dialog.open) return;
    if (dialog.requestClose) dialog.requestClose();
    else if (dialog.dispatchEvent(new Event("cancel", { cancelable: true }))) dialog.close();
  };
  dialog.addEventListener("pointerdown", down);
  dialog.addEventListener("click", click);
  dialog.addEventListener("close", () => {
    dialog.removeEventListener("pointerdown", down);
    dialog.removeEventListener("click", click);
  }, { once: true });
}
