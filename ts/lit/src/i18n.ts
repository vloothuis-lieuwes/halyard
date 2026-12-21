import { parseRaw, pickLang, usableLocale, usableTimeZone, type Shell } from "@sourcehaven/halyard";

/** The texts the client writes itself, by message id (spec 10). */
const en = {
  loading: "Loading…",
  cancel: "Cancel",
  close: "Close",
  back: "Back",
  previous: "Previous",
  showEmpty: "Show empty fields",
  hideEmpty: "Hide empty fields",
  next: "Next",
  dismiss: "Dismiss",
  tryAgain: "Try again",
  saving: "Saving…",
  notSaved: "Not saved",
  yes: "Yes",
  no: "No",
  none: "None",
  choose: "Choose",
  nothingFound: "Nothing found.",
  nothingHere: "Nothing here.",
  links: "Links",
  actions: "Actions",
  pageActions: "Page actions",
  navigation: "Navigation",
  search: "Search",
  savedView: "Saved view",
  savedViews: "Saved views for this page",
  saveView: "Save current view",
  viewName: "View name",
  removeView: "Remove view",
  saveViewHint: "Filters are saved in this browser. Reusing a name replaces the view.",
  paletteHint: "Find an item…",
  find: "Find",
  searching: "Searching…",
  searchFailed: "Search failed.",
  keyboardShortcuts: "Keyboard shortcuts",
  keyMove: "Move between items",
  keyOpen: "Open the selected item",
  keyClear: "Clear the selection or close",
  keyThis: "This list",
  keySearch: "Search on this page",
  resizeSidebar: "Resize sidebar",
  hideSidebar: "Hide sidebar",
  showSidebar: "Show sidebar",
  keySidebar: "Hide or show the sidebar",
  menuFailed: "The menu cannot load.",
  exitPresentation: "Exit presentation",
  present: "Present",
  nowhereToMove: "There is nowhere to move this.",
  saveChanges: "Save changes before leaving?",
  discard: "Discard",
  discardChanges: "Discard unsaved changes?",
  serverHttps: "The server address must use HTTPS.",
  cannotReach: "Cannot reach the server.",
  notAvailable: "Not available",
  pageGone: "This page is no longer available.",
  cannotLoad: "Cannot load the page",
  tryingAgain: "Trying again.",
  newerPage: "This page is newer than this app understands. It is shown in a simple form.",
  cannotShow: "This page cannot be shown",
  stateSending: "Sending",
  notUpToDate: "Not up to date",
  chosenItems: "Chosen items",
  chosen: "{0} chosen",
  nOfM: "({0} of {1})",
  markMore: "{0} (+{1} more)",
  noActionApplies: "No action applies to them.",
  clearChoice: "Clear the choice",
  chooseItem: "Choose {0}",
  item: "Item",
  field: "Field",
  selectedItem: "Selected item",
  panel: "Panel",
  fillRequired: "Fill in the required fields.",
  notAvailableAction: "This action is not available.",
  tooLong: "The input is too long.",
  chosenGone: "The chosen items are no longer on the page.",
  noAnswer: "The server did not answer. The page was fetched again.",
  notSent: "The action could not be sent. Try again.",
  sandboxed: "Inspector edits are shown on this page, so nothing is sent. Reset them to send.",
  leftRefused: "An action on a page you left was refused.",
  leftWarnings: "An action on a page you left was stored with warnings.",
  uploading: "Uploading",
  uploadFailed: "The file could not be uploaded.",
  fileTooLarge: "The file is too large.",
  tooManyFiles: "Too many files wait to be sent. Submit the form, or wait and try again.",
  uploadForbidden: "You may not upload this file.",
  choicesFailed: "The choices could not be loaded.",
  chooseAtLeastOne: "Choose at least one.",
  fillThisIn: "Fill this in.",
  enterNumber: "Enter a number.",
  enterDate: "Enter a valid date.",
  atLeast: "At least {0}.",
  atMost: "At most {0}.",
  steps: "Use steps of {0}.",
  waitUpload: "Wait for the upload to finish.",
  chooseFile: "Choose a file.",
  chooseFromList: "Choose one from the list.",
  chooseOne: "Choose one.",
  atLeastChars: "At least {0} characters.",
  atMostChars: "At most {0} characters.",
  chooseColor: "Choose color",
  chooseColorOf: "Choose {0} color",
  colorHelp: "Choose a color, then select Use color to apply it.",
  useColor: "Use color",
  colorGuidance: "Enter a six-digit HEX color or choose a color.",
  noColor: "No color selected.",
  home: "Home",
  menu: "Menu",
  tabs: "Main navigation",
};

