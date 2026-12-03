import Foundation

/// The baseline vocabulary. Written by hand until `halyard gen -swift` exists.
public enum Baseline {
    /// The text of `spec/manifests/halyard.json`.
    static let json = #"""
        {
          "halyardManifest": 1,
          "vocabulary": "halyard",
          "doc": "The baseline vocabulary. Every client renders it.",
          "structs": {
            "field": {
              "doc": "One labelled value of an entry.",
              "members": {
                "field": {
                  "type": "string",
                  "default": "",
                  "doc": "The field's key for field actions. Empty: the field cannot be edited."
                },
                "label": {
                  "type": "string",
                  "role": "core",
                  "doc": "The field's name for display."
                },
                "value": {
                  "type": "string",
                  "default": "",
                  "doc": "The value for display."
                }
              }
            }
          },
          "blocks": {
            "entry@1": {
              "doc": "A plain item: its label, optional text and fields.",
              "props": {
                "fields": {
                  "type": "list<field>",
                  "default": [],
                  "doc": "Labelled values, in display order."
                },
                "text": {
                  "type": "string",
                  "default": "",
                  "doc": "Plain text shown under the label."
                }
              }
            }
          },
          "markup": {
            "section@1": {
              "doc": "A heading over a range of blocks.",
              "props": {}
            }
          },
          "links": {
            "related@1": {
              "doc": "The two blocks are related.",
              "props": {}
            }
          }
        }
        """#

    // The literal is part of the program, and a test decodes it.
    public static let manifest = try! JSONDecoder().decode(Manifest.self, from: Data(json.utf8))

    /// One labelled value of an entry.
    public struct Field: Equatable, Sendable {
        public var field: ID
        public var label: String
        public var value: String
    }

    /// The props of block entry@1.
    public struct EntryV1: Equatable, Sendable {
        public var fields: [Field]
        public var text: String

        /// Nil when a core member is bad.
        public init?(_ props: Props?) {
            guard let r = decodeProps(Baseline.manifest, .block, "entry@1", props.map(JSONValue.object)), r.ok else {
                return nil
            }
            text = r.value["text"]?.stringValue ?? ""
            fields = (r.value["fields"]?.arrayValue ?? []).compactMap { entry in
                guard let o = entry.objectValue, let label = o["label"]?.stringValue else { return nil }
                return Field(field: ID(o["field"]?.stringValue ?? ""), label: label,
                    value: o["value"]?.stringValue ?? "")
            }
        }
    }
}
