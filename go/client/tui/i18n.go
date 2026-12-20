package tui

import (
	"strings"
	"sync/atomic"
	"time"
)

// The app writes its own text in the shell's language (spec 10). Message
// ids are the English texts; en needs no table.
var tables = map[string]map[string]string{"nl": nl}

var (
	curLang  atomic.Pointer[string]
	curTable atomic.Pointer[map[string]string]
	curZone  atomic.Pointer[time.Location]
)

// pickLang answers the closest language the app has for the BCP 47 tag:
// the exact tag, then its first subtag, then en.
func pickLang(tag string) string {
	tag = strings.ToLower(tag)
	if _, ok := tables[tag]; ok {
		return tag
	}
	first, _, _ := strings.Cut(tag, "-")
	if _, ok := tables[first]; ok {
		return first
	}
	return "en"
}

// deviceZone is the device's zone: time.Local, which follows TZ. Tests
// swap it instead of time.Local, which the runtime reads unguarded.
var deviceZone atomic.Pointer[time.Location]

func init() { deviceZone.Store(time.Local) }

// pickZone answers the IANA zone name, or the device's zone when the name
// is empty or unknown. The device's zone is also the starting zone before
// the shell arrives (spec 10).
func pickZone(name string) *time.Location {
	if name == "" {
		return deviceZone.Load()
	}
	loc, err := time.LoadLocation(name)
	if err != nil || loc.String() == "Local" {
		return deviceZone.Load()
	}
	return loc
}

// envLang answers the language of the POSIX locale: the first of LC_ALL,
// LC_MESSAGES and LANG that is set, as a BCP 47 tag ("nl_NL.UTF-8" gives
// "nl-NL"). The C and POSIX locales give "".
func envLang(getenv func(string) string) string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := getenv(k)
		if v == "" {
			continue
		}
		v, _, _ = strings.Cut(v, ".")
		v, _, _ = strings.Cut(v, "@")
		if v == "C" || v == "POSIX" {
			return ""
		}
		return strings.ReplaceAll(v, "_", "-")
	}
	return ""
}

// setLocale applies the shell's lang and timeZone.
func setLocale(lang, zone string) {
	l := pickLang(lang)
	t := tables[l]
	curLang.Store(&l)
	curTable.Store(&t)
	curZone.Store(pickZone(zone))
}

// T answers the text with id in the current language.
func T(id string) string {
	if t := curTable.Load(); t != nil {
		if s, ok := (*t)[id]; ok {
			return s
		}
	}
	return id
}

// Lang answers the language the app writes its own text in: "en", or a
// language it has a table for, such as "nl". Lenses use it to pick the
// language of their key bar labels ([KeyHint]).
func Lang() string {
	if l := curLang.Load(); l != nil {
		return *l
	}
	return "en"
}

// formatInstant formats an instant raw value (spec 17) in the current time
// zone. ok is false when raw is not an instant.
func formatInstant(raw string) (string, bool) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return "", false
	}
	return t.In(Zone()).Format("2006-01-02 15:04"), true
}

// Zone answers the time zone the app shows times in: the shell's
// timeZone, or the device's zone when the shell has none or one the app
// does not know (spec 10). Lenses use it to put instants on days and
// hours, such as a calendar's day columns and its today mark.
func Zone() *time.Location {
	if loc := curZone.Load(); loc != nil {
		return loc
	}
	return deviceZone.Load()
}

