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

    @Test func badZoneFallsBackToDevice() {
        let device = TimeZone(identifier: "Asia/Tokyo")!
        #expect(UIStrings(lang: "nl", timeZone: "Mars/Olympus", device: device).timeZone == device)
        #expect(UIStrings(lang: "nl", timeZone: nil, device: device).timeZone == device)
    }

    @Test func everyMessageHasDutch() {
        let en = UIStrings.en, nl = UIStrings(lang: "nl", timeZone: nil)
        for m in Msg.allCases where m != .live && m != .links {
            #expect(nl(m) != en(m), "\(m)")
        }
    }

    @Test func instantInZone() {
        let s = UIStrings(lang: "en-US", timeZone: "Europe/Amsterdam")
        let text = s.instant("2026-12-03T14:00:00Z")
        #expect(text?.contains("3:00") == true)
        #expect(s.instant("2026-12-03") == nil)
    }

    @Test func shellDecodes() throws {
        let json = #"{"halyard":"2.1","title":"Taken","lang":"nl","timeZone":"Europe/Amsterdam","nav":[]}"#
        let shell = try JSONDecoder().decode(Shell.self, from: Data(json.utf8))
        #expect(shell.lang == "nl")
        #expect(UIStrings(shell: shell).timeZone.identifier == "Europe/Amsterdam")
    }
}
