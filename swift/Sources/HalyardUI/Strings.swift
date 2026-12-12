import Foundation
import Halyard
import SwiftUI

/// A text the client writes itself (spec 10). Server text is never translated.
public enum Msg: String, CaseIterable, Sendable {
    case settings, cannotReach, tryAgain, notSaved, discardChanges, discard, keepEditing, needsHTTPS
    case choose, none, clear, add, choicesFailed, remove, chooseFile, photo, uploadFailed, preview
    case close, notAvailable, cannotLoad, tryingAgain, notUpToDate, selectionChanged, error
    case openLink, open, cancel, done, select, sending, actions
    case pageGone, cannotShow, links, yes, no, unsupported, loading
    case noLongerApplies, waitForUpload, fillRequired, searchTooLong, actionNotAvailable
    case earlierRefused, earlierFailed, noAnswer, notSent
    case saving, saved, fillThisIn, nothingFound, home, menu, search
    case item, field, selectedItem
}

/// The client's own texts in the shell's language, and the locale and time
/// zone it formats with (spec 10).
public struct UIStrings: Equatable, Sendable {
    /// The table in use: `en` or `nl`.
    public let lang: String
    public let locale: Locale
    public let timeZone: TimeZone

    public static let en = UIStrings(lang: nil, timeZone: nil)

    /// Picks the closest table: the exact tag, then its first subtag, then
    /// `en`. An unknown or missing zone falls back to the device's.
    public init(lang: String?, timeZone: String?, device: TimeZone = .current) {
        let tag = (lang ?? "").lowercased()
        let first = String(tag.split(separator: "-").first ?? "")
        self.lang = tables[tag] != nil ? tag : tables[first] != nil ? first : "en"
        self.locale = (lang?.isEmpty ?? true) ? .current : Locale(identifier: lang!)
        self.timeZone = timeZone.flatMap { TimeZone(identifier: $0) } ?? device
    }

    /// The shell's language and zone, else the starting ones, used before
    /// the shell arrives and when it has none it can use (spec 10). A
    /// missing or unknown starting zone gives the device's.
    public init(shell: Shell?, start: String? = nil, startTimeZone: String? = nil, device: TimeZone = .current) {
        let lang = shell?.lang.flatMap { $0.isEmpty ? nil : $0 } ?? start
        let zone = startTimeZone.flatMap { TimeZone(identifier: $0) } ?? device
        self.init(lang: lang, timeZone: shell?.timeZone, device: zone)
    }

    public func callAsFunction(_ m: Msg) -> String {
        tables[lang]?[m] ?? tables["en"]![m]!
    }

    /// "3 selected".
    public func selected(_ n: Int) -> String { lang == "nl" ? "\(n) gekozen" : "\(n) selected" }

    /// "Move: 3 items".
    public func items(_ label: String, _ n: Int) -> String {
        "\(label): \(n) items"
    }

    /// "Move (2 of 3)".
    public func partOf(_ label: String, _ n: Int, _ total: Int) -> String {
        lang == "nl" ? "\(label) (\(n) van \(total))" : "\(label) (\(n) of \(total))"
    }

    public func selectAtMost(_ n: Int) -> String {
        lang == "nl" ? "Kies hoogstens \(n) items." : "Select at most \(n) items."
    }

    /// The text of a field: an `instant` formatted in the user's time zone
    /// (spec 17), else the server's `value`. Use it wherever a field shows.
    public func shown(_ field: Baseline.Field) -> String {
        if field.kind == .instant, let s = instant(field.raw) { return s }
        return field.value
    }

    /// Formats an `instant` raw value in the user's time zone (spec 17), or
    /// nil when raw is not an instant.
    public func instant(_ raw: String) -> String? {
        guard case .value = parseRaw(kind: "instant", raw: raw) else { return nil }
        let p = ISO8601DateFormatter()
        p.formatOptions = raw.contains(".") ? [.withInternetDateTime, .withFractionalSeconds] : [.withInternetDateTime]
        guard let d = p.date(from: raw) else { return nil }
        let f = DateFormatter()
        f.locale = locale
        f.timeZone = timeZone
        f.dateStyle = .medium
        f.timeStyle = .short
        return f.string(from: d)
    }
}

