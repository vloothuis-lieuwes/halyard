/**
 * A ref callback that opens a `<dialog>` as a modal. Lit calls a ref before
 * a new element is attached, so the dialog opens once it is in the document.
 */
export function openModal(el: Element | undefined): void {
  if (!(el instanceof HTMLDialogElement)) return;
  const open = (): void => {
    if (el.isConnected && !el.open) el.showModal();
  };
  if (el.isConnected) open();
  else queueMicrotask(open);
}