export type MessageId = keyof typeof en;

const nl: Record<MessageId, string> = {
  loading: "Laden…",
  cancel: "Annuleren",
  close: "Sluiten",
  back: "Terug",
  previous: "Vorige",
  showEmpty: "Lege velden tonen",
  hideEmpty: "Lege velden verbergen",
  next: "Volgende",
  dismiss: "Wegdoen",
  tryAgain: "Opnieuw proberen",
  saving: "Opslaan…",
  notSaved: "Niet opgeslagen",
  yes: "Ja",
  no: "Nee",
  none: "Geen",
  choose: "Kies",
  nothingFound: "Niets gevonden.",
  nothingHere: "Leeg.",
  links: "Links",
  actions: "Acties",
  pageActions: "Paginaacties",
  navigation: "Navigatie",
  search: "Zoeken",
  savedView: "Opgeslagen weergave",
  savedViews: "Opgeslagen weergaven voor deze pagina",
  saveView: "Huidige weergave opslaan",
  viewName: "Naam van weergave",
  removeView: "Weergave verwijderen",
  saveViewHint: "Filters worden in deze browser opgeslagen. Een bestaande naam vervangt de weergave.",
  paletteHint: "Zoek een item…",
  find: "Zoeken",
  searching: "Zoeken…",
  searchFailed: "Zoeken is mislukt.",
  keyboardShortcuts: "Sneltoetsen",
  keyMove: "Tussen items bewegen",
  keyOpen: "Het gekozen item openen",
  keyClear: "Keuze wissen of sluiten",
  keyThis: "Deze lijst",
  keySearch: "Zoeken op deze pagina",
  resizeSidebar: "Zijbalk breder of smaller maken",
  hideSidebar: "Zijbalk verbergen",
  showSidebar: "Zijbalk tonen",
  keySidebar: "Zijbalk verbergen of tonen",
  menuFailed: "Het menu kan niet laden.",
  exitPresentation: "Presentatie stoppen",
  present: "Presenteren",
  nowhereToMove: "Dit kan nergens heen.",
  saveChanges: "Wijzigingen opslaan voor vertrek?",
  discard: "Weggooien",
  discardChanges: "Niet-opgeslagen wijzigingen weggooien?",
  serverHttps: "Het serveradres moet HTTPS gebruiken.",
  cannotReach: "De server is niet bereikbaar.",
  notAvailable: "Niet beschikbaar",
  pageGone: "Geen pagina gevonden.",
  cannotLoad: "De pagina kan niet laden",
  tryingAgain: "Opnieuw proberen…",
  newerPage: "Deze pagina is nieuwer dan deze app begrijpt. Hij wordt eenvoudig getoond.",
  cannotShow: "Deze pagina kan niet worden getoond",
  stateSending: "Versturen",
  notUpToDate: "Niet actueel",
  chosenItems: "Gekozen items",
  chosen: "{0} gekozen",
  nOfM: "({0} van {1})",
  markMore: "{0} (+{1} meer)",
  noActionApplies: "Geen actie past hierop.",
  clearChoice: "Keuze wissen",
  chooseItem: "{0} kiezen",
  item: "Item",
  field: "Veld",
  selectedItem: "Gekozen item",
  panel: "Paneel",
  fillRequired: "Vul de verplichte velden in.",
  notAvailableAction: "Deze actie is niet beschikbaar.",
  tooLong: "De invoer is te lang.",
  chosenGone: "De gekozen items staan niet meer op de pagina.",
  noAnswer: "De server antwoordde niet. De pagina is opnieuw opgehaald.",
  notSent: "De actie kon niet worden verstuurd. Probeer het opnieuw.",
  sandboxed: "Op deze pagina staan wijzigingen uit de inspector, dus er wordt niets verstuurd. Zet ze terug om te versturen.",
  leftRefused: "Een actie op een pagina die je verliet, is geweigerd.",
  leftWarnings: "Een actie op een pagina die je verliet, is met waarschuwingen opgeslagen.",
  uploading: "Uploaden",
  uploadFailed: "Het bestand kon niet worden geüpload.",
  fileTooLarge: "Het bestand is te groot.",
  tooManyFiles: "Te veel bestanden wachten. Verstuur het formulier, of wacht en probeer opnieuw.",
  uploadForbidden: "Je mag dit bestand niet uploaden.",
  choicesFailed: "De keuzes konden niet laden.",
  chooseAtLeastOne: "Kies er minstens een.",
  fillThisIn: "Vul dit in.",
  enterNumber: "Vul een getal in.",
  enterDate: "Vul een geldige datum in.",
  atLeast: "Minstens {0}.",
  atMost: "Hoogstens {0}.",
  steps: "Gebruik stappen van {0}.",
  waitUpload: "Wacht tot de upload klaar is.",
  chooseFile: "Kies een bestand.",
  chooseFromList: "Kies er een uit de lijst.",
  chooseOne: "Kies er een.",
  atLeastChars: "Minstens {0} tekens.",
  atMostChars: "Hoogstens {0} tekens.",
  chooseColor: "Kleur kiezen",
  chooseColorOf: "Kleur van {0} kiezen",
  colorHelp: "Kies een kleur en kies dan Kleur gebruiken.",
  useColor: "Kleur gebruiken",
  colorGuidance: "Vul een HEX-kleur van zes tekens in of kies een kleur.",
  noColor: "Geen kleur gekozen.",
  home: "Start",
  menu: "Menu",
  tabs: "Hoofdnavigatie",
};

