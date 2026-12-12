import Foundation
import Testing
@testable import Halyard
@testable import HalyardUI

@Suite struct StringsTests {
    @Test func dutch() {
        let s = UIStrings(lang: "nl", timeZone: "Europe/Amsterdam")
        #expect(s.lang == "nl")
        #expect(s(.cancel) == "Annuleren")
        #expect(s.selected(2) == "2 gekozen")
        #expect(s.timeZone.identifier == "Europe/Amsterdam")
    }

    @Test func firstSubtag() {
        #expect(UIStrings(lang: "en-GB", timeZone: nil).lang == "en")
        #expect(UIStrings(lang: "nl-BE", timeZone: nil)(.close) == "Sluiten")
        #expect(UIStrings(lang: "fr", timeZone: nil)(.cancel) == "Cancel")
        #expect(UIStrings(lang: nil, timeZone: nil).lang == "en")
    }

    @Test func startingLanguage() throws {
        #expect(UIStrings(shell: nil, start: "nl-NL")(.loading) == UIStrings(lang: "nl", timeZone: nil)(.loading))
        #expect(UIStrings(shell: nil, start: "nl")(.cannotReach) != UIStrings.en(.cannotReach))
        let en = try decodeJSON(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","lang":"en","nav":[]}"#.utf8))
        #expect(UIStrings(shell: en, start: "nl").lang == "en")
        let none = try decodeJSON(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","nav":[]}"#.utf8))
        #expect(UIStrings(shell: none, start: "nl").lang == "nl")
        #expect(UIStrings(shell: nil, start: nil).lang == "en")
    }

    @Test func startingTimeZone() throws {
        let device = TimeZone(identifier: "Asia/Tokyo")!
        let ny = TimeZone(identifier: "America/New_York")!
        #expect(UIStrings(shell: nil, startTimeZone: "America/New_York", device: device).timeZone == ny)
        #expect(UIStrings(shell: nil, startTimeZone: "Mars/Olympus", device: device).timeZone == device)
        let ams = try decodeJSON(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","timeZone":"Europe/Amsterdam","nav":[]}"#.utf8))
        #expect(UIStrings(shell: ams, startTimeZone: "America/New_York").timeZone.identifier == "Europe/Amsterdam")
        let bad = try decodeJSON(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","timeZone":"Mars/Olympus","nav":[]}"#.utf8))
        #expect(UIStrings(shell: bad, startTimeZone: "America/New_York", device: device).timeZone == ny)
    }

    @Test func badZoneFallsBackToDevice() {
        let device = TimeZone(identifier: "Asia/Tokyo")!
        #expect(UIStrings(lang: "nl", timeZone: "Mars/Olympus", device: device).timeZone == device)
        #expect(UIStrings(lang: "nl", timeZone: nil, device: device).timeZone == device)
    }

    @Test func everyMessageHasDutch() {
        let en = UIStrings.en, nl = UIStrings(lang: "nl", timeZone: nil)
        // "Links", "Menu" and "Item" are the same word in both.
        for m in Msg.allCases where m != .links && m != .menu && m != .item {
            #expect(nl(m) != en(m), "\(m)")
        }
    }

    @Test func instantInZone() {
        let s = UIStrings(lang: "en-US", timeZone: "Europe/Amsterdam")
        let text = s.instant("2026-12-03T14:00:00Z")
        #expect(text?.contains("3:00") == true)
        #expect(s.instant("2026-12-03") == nil)
    }

    @Test func fieldsShowInstantsInTheUsersZone() {
        let s = UIStrings(lang: "en-US", timeZone: "Europe/Amsterdam")
        let at = Baseline.Field(["label": .string("When"), "value": .string("3 Dec 2026, 14:00 UTC"),
            "kind": .string("instant"), "raw": .string("2026-12-03T14:00:00Z")])
        #expect(s.shown(at).contains("3:00") == true)
        #expect(!s.shown(at).contains("UTC"))
        let plain = Baseline.Field(["label": .string("By"), "value": .string("Demo")])
        #expect(s.shown(plain) == "Demo")
        let bad = Baseline.Field(["value": .string("soon"), "kind": .string("instant"), "raw": .string("x")])
        #expect(s.shown(bad) == "soon")
    }

    @Test func shellDecodes() throws {
        let json = #"{"halyard":"2.1","title":"Taken","lang":"nl","timeZone":"Europe/Amsterdam","nav":[]}"#
        let shell = try JSONDecoder().decode(Shell.self, from: Data(json.utf8))
        #expect(shell.lang == "nl")
        #expect(UIStrings(shell: shell).timeZone.identifier == "Europe/Amsterdam")
    }
}