var nl = map[string]string{
	// Status lines and errors.
	"The server sent a path the app cannot open.": "De server stuurde een pad dat de app niet kan openen.",
	"The server sent a page that is not valid.":   "De server stuurde een ongeldige pagina.",
	"Could not load the shell: ":                  "Kon de shell niet laden: ",
	"Review note: ":                               "Reviewnotitie: ",
	"enter save · esc cancel":                     "enter bewaren · esc annuleren",
	"Review capture dropped.":                     "Reviewopname weggegooid.",
	"Could not save the review capture.":          "Kon de reviewopname niet bewaren.",
	"Review saved: ":                              "Review bewaard: ",
	"This page stopped updating after an internal error. Press r to reload.": "Deze pagina wordt niet meer bijgewerkt na een interne fout. Druk op r om te herladen.",
	"Reloading…":                         "Herladen…",
	"Press enter to run %s.":             "Druk op enter voor %s.",
	"No actions on %s.":                  "Geen acties op %s.",
	"This page has no actions.":          "Deze pagina heeft geen acties.",
	"No fields to edit on %s.":           "Geen velden om te bewerken op %s.",
	"Edit ":                              "Bewerk ",
	"Item":                               "Item",
	"Field":                              "Veld",
	"Selected item":                      "Gekozen item",
	"Nowhere to move it.":                "Kan nergens heen.",
	"Cancel":                             "Annuleren",
	"Refused.":                           "Geweigerd.",
	"done.":                              "klaar.",
	"This action is not available here.": "Deze actie is hier niet beschikbaar.",
	"This form is not available here.":   "Dit formulier is hier niet beschikbaar.",
	"The server answered %d %s.":         "De server antwoordde %d %s.",
	"Cannot reach the server.":           "Kan de server niet bereiken.",
	"This page is gone.":                 "Deze pagina bestaat niet meer.",
	"Too many changes are waiting. Try again shortly.":          "Er wachten te veel wijzigingen. Probeer het zo opnieuw.",
	"Not sent: an earlier change to the same item was refused.": "Niet verstuurd: een eerdere wijziging aan hetzelfde item is geweigerd.",
	"Not sent: an earlier change has an unknown result.":        "Niet verstuurd: een eerdere wijziging heeft een onbekende uitkomst.",
	"Not sent: the page is gone.":                               "Niet verstuurd: de pagina bestaat niet meer.",
	"Cancelled.":                                                "Geannuleerd.",
	"Not sent.":                                                 "Niet verstuurd.",
	"No answer from the server: the change may or may not be saved. The page is reloaded.": "Geen antwoord van de server: de wijziging is misschien opgeslagen. De pagina wordt herladen.",
	"The request failed.":                   "Het verzoek is mislukt.",
	"This page is no longer available.":     "Deze pagina is niet meer beschikbaar.",
	"Page not found":                        "Pagina niet gevonden",
	"No access":                             "Geen toegang",
	"Page not available":                    "Pagina niet beschikbaar",
	"Page not loaded":                       "Pagina niet geladen",
	"Loading…":                              "Laden…",
	"Nothing here yet. p for page actions.": "Nog leeg. p voor paginaacties.",
	"A change on a page you left was not saved: the page is gone.":           "Een wijziging op een verlaten pagina is niet opgeslagen: de pagina bestaat niet meer.",
	"A change on a page you left got no answer: it may or may not be saved.": "Een wijziging op een verlaten pagina kreeg geen antwoord: misschien is hij opgeslagen.",
	"A change on a page you left was not sent.":                              "Een wijziging op een verlaten pagina is niet verstuurd.",
	"A change on a page you left was refused.":                               "Een wijziging op een verlaten pagina is geweigerd.",
	"The app does not open this address.":                                    "De app opent dit adres niet.",
	"Open in the browser?":                                                   "Openen in de browser?",
	"Open":                                                                   "Openen",
	"Could not start the browser.":                                           "Kon de browser niet starten.",
	"Opened in the browser.":                                                 "Geopend in de browser.",
	"No matches.":                                                            "Niets gevonden.",
	"The suggestions could not be loaded.":                                   "De suggesties konden niet worden geladen.",
	"This app cannot upload files.":                                          "Deze app kan geen bestanden uploaden.",
	"Uploading…":                                                             "Uploaden…",
	"No bulk action applies to this item.":                                   "Geen bulkactie past bij dit item.",
	"This item cannot be selected with the others.":                          "Dit item kan niet samen met de andere gekozen worden.",
	"At most %d can be selected.":                                            "Je kunt er hoogstens %d kiezen.",
	"No action applies to the selection.":                                    "Geen actie past bij de selectie.",
	"This app cannot download files.":                                        "Deze app kan geen bestanden downloaden.",
	"Save as":                                                                "Opslaan als",
	"Download":                                                               "Downloaden",
	"Downloading…":                                                           "Downloaden…",
	"Saved %d bytes to %s.":                                                  "%d bytes opgeslagen in %s.",
	"That file exists already.":                                              "Dat bestand bestaat al.",
	"The file is too large.":                                                 "Het bestand is te groot.",
	"That is not a file.":                                                    "Dat is geen bestand.",
	"No such file.":                                                          "Dat bestand bestaat niet.",
	"No permission for that file.":                                           "Geen toegang tot dat bestand.",
	"The download stopped: no data for a minute.":                            "De download is gestopt: een minuut geen gegevens.",
	"This input is read-only.":                                               "Dit veld is alleen-lezen.",
	"The input is too long.":                                                 "De invoer is te lang.",
	"Fill in the required inputs.":                                           "Vul de verplichte velden in.",
	"This search cannot be opened.":                                          "Deze zoekopdracht kan niet geopend worden.",
	"This form cannot be sent.":                                              "Dit formulier kan niet verstuurd worden.",
	"Discard unsaved edits?":                                                 "Niet-opgeslagen wijzigingen weggooien?",
	"Keep editing":                                                           "Verder bewerken",
	"Discard and open":                                                       "Weggooien en openen",
	"Discard and close":                                                      "Weggooien en sluiten",
	"Discard and quit":                                                       "Weggooien en stoppen",
	"Discard and go back":                                                    "Weggooien en teruggaan",
	"saving…":                                                                "opslaan…",
	"not saved":                                                              "niet opgeslagen",
	"Not saved.":                                                             "Niet opgeslagen.",

	// Form messages.
	"Choose one.":                  "Kies er een.",
	"Choose at least one.":         "Kies er minstens een.",
	"Required.":                    "Vul dit in.",
	"Enter a number.":              "Vul een getal in.",
	"At least %g.":                 "Minstens %g.",
	"At most %g.":                  "Hoogstens %g.",
	"Use steps of %g.":             "Gebruik stappen van %g.",
	"At least %d characters.":      "Minstens %d tekens.",
	"At most %d characters.":       "Hoogstens %d tekens.",
	"Not in the expected form.":    "Niet in de verwachte vorm.",
	"type to search":               "typ om te zoeken",
	"path of a file":               "pad van een bestand",
	" (Markdown · enter new line)": " (Markdown · enter nieuwe regel)",
	"none":                         "geen",
	"[ ] no":                       "[ ] nee",
	"[x] yes":                      "[x] ja",

	// Values and cards.
	"yes":         "ja",
	"no":          "nee",
	"and %d more": "en nog %d",

	// Key bar.
	"help":                   "hulp",
	"pane":                   "venster",
	"quit":                   "stoppen",
	"go to":                  "ga naar",
	"page":                   "pagina",
	"%d selected":            "%d gekozen",
	"space":                  "spatie",
	"mark":                   "markeren",
	"bulk actions":           "bulkacties",
	"clear":                  "wissen",
	"reload":                 "herladen",
	"select":                 "kiezen",
	"filter":                 "filteren",
	"choose":                 "kiezen",
	"underlined letter runs": "onderstreepte letter voert uit",
	"cancel":                 "annuleren",
	"move":                   "verplaatsen",
	"type to filter":         "typ om te filteren",
	"search":                 "zoeken",
	"Search":                 "Zoeken",
	"close":                  "sluiten",
	"forward":                "vooruit",
	"menu":                   "menu",
	"main":                   "hoofdvenster",
	"back":                   "terug",
	"form":                   "formulier",
	"%s just came under the cursor; press enter again to run it.": "%s staat net onder de cursor; druk nog eens op enter om het uit te voeren.",
	"This app has no search.":                                     "Deze app heeft geen zoekfunctie.",
	"Type to search items.":                                       "Typ om items te zoeken.",
	"Reading…":                                                    "Lezen…",
	"Shows %d entries of more; type the path for others.":         "Toont %d van meer items; typ het pad voor de rest.",
	"%d names cannot be shown; type the path for those.":          "%d namen kunnen niet getoond worden; typ daarvoor het pad.",
	"No files here.":                                              "Geen bestanden hier.",
	"Searching…":                                                  "Zoeken…",
	"Search failed.":                                              "Zoeken mislukt.",
	"Nothing found.":                                              "Niets gevonden.",
	"Search for \"%s\"":                                           "Zoeken naar \"%s\"",
	"%s just appeared under this key; press it again to run it.": "%s staat net onder deze toets; druk nog eens om het uit te voeren.",

	// Menus, status bar and keys help.
	"  ↑ more":                              "  ↑ meer",
	"  ↓ more":                              "  ↓ meer",
	"  (none)":                              "  (geen)",
	"✗ gone":                                "✗ weg",
	"▲ not up to date":                      "▲ niet actueel",
	"try again":                             "opnieuw proberen",
	"%d pending":                            "%d wachtend",
	"  No matches.":                         "  Geen resultaten.",
	" · ctrl+e editor":                      " · ctrl+e editor",
	"Could not make a file for the editor.": "Kon geen bestand maken voor de editor.",
	"Could not read the editor's file; the text is unchanged.": "Kon het bestand van de editor niet lezen; de tekst is niet veranderd.",
	"Discard":                               "Weggooien",
	"Discard changes?":                      "Wijzigingen weggooien?",
	"Nothing here takes a passage.":         "Hier kan geen passage worden gekozen.",
	"Passage":                               "Passage",
	"Saving…":                               "Opslaan…",
	"Select 1 to %d characters.":            "Kies 1 tot %d tekens.",
	"Select a passage first: v, then move.": "Kies eerst een passage: v, dan verplaatsen.",
	"Choose a passage in %s.":               "Kies een passage in %s.",
	"Selection cleared.":                    "Selectie gewist.",
	"Selecting whole lines.":                "Hele regels selecteren.",
	"Selection starts here.":                "De selectie begint hier.",
	"lines":                                 "regels",
	"other end":                             "andere kant",
	"word":                                  "woord",
	"Set $EDITOR to edit in your own editor.":                                                        "Stel $EDITOR in om in je eigen editor te bewerken.",
	"The editor ended with an error; the text is unchanged.":                                         "De editor stopte met een fout; de tekst is niet veranderd.",
	"The editor returned at once. An editor that opens a window must wait, for example code --wait.": "De editor kwam meteen terug. Een editor met een eigen venster moet wachten, bijvoorbeeld code --wait.",
	"The form closed while you edited. Your text is in %s":                                           "Het formulier sloot terwijl je bewerkte. Je tekst staat in %s",
	"The text changed; the selection was cleared.":                                                   "De tekst is veranderd; de selectie is gewist.",
	"The text is over %d bytes or %d lines; it is unchanged.":                                        "De tekst is langer dan %d bytes of %d regels; hij is niet veranderd.",
	"This form has no action to save it.":                                                            "Dit formulier heeft geen actie om het op te slaan.",
	"This passage cannot be sent.":                                                                   "Deze passage kan niet worden verstuurd.",
	"This text cannot be selected here. a offers the action without a passage.":                      "Deze tekst kan hier niet worden geselecteerd. a biedt de actie zonder passage.",
	"ctrl+e editor":           "ctrl+e editor",
	"ctrl+s save":             "ctrl+s opslaan",
	"ctrl+s save · esc close": "ctrl+s opslaan · esc sluiten",
	"ctrl+s submit":           "ctrl+s versturen",
	"enter new line":          "enter nieuwe regel",
	"enter or ctrl+s submit":  "enter of ctrl+s versturen",
	"enter save":              "enter opslaan",
	"enter choose":            "enter kiezen",
	"enter place, take back":  "enter plaatsen, terugzetten",
	"place":                   "plaatsen",
	"take back":               "terugzetten",
	"Nothing placed yet.":     "Nog niets geplaatst.",
	"esc cancel":              "esc annuleren",
	"esc undo or close":       "esc ongedaan maken of sluiten",
	"quote":                   "citeren",
	"enter or ctrl+t browse":  "enter of ctrl+t bladeren",
	"up":                      "omhoog",
	"ctrl+t browse":           "ctrl+t bladeren",
	"space toggle":            "spatie aan/uit",
	"tab next":                "tab volgende",
	"←/→ choose":              "←/→ kiezen",
	"open":                    "openen",
	"edit":                    "bewerken",
	"actions":                 "acties",
	"\n\nGo to":               "\n\nGa naar",
	"This pane":               "Dit venster",
	"↓ more":                  "↓ meer",
	"scroll":                  "scrollen",
	"any other key closes":    "elke andere toets sluit",
	"next/previous":           "volgende/vorige",
	helpText: `Sneltoetsen

  j/k, ↑/↓     volgend item met een actie; scrollt langs tekst
  J/K          volgend/vorig item in het detailvenster
  g/G          eerste, laatste
  pgdn/pgup    een scherm scrollen (ctrl+d/ctrl+u een half)
  enter        wat de statusregel zegt: openen, bewerken, uitvoeren
  a            acties van de selectie
  e            de selectie bewerken: een veld of de bewerkactie;
               een lange tekst opent in $EDITOR
  v            passage kiezen om te citeren (vim-toetsen, v, enter)
  p            paginaacties
  spatie       kiezen voor een bulkactie
  /            filteren
  : of ctrl+k  items zoeken
  r            herladen
  esc          een open overlay- of detailpagina sluiten, anders
               terug; op het eerste scherm het menu openen; in een
               regio de bovenste pagina sluiten
  [ en ]       terug en vooruit (ook alt+←/→)
  m            menu: openen, of weer sluiten
  tab, f6      volgend venster: nav, regio's, hoofdvenster
               (f6 ook vanuit een formulier; ctrl+b werkt ook)
  shift+tab    vorig venster
  ctrl+n       zijbalk automatisch tonen of verbergen
  q            venster sluiten, terug of stoppen op het eerste scherm

De eigen toets van een actie voert die uit op de selectie.
g en dan een navigatietoets opent dat item.`,
}