const tables: Record<string, Record<MessageId, string>> = { en, nl };

/** The language, Intl locale and time zone in use. */
export interface Locale {
  lang: string;
  locale: string | undefined;
  timeZone: string | undefined;
}

let current: Locale = { lang: "en", locale: undefined, timeZone: undefined };

/**
 * The locale before the shell arrives (spec 10): the first tag that is set,
 * such as the host's `lang` attribute, the page's `lang`, then the browser
 * language.
 */
export function startLocale(...tags: (string | null | undefined)[]): Locale {
  return localeOf({ lang: tags.find((t) => typeof t === "string" && t.trim() !== "")?.trim() });
}

/** The locale for a shell's `lang` and `timeZone`, ignoring values it cannot use (spec 10). */
export function localeOf(shell: Pick<Shell, "lang" | "timeZone"> | null | undefined): Locale {
  return {
    lang: pickLang(shell?.lang, Object.keys(tables), "en"),
    locale: usableLocale(shell?.lang),
    timeZone: usableTimeZone(shell?.timeZone),
  };
}

/** Sets the locale the client writes in. The app calls it when it loads the shell. */
export function setLocale(l: Locale): void {
  current = l;
}

/** The locale in use. */
export function getLocale(): Locale {
  return current;
}

/** The client's own text for id, with `{0}`, `{1}` replaced by args. */
export function msg(id: MessageId, ...args: (string | number)[]): string {
  const s = tables[current.lang]?.[id] ?? en[id];
  return s.replace(/\{(\d)\}/g, (_, i: string) => String(args[Number(i)] ?? ""));
}

/** A number formatted for the language in use. */
export function formatNumber(n: number): string {
  return new Intl.NumberFormat(current.locale).format(n);
}

/**
 * The client's own formatting of a field's raw value (spec 17), or null when
 * it has none: then the field's `value` is shown. An instant is shown in the
 * shell's time zone; a date is never shifted.
 */
export function formatRaw(kind: string, raw: string, currency = ""): string | null {
  const v = parseRaw(kind, raw, currency);
  if (v === null || v === "malformed") return null;
  const loc = current.locale;
  switch (v.kind) {
    case "number":
      return new Intl.NumberFormat(loc, { maximumFractionDigits: 20 }).format(Number(v.raw));
    case "money":
      return new Intl.NumberFormat(loc, { style: "currency", currency: v.currency }).format(Number(v.raw));
    case "date": {
      const [y, m, d] = v.raw.split("-").map(Number) as [number, number, number];
      const at = new Date(Date.UTC(2000, m - 1, d));
      at.setUTCFullYear(y);
      return new Intl.DateTimeFormat(loc, { dateStyle: "medium", timeZone: "UTC" }).format(at);
    }
    case "instant": {
      const at = new Date(v.raw);
      if (Number.isNaN(at.getTime())) return null;
      return new Intl.DateTimeFormat(loc, { dateStyle: "medium", timeStyle: "short", timeZone: current.timeZone }).format(at);
    }
  }
}
