// Toggles the overlay of the inspected page. The answer is one of a few
// fixed values; nothing from the page is shown here.
const TOGGLE = `(() => {
  if (!customElements.get("hy-inspect-overlay")) return "missing";
  const el = document.querySelector("hy-inspect-overlay") ?? document.body.appendChild(document.createElement("hy-inspect-overlay"));
  return el.toggle() ? "on" : "off";
})()`;

const TEXT = {
  on: "Overlay on.",
  off: "Overlay off.",
  missing: "This page does not load @sourcehaven/halyard/lit/inspect.",
};

const state = document.getElementById("state");
document.getElementById("toggle").addEventListener("click", () => {
  chrome.devtools.inspectedWindow.eval(TOGGLE, (result, error) => {
    state.textContent = error ? "Could not reach the page." : (TEXT[result] ?? "Unexpected answer.");
  });
});
