// The Halyard pane in the Elements panel shows what <halyard-app> says about
// the selected element ($0). It evaluates one fixed, read-only expression and
// lets the browser's object viewer show the result, so this extension never
// turns page text into markup.
const INSPECT = `(() => {
  let n = $0;
  while (n) {
    if (n.localName === "halyard-app") {
      return typeof n.inspect === "function" ? n.inspect($0) : "This Halyard client has no inspect().";
    }
    n = n.parentNode ?? n.host ?? null;
  }
  return "Select an element inside <halyard-app>.";
})()`;

chrome.devtools.panels.elements.createSidebarPane("Halyard", (pane) => {
  const show = () => pane.setExpression(INSPECT);
  chrome.devtools.panels.elements.onSelectionChanged.addListener(show);
  chrome.devtools.network.onNavigated.addListener(show);
  show();
});

// The Halyard panel has one control: the overlay of the Lit client, when the
// app loads it (@sourcehaven/halyard/lit/inspect).
chrome.devtools.panels.create("Halyard", "", "panel.html");
