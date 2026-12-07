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

// pickZone answers the IANA zone name, or the device's zone when the name
// is empty or unknown. The device's zone is time.Local, which follows TZ:
// it is also the starting zone before the shell arrives (spec 10).
func pickZone(name string) *time.Location {
	if name == "" {
		return time.Local
	}
	loc, err := time.LoadLocation(name)
	if err != nil || loc.String() == "Local" {
		return time.Local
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
	t := tables[pickLang(lang)]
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
	return time.Local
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
	"Nowhere to move it.":                "Kan nergens heen.",
	"Cancel":                             "Annuleren",
	"Refused.":                           "Geweigerd.",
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
	"esc to go back":                        "esc om terug te gaan",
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
	"Discard and go back":                                                    "Weggooien en teruggaan",
	"saving…":                                                                "opslaan…",
	"saved":                                                                  "opgeslagen",
	"not saved":                                                              "niet opgeslagen",
	"Not saved.":                                                             "Niet opgeslagen.",
	"tab next · ←/→ choose · space toggle · enter save · esc undo or close": "tab volgende · ←/→ kiezen · spatie aan/uit · enter opslaan · esc ongedaan maken of sluiten",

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
	"tab next · ←/→ choose · space toggle · enter or ctrl+s submit · esc cancel": "tab volgende · ←/→ kiezen · spatie aan/uit · enter of ctrl+s versturen · esc annuleren",

	// Values and cards.
	"yes":         "ja",
	"no":          "nee",
	"and %d more": "en nog %d",

	// Menus, status bar and keys help.
	"enter choose · esc cancel": "enter kiezen · esc annuleren",
	"  ↑ more":                  "  ↑ meer",
	"  ↓ more":                  "  ↓ meer",
	"  (none)":                  "  (geen)",
	"● gone":                    "● weg",
	"● live":                    "● live",
	"● static":                  "● statisch",
	"● reconnecting":            "● opnieuw verbinden",
	"● connecting":              "● verbinden",
	" · %d pending":             " · %d wachtend",
	"%d selected · space mark · a bulk actions · esc clear": "%d gekozen · spatie markeren · a bulkacties · esc wissen",
	"enter open · tab page · ? help · q quit":               "enter openen · tab pagina · ? hulp · q stoppen",
	"a actions · e edit · p page":                           "a acties · e bewerken · p pagina",
	"open":                                                  "openen",
	"edit":                                                  "bewerken",
	"actions":                                               "acties",
	" · space select":                                       " · spatie kiezen",
	" · / filter":                                           " · / filteren",
	" · esc close":                                          " · esc sluiten",
	" · esc main":                                           " · esc hoofdvenster",
	" · esc back":                                           " · esc terug",
	" · tab pane · ? help · q quit":                         " · tab venster · ? hulp · q stoppen",
	"\n\nGo to":                                             "\n\nGa naar",
	"Any key closes this help.":                             "Elke toets sluit deze hulp.",
	helpText: `Sneltoetsen

  j/k, ↑/↓     verplaatsen
  g/G          eerste, laatste
  enter        selectie openen
  a            acties van de selectie
  e            een veld van de selectie bewerken
  p            paginaacties
  spatie       kiezen voor een bulkactie
  /            filteren
  r            herladen
  esc          terug, of de selectie wissen; in een regio
               de bovenste pagina sluiten
  tab, ctrl+b  volgend venster: nav, regio's, hoofdvenster
               (ctrl+b ook vanuit een formulier)
  shift+tab    vorig venster
  q            stoppen

De eigen toets van een actie voert die uit op de selectie.
g en dan een navigatietoets opent dat item.`,
}