private let tables: [String: [Msg: String]] = [
    "en": [
        .settings: "Settings", .cannotReach: "Cannot reach the server", .tryAgain: "Try again",
        .notSaved: "Not saved", .discardChanges: "Discard unsaved changes?", .discard: "Discard",
        .keepEditing: "Keep editing", .needsHTTPS: "The server address must use HTTPS",
        .choose: "Choose", .none: "None", .clear: "Clear", .add: "Add",
        .choicesFailed: "The choices could not be loaded.", .nothingFound: "Nothing found", .remove: "Remove", .chooseFile: "Choose file",
        .photo: "Photo", .uploadFailed: "The upload failed.", .preview: "Preview", .close: "Close",
        .notAvailable: "Not available", .cannotLoad: "Cannot load the page", .tryingAgain: "Trying again.",
        .notUpToDate: "Not up to date", .selectionChanged: "The selection changed. Run the action on these items?",
        .error: "Error", .openLink: "Open this link?", .open: "Open", .cancel: "Cancel", .done: "Done",
        .select: "Select", .sending: "Sending", .actions: "Actions",
        .pageGone: "This page is no longer available.", .cannotShow: "This page cannot be shown",
        .links: "Links", .yes: "Yes", .no: "No", .unsupported: "Unsupported", .loading: "Loading",
        .noLongerApplies: "This action no longer applies to the selection.",
        .waitForUpload: "Wait for the upload to finish.", .fillRequired: "Fill in the required fields.",
        .searchTooLong: "The search is too long.", .actionNotAvailable: "This action is not available.",
        .earlierRefused: "Not sent: an earlier change to this item was refused.",
        .earlierFailed: "Not sent: an earlier change failed. The page was reloaded.",
        .noAnswer: "No answer from the server. The change may or may not be saved; the page was reloaded.",
        .notSent: "The action could not be sent. Try again.",
        .saving: "Saving", .saved: "Saved", .fillThisIn: "Fill this in.", .home: "Home", .menu: "Menu", .search: "Search",
        .item: "Item", .field: "Field", .selectedItem: "Selected item",
    ],
    "nl": [
        .settings: "Instellingen", .cannotReach: "Server niet bereikbaar", .tryAgain: "Opnieuw",
        .notSaved: "Niet opgeslagen", .discardChanges: "Wijzigingen weggooien?", .discard: "Weggooien",
        .keepEditing: "Verder bewerken", .needsHTTPS: "Het serveradres moet HTTPS gebruiken",
        .choose: "Kies er een", .none: "Geen", .clear: "Wissen", .add: "Toevoegen",
        .choicesFailed: "De keuzes konden niet worden geladen.", .nothingFound: "Niets gevonden", .remove: "Verwijderen",
        .chooseFile: "Kies bestand", .photo: "Foto", .uploadFailed: "Uploaden mislukt.", .preview: "Voorbeeld",
        .close: "Sluiten", .notAvailable: "Niet beschikbaar", .cannotLoad: "Pagina kan niet worden geladen",
        .tryingAgain: "Opnieuw proberen.", .notUpToDate: "Niet actueel",
        .selectionChanged: "De selectie is veranderd. Actie uitvoeren op deze items?",
        .error: "Fout", .openLink: "Deze link openen?", .open: "Openen", .cancel: "Annuleren", .done: "Klaar",
        .select: "Kies", .sending: "Versturen", .actions: "Paginaacties",
        .pageGone: "Geen pagina gevonden.", .cannotShow: "Deze pagina kan niet worden getoond",
        .links: "Links", .yes: "Ja", .no: "Nee", .unsupported: "Niet ondersteund", .loading: "Laden…",
        .noLongerApplies: "Deze actie geldt niet meer voor de selectie.",
        .waitForUpload: "Wacht tot het uploaden klaar is.", .fillRequired: "Vul de verplichte velden in.",
        .searchTooLong: "De zoekopdracht is te lang.", .actionNotAvailable: "Deze actie is niet beschikbaar.",
        .earlierRefused: "Niet verstuurd: een eerdere wijziging van dit item is geweigerd.",
        .earlierFailed: "Niet verstuurd: een eerdere wijziging is mislukt. De pagina is opnieuw geladen.",
        .noAnswer: "Geen antwoord van de server. De wijziging is misschien opgeslagen; de pagina is opnieuw geladen.",
        .notSent: "De actie kon niet worden verstuurd. Probeer het opnieuw.",
        .saving: "Opslaan…", .saved: "Opgeslagen", .fillThisIn: "Vul dit in.", .home: "Start", .menu: "Menu", .search: "Zoeken",
        .item: "Item", .field: "Veld", .selectedItem: "Gekozen item",
    ],
]

private struct StringsKey: EnvironmentKey {
    static let defaultValue = UIStrings.en
}

extension EnvironmentValues {
    /// The client's own texts, from the shell's `lang` and `timeZone`.
    public var halyardStrings: UIStrings {
        get { self[StringsKey.self] }
        set { self[StringsKey.self] = newValue }
    }
}
