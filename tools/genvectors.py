#!/usr/bin/env python3
"""Writes spec/vectors/*.json.

The expectations here are written by hand from the spec. This script only
saves typing: it builds the pages and copies them. It does not implement the
algorithms it tests. Run: python3 tools/genvectors.py
"""
import copy
import hashlib
import json
import os
import re

OUT = os.path.join(os.path.dirname(__file__), "..", "spec", "vectors")


def card(id, label, cls=None, fields=None, text=None, v=None):
    b = {"id": id, "type": "entry@1", "label": label}
    props = {}
    if fields:
        props["fields"] = [{"field": f, "label": l, "value": val} for f, l, val in fields]
    if text:
        props["text"] = text
    if props:
        b["props"] = props
    if cls:
        b["class"] = cls
    if v:
        b["v"] = v
    return b


def lane(id, label, start=None, end=None, at=None, parent=None):
    m = {"id": id, "kind": "section@1", "label": label}
    if parent:
        m["parent"] = parent
    if start:
        m["start"], m["end"] = start, end or start
    if at:
        m["at"] = at
    return m


def page(path, blocks, markup, **kw):
    p = {"halyard": "2.0", "path": path, "title": kw.pop("title", "Board"), "position": "p1",
         "blocks": blocks}
    if markup:
        p["markup"] = markup
    p.update(kw)
    return p


def M(id, *children):
    return {"m": id, "c": list(children)}


ACTIONS = [
    {"id": "new", "kind": "submit", "label": "New", "scope": {"level": "page"}, "submit": True},
    {"id": "needs-subject", "kind": "open", "label": "Mine", "scope": {"level": "page"}, "to": "/item/{subject}"},
    {"id": "open", "kind": "open", "label": "Open", "scope": {"level": "block"}, "to": "/item/{id}"},
    {"id": "start", "kind": "submit", "label": "Start", "scope": {"level": "block", "target": {"type": "entry@1"}}, "submit": True, "touches": ["status"]},
    {"id": "archive", "kind": "submit", "label": "Archive", "scope": {"level": "block"}, "submit": True},
    {"id": "add-here", "kind": "submit", "label": "Add", "scope": {"level": "markup", "target": {"kind": "section@1"}}, "submit": True},
    {"id": "clear", "kind": "submit", "label": "Clear", "scope": {"level": "markup", "target": "lane:done"}, "submit": True},
    {"id": "prio", "kind": "submit", "label": "Priority", "scope": {"level": "field", "field": "priority", "target": {"type": "entry@1"}}, "submit": True, "optimistic": "set", "touches": ["priority"]},
    {"id": "move", "kind": "submit", "label": "Move", "scope": {"level": "gesture", "gesture": "drop", "target": {"kind": "section@1"}}, "submit": True, "optimistic": "move", "touches": ["status"]},
    {"id": "odd", "kind": "open", "label": "Odd", "to": "/odd", "scope": {"level": "block", "target": {"color": "red"}}},
    {"id": "doing-only", "kind": "open", "label": "Doing only", "scope": {"level": "block", "target": {"parent": "lane:doing"}}, "to": "/x/{id}"},
]
CLASSES = {
    "c1": {"actions": ["start"], "edit": ["priority"], "drop": ["lane:doing", "lane:done"]},
    "c2": {"drop": ["*"]},
}


def board():
    return page("/board", [
        card("A", "Alpha", "c1", [("priority", "Priority", "high")], v={"status": "s1", "priority": "p1"}),
        card("B", "Beta", "c2"),
        card("C", "Gamma", "c1", text="Some text"),
    ], [
        lane("lane:todo", "Todo", "A", "B"),
        lane("lane:doing", "Doing", "C"),
        lane("lane:done", "Done"),
    ])


def swim():
    g = lambda id, t, s, e: {"id": id, "kind": "section@1", "label": t, "start": s, "end": e}
    return page("/board?swim=priority", [card("A", "Alpha"), card("B", "Beta"), card("C", "Gamma"), card("D", "Delta")], [
        g("group:high", "High", "A", "B"),
        lane("lane:high:todo", "Todo", "A", parent="group:high"),
        lane("lane:high:doing", "Doing", at="B", parent="group:high"),
        lane("lane:high:done", "Done", "B", parent="group:high"),
        g("group:low", "Low", "C", "D"),
        lane("lane:low:todo", "Todo", at="C", parent="group:low"),
        lane("lane:low:doing", "Doing", "C", "D", parent="group:low"),
        lane("lane:low:done", "Done", parent="group:low"),
    ])


BASELINE_TYPES = {"entry": "halyard", "section": "halyard", "related": "halyard"}
CORE_CAPS = {"edit", "nav", "many", "upload"}
TYPE_MAPS = ("blocks", "markup", "links", "lenses", "decorations", "actions", "regions")
_TOKEN = re.compile(r"(?<![\w.@])([a-z][a-z0-9-]*)@([0-9]+)(?![\w@])")


def _vocabs(case):
    """Name part to vocabulary for the types a case can name."""
    v = dict(BASELINE_TYPES)
    for m in case.get("manifests") or []:
        if not isinstance(m, dict) or not isinstance(m.get("vocabulary"), str):
            continue
        for k in TYPE_MAPS:
            for key in (m.get(k) or {}):
                if isinstance(key, str):
                    v.setdefault(key.split("@")[0], m["vocabulary"])
    return v


def _qualify_text(text, v):
    def sub(mt):
        name = mt.group(1)
        if name in CORE_CAPS:
            return mt.group(0)
        return v.get(name, "x") + "." + mt.group(0)
    return _TOKEN.sub(sub, text)


def _qualify(x, v, key=None, in_manifest=False):
    """Qualifies every type name in x (design note vocabulary-split 2.1)."""
    if isinstance(x, dict):
        is_manifest = "halyardManifest" in x
        out = {}
        for k, val in x.items():
            if is_manifest and k in TYPE_MAPS and isinstance(val, dict):
                out[k] = {tk: _qualify(tv, v, None, True) for tk, tv in val.items()}
            else:
                out[k] = _qualify(val, v, k, in_manifest or is_manifest)
        return out
    if isinstance(x, list):
        return [_qualify(i, v, key, in_manifest) for i in x]
    if isinstance(x, str):
        return _qualify_text(x, v)
    return x


def qualify_doc(doc):
    if not isinstance(doc, dict) or "cases" not in doc:
        return doc
    out = dict(doc)
    out["cases"] = [_qualify(c, _vocabs(c)) if not c.get("raw_names") else
                    {k: val for k, val in c.items() if k != "raw_names"} for c in doc["cases"]]
    return out
RAW_DEFAULTS = {"currency": "", "kind": "", "raw": ""}


def fd(**kw):
    """A decoded halyard.field: every member, defaults included."""
    return {**RAW_DEFAULTS, "field": "", "value": "", **kw}


def write(name, doc):
    doc = qualify_doc(doc)
    os.makedirs(OUT, exist_ok=True)
    with open(os.path.join(OUT, name + ".json"), "w") as f:
        json.dump(doc, f, indent=2, ensure_ascii=False)
        f.write("\n")


def tree_vectors():
    mixed = page("/mixed", [card("A", "A"), card("B", "B"), card("C", "C"), card("D", "D")],
                 [{"id": "s", "kind": "section@1", "start": "B", "end": "C"}])
    ties = page("/ties", [card("A", "A")], [
        lane("e2", "E2", at="A"), lane("e1", "E1", at="A"), lane("e3", "E3")])
    write("tree", {"name": "tree", "description": "Resolving blocks and markup into a tree (spec 4.3).", "cases": [
        {"name": "board", "op": "tree", "page": board(),
         "expect": [M("lane:todo", "A", "B"), M("lane:doing", "C"), M("lane:done")]},
        {"name": "swimlanes with empty lanes", "op": "tree", "page": swim(),
         "expect": [M("group:high", M("lane:high:todo", "A"), M("lane:high:doing"), M("lane:high:done", "B")),
                    M("group:low", M("lane:low:todo"), M("lane:low:doing", "C", "D"), M("lane:low:done"))]},
        {"name": "uncovered blocks around markup", "op": "tree", "page": mixed,
         "expect": ["A", M("s", "B", "C"), "D"]},
        {"name": "empty markup at the same block keeps markup order", "op": "tree", "page": ties,
         "expect": [M("e2"), M("e1"), "A", M("e3")]},
        {"name": "no blocks", "op": "tree", "page": page("/e", [], [lane("x", "X")]), "expect": [M("x")]},
    ]})


def invalid(name, code, blocks, markup, actions=None):
    p = page("/bad", blocks, markup)
    if actions:
        p["actions"] = actions
    return {"name": name, "op": "validate", "page": p, "expect": code}


def validate_vectors():
    A, B, C = card("A", "A"), card("B", "B"), card("C", "C")
    write("validate", {"name": "validate", "description": "Invalid pages (spec 12).", "cases": [
        {"name": "valid board", "op": "validate", "page": board(), "expect": None},
        invalid("duplicate block", "duplicate_id", [A, copy.deepcopy(A)], []),
        invalid("markup reuses block id", "duplicate_id", [A], [lane("A", "x", "A")]),
        invalid("duplicate action", "duplicate_id", [A], [], [
            {"id": "x", "kind": "submit", "label": "x", "scope": {"level": "page"}}, {"id": "x", "kind": "submit", "label": "y", "scope": {"level": "page"}}]),
        invalid("unknown start", "unknown_block", [A], [lane("l", "L", "Z")]),
        invalid("unknown at", "unknown_block", [A], [lane("l", "L", at="Z")]),
        invalid("unknown parent", "unknown_parent", [A], [lane("l", "L", "A", parent="nope")]),
        invalid("parent cycle", "parent_cycle", [A], [lane("x", "X", parent="y"), lane("y", "Y", parent="x")]),
        invalid("half range", "half_range", [A], [{"id": "l", "kind": "section@1", "start": "A"}]),
        invalid("reversed range", "reversed_range", [A, B], [lane("l", "L", "B", "A")]),
        invalid("child outside parent", "outside_parent", [A, B], [lane("p", "P", "A"), lane("c", "C", "B", parent="p")]),
        invalid("at outside parent", "outside_parent", [A, B], [lane("p", "P", "A"), lane("c", "C", at="B", parent="p")]),
        invalid("overlapping siblings", "overlap", [A, B, C], [lane("x", "X", "A", "B"), lane("y", "Y", "B", "C")]),
        invalid("at on range", "at_on_range", [A, B], [dict(lane("l", "L", "A"), at="B")]),
    ]})


def outline_vectors():
    b = board()
    b["links"] = [{"id": "d1", "kind": "related@1", "from": "A", "to": "C"},
                  {"id": "d2", "kind": "related@1", "label": "blocks", "from": "C", "to": "A"},
                  {"id": "d3", "kind": "depends@2", "from": "B", "to": "C"},
                  {"id": "d4", "kind": "related@1", "from": "A", "to": "Z"}]
    b["warnings"] = [{"code": "invalid", "detail": "Check this"}]
    future = board()
    future["halyard"] = "2.7"
    future["lens"] = "hologram@1"
    future["blocks"][0]["future"] = {"x": 1}
    future["blocks"][0]["props"]["glow"] = True
    future["somethingNew"] = [1, 2]
    future["markup"][2]["glow"] = True
    decorated = board()
    decorated["blocks"][0]["decor"] = [{"name": "glow@1", "props": {"tone": "warning"}}, {"name": "sparkle@9"}]
    decorated["markup"][1]["decor"] = [{"name": "edge@1", "props": {"width": 2}}]
    untitled = page("/u", [{"id": "X", "type": "entry@1"}, {"id": "Y", "type": "entry@1", "label": ""}],
                    [{"id": "m", "kind": "section@1", "start": "X", "end": "Y"}])
    tolerant = page("/t", [{"id": "T", "type": "entry@1", "label": "Tolerant", "props": {
        "text": 42,
        "fields": [{"label": "Good", "value": "yes"}, {"value": "no label"}, "junk",
                   {"label": "Bad value", "value": 7}, {"label": "Empty", "value": ""}]}}], [])
    unsupported = page("/x", [
        card("A", "Alpha"),
        {"id": "B", "type": "card@2", "label": "Beta", "props": {"tone": "warning"}},
        {"id": "C", "type": "card"},
        {"id": "D", "type": "Not A Type", "label": "Delta"},
        {"id": "E", "type": "entry@2", "label": "Epsilon"},
    ], [
        {"id": "lane:a", "kind": "lane@1", "label": "Lane", "start": "A", "end": "B"},
        {"id": "sec", "kind": "section@1", "start": "C", "end": "E"},
    ])
    board_outline = ("# Todo\n  - Alpha\n    Priority: high\n  - Beta\n# Doing\n  - Gamma\n    > Some text\n# Done\n")
    write("outline", {"name": "outline", "description": "Canonical outline over the baseline (spec 13) and tolerance (spec 14, 19).", "cases": [
        {"name": "board", "op": "outline", "page": board(), "expect": board_outline},
        {"name": "typed values print value only", "op": "outline", "page": page("/t", [
            {"id": "T", "type": "entry@1", "label": "Typed", "props": {"fields": [
                {"label": "Cost", "value": "€ 12.50", "kind": "money", "raw": "12.50", "currency": "EUR"},
                {"label": "Due", "value": "3 Dec", "kind": "date", "raw": "2026-12-03"},
                {"label": "Bad", "value": "soon", "kind": "date", "raw": "tomorrow"},
                {"label": "Raw only", "kind": "number", "raw": "7"}]}}], []),
         "expect": "- Typed\n  Cost: € 12.50\n  Due: 3 Dec\n  Bad: soon\n"},
        {"name": "links and warnings", "op": "outline", "page": b,
         "expect": board_outline + "link related: Alpha -> Gamma\nlink blocks: Gamma -> Alpha\n"
                   "link ! depends@2: Beta -> Gamma\nwarning invalid: Check this\n"},
        {"name": "swimlanes", "op": "outline", "page": swim(), "expect": (
            "# High\n  # Todo\n    - Alpha\n  # Doing\n  # Done\n    - Beta\n"
            "# Low\n  # Todo\n  # Doing\n    - Gamma\n    - Delta\n  # Done\n")},
        {"name": "unknown members, lens and minor version", "op": "outline", "page": future, "expect": board_outline},
        {"name": "decorations are ignored", "op": "outline", "page": decorated, "expect": board_outline},
        {"name": "no labels fall back to ids", "op": "outline", "page": untitled, "expect": "# m\n  - X\n  - Y\n"},
        {"name": "tolerant decode of entry props", "op": "outline", "page": tolerant,
         "expect": "- Tolerant\n  Good: yes\n"},
        {"name": "a form with inputs", "op": "outline", "page": form_page("/f", [card("A", "Alpha")], [("f:new", [
            inp("f:new", "title", label="Title", value="Fix it"),
            inp("f:new", "tags", "multichoice", "Tags", values=["a", "", "b"]),
            inp("f:new", "on", "boolean", "Urgent", value="true"),
            inp("f:new", "off", "boolean", "Later", value="no"),
            inp("f:new", "note", "longtext", "Note"),
        ], "New task")], []), "expect": (
            "- Alpha\n# New task\n  - Title: Fix it\n  - Tags: a, b\n  - Urgent: true\n  - Later\n  - Note\n")},
        {"name": "an input without a name is unsupported", "op": "outline", "page": page("/f", [
            {"id": "I", "type": "halyard.input@1", "label": "Nameless", "props": {"value": "x"}}], []),
         "expect": "- ! halyard.input@1: Nameless\n"},
        {"name": "unsupported types", "op": "outline", "page": unsupported, "expect": (
            "# ! lane@1: Lane\n  - Alpha\n  - ! card@2: Beta\n"
            "# sec\n  - ! card: C\n  - ! Not A Type: Delta\n  - ! entry@2: Epsilon\n")},
    ]})


def actions_vectors():
    p = board()
    p["actions"] = ACTIONS
    p["classes"] = CLASSES
    q = lambda op, expect, **kw: dict({"op": op, "page": p, "expect": expect}, **kw)
    future = copy.deepcopy(p)
    future["actions"].append({"id": "hover", "kind": "submit", "label": "Hover", "scope": {"level": "hover"}})
    future["actions"].append({"id": "pinch", "kind": "submit", "label": "Pinch", "scope": {"level": "gesture", "gesture": "pinch"}})
    write("actions", {"name": "actions", "description": "Which actions apply where (spec 6.2 to 6.4).", "cases": [
        dict(q("page_actions", ["new"]), name="page: unfillable subject hides the action"),
        dict(q("markup_actions", ["add-here"], id="lane:todo"), name="markup selector"),
        dict(q("markup_actions", ["add-here", "clear"], id="lane:done"), name="markup id target"),
        dict(q("block_actions", ["open", "start", "move"], id="A"), name="class lists start; drop twin"),
        dict(q("block_actions", ["open", "move"], id="B"), name="class without actions; drop anywhere"),
        dict(q("block_actions", ["open", "start", "move", "doing-only"], id="C"), name="parent selector on blocks"),
        dict(q("field_actions", ["prio"], id="A", field="priority"), name="field listed in edit"),
        dict(q("field_actions", [], id="B", field="priority"), name="field not listed: fail closed"),
        dict(q("drop_targets", ["lane:doing", "lane:done"], id="A", action="move"), name="class drop list"),
        dict(q("drop_targets", ["lane:todo", "lane:doing", "lane:done"], id="B", action="move"), name="drop star"),
        {"name": "unknown level and gesture are skipped", "op": "block_actions", "page": future, "id": "A",
         "expect": ["open", "start", "move"]},
        {"name": "unknown level at page level", "op": "page_actions", "page": future, "expect": ["new"]},
        dict(q("preconditions", {"status": "s1"}, id="A", action="move"), name="preconditions from touches"),
        dict(q("preconditions", {}, id="B", action="move"), name="no tokens, no preconditions"),
    ] + kind_vectors()})


DEVICE = {
    "halyardManifest": 1,
    "vocabulary": "device",
    "doc": "Client-local actions for the vectors.",
    "actions": {
        "permission@1": {"doc": "Asks the OS for a permission. Nothing leaves the client.", "props": {
            "permission": {"type": "enum", "values": ["notifications", "camera"], "role": "core", "doc": "Which permission."},
        }},
        "settings@1": {"doc": "Opens the device settings for this app. Nothing leaves the client."},
    },
}


def kind_vectors():
    """Action kinds (spec 6.1). The client runs the vocabulary kinds in its
    caps whose manifest it has."""
    a = card("A", "Alpha", "c1", v={"status": "s1"})
    n = card("N", "None")
    p = page("/k", [a, n], [lane("lane:x", "X", "A", "N")], subject="S1")
    p["classes"] = {"c1": {"drop": ["*"], "actions": ["drag-local"]}}
    act = lambda id, kind=None, level="page", **kw: dict(
        {"id": id}, **({"kind": kind} if kind is not None else {}), label=id, scope=dict({"level": level}, **kw.pop("scope", {})), **kw)
    p["actions"] = [
        act("go", "open", to="/go"),
        act("teleport", "teleport"),
        act("bare-word", "permission", props={"permission": "camera"}),
        act("no-kind", to="/nowhere"),
        act("bad-kind", "Not A Kind", to="/bad"),
        act("legacy", submit=True),
        act("notify", "permission@1", props={"permission": "notifications"}),
        act("settings", "settings@1"),
        act("broken", "permission@1", props={"permission": "location"}),
        act("missing", "permission@1"),
        act("other-vocab", "share@1"),
        act("open-no-to", "open"),
        act("submit-to", "submit", submit=True, to="/x/{id}"),
        act("open-until", "open", to="/o", until="/u/{target}"),
        act("open-legacy", "open", submit=True, to="/item/{id}", level="block"),
        act("block-local", "settings@1", level="block"),
        act("block-submit", "submit", submit=True, level="block", touches=["status"]),
        act("block-open", "open", to="/o/{id}", level="block", touches=["status"], optimistic="set"),
        act("field-open", "open", level="field", to="/f/{id}", scope={"field": "due"}),
        act("field-local", "settings@1", level="field", scope={"field": "due"}),
        act("drop-local", "settings@1", level="gesture", scope={"gesture": "drop"}),
        act("drop-open", "open", level="gesture", to="/m/{id}/{target}", scope={"gesture": "drop"}),
        act("drag-local", "settings@1", level="gesture", scope={"gesture": "drag"}),
        act("drop-dismiss", "dismiss", level="gesture", scope={"gesture": "drop"}),
    ]
    caps = "permission@1,settings@1"
    c = lambda name, op, expect, caps=caps, manifests=True, **kw: dict(
        {"name": name, "op": op, "page": p, "caps": caps}, **({"manifests": [DEVICE]} if manifests else {}), **kw, expect=expect)
    return [
        c("kinds: page actions by kind", "page_actions", ["go", "notify", "settings", "submit-to", "open-until"]),
        c("kinds: vocabulary kinds not in caps are not offered", "page_actions", ["go", "submit-to", "open-until"], caps=""),
        c("kinds: vocabulary kinds without their manifest are not offered", "page_actions", ["go", "submit-to", "open-until"], manifests=False),
        c("kinds: block actions; gestures only of kind open or submit", "block_actions",
          ["open-legacy", "block-local", "block-open", "drop-open"], id="A"),
        c("kinds: a drop of kind open needs a class", "block_actions", ["open-legacy", "block-local", "block-open"], id="N"),
        c("kinds: preconditions of a submit", "preconditions", {"status": "s1"}, id="A", action="block-submit"),
        c("kinds: touches on another kind are ignored", "preconditions", {}, id="A", action="block-open"),
        c("kinds: drop targets of an open drop", "drop_targets", ["lane:x"], id="A", action="drop-open"),
        c("kinds: no drop targets without a class", "drop_targets", [], id="N", action="drop-open"),
        c("kinds: no drop targets for a vocabulary kind", "drop_targets", [], id="A", action="drop-local"),
        c("kinds: field actions of every kind need the field in edit", "field_actions",
          [], id="N", field="due"),
    ]


def fill_vectors():
    a = card("A", "Alpha")
    a["props"] = {"code": "Alpha beta"}
    done = lane("lane:done", "Done", "A")
    done["props"] = {"code": "Done"}
    p = page("/item/TKT 1", [a], [done], subject="TKT 1/ü")
    p["actions"] = [
        {"id": "open", "kind": "open", "label": "o", "scope": {"level": "block"}, "to": "/item/{id}"},
        {"id": "subj", "kind": "open", "label": "s", "scope": {"level": "page"}, "to": "/item/{subject}"},
        {"id": "tgt", "kind": "open", "label": "t", "scope": {"level": "gesture", "gesture": "drop"}, "to": "/move/{id}/{target}"},
        {"id": "prop", "kind": "open", "label": "p", "scope": {"level": "block"}, "to": "/by/{props.code}"},
        {"id": "unknown", "kind": "open", "label": "u", "scope": {"level": "block"}, "to": "/u/{nope}"},
        {"id": "back", "kind": "dismiss", "label": "b", "scope": {"level": "page"}, "until": "/item/{subject}"},
        {"id": "lost", "kind": "dismiss", "label": "l", "scope": {"level": "page"}, "until": "/x/{target}"},
        {"id": "up", "kind": "dismiss", "label": "u", "scope": {"level": "block"}, "until": "/by/{props.code}"},
    ]
    c = lambda name, action, expect, subject="", target="": {
        "name": name, "op": "fill", "page": p, "action": action, "subject": subject, "target": target, "expect": expect}
    write("fill", {"name": "fill", "description": "Placeholders (spec 6.6).", "cases": [
        c("id", "open", "/item/A", "A"),
        c("missing id hides", "open", None),
        c("subject is escaped", "subj", "/item/TKT%201%2F%C3%BC"),
        c("target", "tgt", "/move/A/lane%3Adone", "A", "lane:done"),
        c("missing target hides", "tgt", None, "A"),
        c("subject prop", "prop", "/by/Alpha%20beta", "A"),
        c("markup prop", "prop", "/by/Done", "lane:done"),
        c("unknown placeholder hides", "unknown", None, "A"),
        c("dot segment hides", "open", None, ".."),
        c("dots inside a value are kept", "open", "/item/a..b", "a..b"),
        dict(c("until takes placeholders", "up", "/by/Alpha%20beta", "A"), op="fill_until"),
        dict(c("until without a value hides", "up", None, "B"), op="fill_until"),
        {"name": "an unfillable until hides the action", "op": "page_actions", "page": p,
         "expect": ["subj", "back"]},
    ]})


def frame_vectors():
    edit_frames, edit_diffs = edit_vectors()
    p = board()
    p["classes"] = copy.deepcopy(CLASSES)

    def after(fn):
        x = copy.deepcopy(p)
        fn(x)
        x["position"] = "p2"
        return x

    alpha2 = copy.deepcopy(p["blocks"][0])
    alpha2["label"] = "Alpha 2"
    todo2 = copy.deepcopy(p["markup"][0])
    todo2["props"] = {"count": 7}
    moved = copy.deepcopy(p["markup"][0])
    moved["end"] = "A"
    todo_decor = copy.deepcopy(p["markup"][0])
    todo_decor["decor"] = [{"name": "glow@1", "props": {"tone": "warning"}}]
    alpha_decor = copy.deepcopy(p["blocks"][0])
    alpha_decor["decor"] = [{"name": "glow@1"}]
    new_page = page("/board", [card("Z", "Zed")], [], position="p9")
    hinted = form_page("/board", [card("Z", "Zed")], [("f:order", [
        inp("f:order", "qty", "number", "Quantity", min="0", max="99", step="0.5"),
        inp("f:order", "code", "text", "Code", minLength=3, maxLength=8, pattern="[A-Z]{3}[0-9]*", help="Three letters."),
    ], "Order")], [{"id": "order", "kind": "submit", "label": "Order", "form": "f:order", "scope": {"level": "markup", "target": "f:order"}, "submit": True}])
    hinted["position"] = "p9"
    f = lambda name, frame, expect: {"name": name, "op": "apply_frame", "page": p, "frame": frame, "expect": expect}
    write("frame", {"name": "frame", "description": "Applying frames (spec 9).", "cases": [
        f("patch a block", {"position": "p2", "base": "p1", "patch": {"blocks": [alpha2]}},
          after(lambda x: x["blocks"].__setitem__(0, alpha2))),
        f("patch markup props", {"position": "p2", "base": "p1", "patch": {"markup": [todo2]}},
          after(lambda x: x["markup"].__setitem__(0, todo2))),
        f("patch markup decorations", {"position": "p2", "base": "p1", "patch": {"markup": [todo_decor]}},
          after(lambda x: x["markup"].__setitem__(0, todo_decor))),
        f("patch adds a class", {"position": "p2", "base": "p1", "patch": {"classes": {"c3": {"edit": ["x"]}}}},
          after(lambda x: x["classes"].__setitem__("c3", {"edit": ["x"]}))),
        f("unknown block reloads", {"position": "p2", "base": "p1", "patch": {"blocks": [card("Z", "Zed")]}}, "reload"),
        f("structural markup change reloads", {"position": "p2", "base": "p1", "patch": {"markup": [moved]}}, "reload"),
        f("reload frame", {"position": "p2", "reload": True}, "reload"),
        f("gone frame", {"position": "p2", "gone": {"code": "forbidden", "detail": "No access."}}, "gone"),
        f("patch on another base reloads", {"position": "p2", "base": "p0", "patch": {"blocks": [alpha2]}}, "reload"),
        f("page frame replaces", {"position": "p9", "page": new_page}, new_page),
        f("page frame keeps form hints", {"position": "p9", "page": hinted}, hinted),
    ] + edit_frames})

    d = lambda name, new, expect: {"name": name, "op": "diff", "page": p, "new": new, "expect": expect}
    write("diff", {"name": "diff", "description": "The diff rule (spec 9).", "cases": [
        d("block props change is a patch", after(lambda x: x["blocks"].__setitem__(0, alpha2)),
          {"kind": "patch", "blocks": ["A"], "markup": [], "classes": []}),
        d("count change is a patch", after(lambda x: x["markup"].__setitem__(0, todo2)),
          {"kind": "patch", "blocks": [], "markup": ["lane:todo"], "classes": []}),
        d("markup decoration change is a patch", after(lambda x: x["markup"].__setitem__(0, todo_decor)),
          {"kind": "patch", "blocks": [], "markup": ["lane:todo"], "classes": []}),
        d("block decoration change is a patch", after(lambda x: x["blocks"].__setitem__(0, alpha_decor)),
          {"kind": "patch", "blocks": ["A"], "markup": [], "classes": []}),
        d("new class is a patch", after(lambda x: x["classes"].__setitem__("c3", {})),
          {"kind": "patch", "blocks": [], "markup": [], "classes": ["c3"]}),
        d("reorder is a page", after(lambda x: x["blocks"].reverse()), {"kind": "page"}),
        d("range change is a page", after(lambda x: x["markup"].__setitem__(0, moved)), {"kind": "page"}),
        d("title change is a page", after(lambda x: x.__setitem__("title", "Other")), {"kind": "page"}),
        d("removed class is a page", after(lambda x: x["classes"].pop("c2")), {"kind": "page"}),
    ] + edit_diffs})


def moved(base, blocks, markup):
    x = copy.deepcopy(base)
    by = {bl["id"]: bl for bl in x["blocks"]}
    x["blocks"] = [by[i] for i in blocks]
    mm = {m["id"]: m for m in x["markup"]}
    out = []
    for id, rng in markup:
        m = mm[id]
        for k in ("start", "end", "at"):
            m.pop(k, None)
        if isinstance(rng, tuple):
            m["start"], m["end"] = rng
        elif rng:
            m["at"] = rng
        out.append(m)
    x["markup"] = out
    return x


def reshape(base, blocks, markup, position=None):
    """Returns base with blocks (ids or new blocks) and markup given as
    (id or new entry, parent, range) in order. A range is a (start, end)
    tuple, an at id, or None."""
    x = copy.deepcopy(base)
    by = {bl["id"]: bl for bl in x["blocks"]}
    x["blocks"] = [copy.deepcopy(b) if isinstance(b, dict) else by[b] for b in blocks]
    mm = {m["id"]: m for m in x.get("markup", [])}
    out = []
    for ref, parent, rng in markup:
        m = copy.deepcopy(ref) if isinstance(ref, dict) else mm[ref]
        for k in ("parent", "start", "end", "at"):
            m.pop(k, None)
        if parent:
            m["parent"] = parent
        if isinstance(rng, tuple):
            m["start"], m["end"] = rng
        elif rng:
            m["at"] = rng
        out.append(m)
    if out:
        x["markup"] = out
    else:
        x.pop("markup", None)
    if position:
        x["position"] = position
    return x


def edit_vectors():
    p = board()
    p["classes"] = copy.deepcopy(CLASSES)
    s = swim()
    delta = card("D", "Delta", "c2")
    review = {"id": "lane:review", "kind": "section@1", "label": "Review"}
    beta2 = copy.deepcopy(p["blocks"][1])
    beta2["label"] = "Beta 2"
    done1 = lane("lane:done", "Done", "B")
    done1["props"] = {"count": 1}
    ed = lambda *ops, **kw: dict({"ops": list(ops)}, **kw)
    fr = lambda edit, base="p1": {"position": "p2", "base": base, "edit": edit}
    f = lambda name, edit, expect, page=p, base="p1": {
        "name": name, "op": "apply_frame", "page": page, "frame": fr(edit, base), "expect": expect}
    ins = lambda into=None, after=None, **node: dict({"op": "insert", **node},
                                                     **({"into": into} if into else {}), **({"after": after} if after else {}))
    mv = lambda id, into=None, after=None: dict({"op": "move", "id": id},
                                               **({"into": into} if into else {}), **({"after": after} if after else {}))
    rm = lambda id: {"op": "remove", "id": id}
    r = lambda *a, **kw: reshape(*a, position="p2", **kw)
    review_with_start = dict(review, start="A", end="A", parent="lane:todo")
    frames = [
        f("edit inserts a block after another", ed(ins("lane:todo", "B", block=delta)),
          r(p, ["A", "B", delta, "C"], [("lane:todo", None, ("A", "D")), ("lane:doing", None, ("C", "C")), ("lane:done", None, None)])),
        f("edit inserts a block into empty markup", ed(ins("lane:done", block=delta)),
          r(p, ["A", "B", "C", delta], [("lane:todo", None, ("A", "B")), ("lane:doing", None, ("C", "C")), ("lane:done", None, ("D", "D"))])),
        f("edit inserts markup; its structure is ignored", ed(ins(after="lane:doing", markup=review_with_start)),
          r(p, ["A", "B", "C"], [("lane:todo", None, ("A", "B")), ("lane:doing", None, ("C", "C")), (review, None, None), ("lane:done", None, None)])),
        f("edit removes a block", ed(rm("C")),
          r(p, ["A", "B"], [("lane:todo", None, ("A", "B")), ("lane:doing", None, None), ("lane:done", None, None)])),
        f("edit removes markup with its subtree", ed(rm("lane:todo")),
          r(p, ["C"], [("lane:doing", None, ("C", "C")), ("lane:done", None, None)])),
        f("edit moves a block into markup", ed(mv("B", "lane:done")),
          r(p, ["A", "C", "B"], [("lane:todo", None, ("A", "A")), ("lane:doing", None, ("C", "C")), ("lane:done", None, ("B", "B"))])),
        f("edit moves empty markup first; it gets at", ed(mv("lane:done")),
          r(p, ["A", "B", "C"], [("lane:done", None, "A"), ("lane:todo", None, ("A", "B")), ("lane:doing", None, ("C", "C"))])),
        f("edit moves a block after a sibling", ed(mv("A", "lane:todo", "B")),
          r(p, ["B", "A", "C"], [("lane:todo", None, ("B", "A")), ("lane:doing", None, ("C", "C")), ("lane:done", None, None)])),
        f("edit ops apply in order", ed(ins(markup=review), mv("C", "lane:review")),
          r(p, ["C", "A", "B"], [(review, None, ("C", "C")), ("lane:todo", None, ("A", "B")), ("lane:doing", None, None), ("lane:done", None, None)])),
        f("edit replaces blocks after the ops", ed(mv("B", "lane:done"), blocks=[beta2]),
          r(p, ["A", "C", beta2], [("lane:todo", None, ("A", "A")), ("lane:doing", None, ("C", "C")), ("lane:done", None, ("B", "B"))])),
        f("edit replaces markup with the flattened structure", ed(mv("B", "lane:done"), markup=[done1], classes={"c3": {}}),
          dict(r(p, ["A", "C", "B"], [("lane:todo", None, ("A", "A")), ("lane:doing", None, ("C", "C")), (done1, None, ("B", "B"))]),
               classes=dict(CLASSES, c3={}))),
        f("edit moves markup into another parent", ed(mv("lane:low:done", "group:high", "lane:high:done")),
          r(s, ["A", "B", "C", "D"], [
              ("group:high", None, ("A", "B")), ("lane:high:todo", "group:high", ("A", "A")), ("lane:high:doing", "group:high", "B"),
              ("lane:high:done", "group:high", ("B", "B")), ("lane:low:done", "group:high", None),
              ("group:low", None, ("C", "D")), ("lane:low:todo", "group:low", "C"), ("lane:low:doing", "group:low", ("C", "D"))]),
          page=s),
        f("edit markup with another structure reloads", ed(mv("B", "lane:done"), markup=[lane("lane:done", "Done")]), "reload"),
        f("edit with an unknown op reloads", ed({"op": "split", "id": "A"}), "reload"),
        f("edit inserting an id on the page reloads", ed(ins("lane:done", block=card("C", "Again"))), "reload"),
        f("edit inserting both a block and markup reloads", ed(ins("lane:done", block=delta, markup=review)), "reload"),
        f("edit inserting into unknown markup reloads", ed(ins("lane:nope", block=delta)), "reload"),
        f("edit removing an unknown id reloads", ed(rm("Z")), "reload"),
        f("edit moving into a block reloads", ed(mv("B", "A")), "reload"),
        f("edit with after outside into reloads", ed(mv("B", "lane:done", "A")), "reload"),
        f("edit moving after itself reloads", ed(mv("A", "lane:todo", "A")), "reload"),
        f("edit moving markup into its own subtree reloads", ed(mv("group:high", "lane:high:todo")), "reload", page=s),
        f("edit replacing a removed block reloads", ed(rm("B"), blocks=[beta2]), "reload"),
        f("edit on another base reloads", ed(mv("B", "lane:done")), "reload", base="p0"),
        f("edit that does not decode reloads", {"ops": "x"}, "reload"),
    ]

    d = lambda name, new, expect, edit=True: dict(
        {"name": name, "op": "diff", "page": p if new.get("path") == p["path"] else s, "new": new, "expect": expect},
        **({"edit": True} if edit else {}))
    E = lambda *ops, blocks=(), markup=(): {"kind": "edit", "ops": list(ops), "blocks": list(blocks), "markup": list(markup), "classes": []}
    n = lambda *a: reshape(*a, position="p2")
    moved_b = n(p, ["A", "C", "B"], [("lane:todo", None, ("A", "A")), ("lane:doing", None, ("C", "C")), ("lane:done", None, ("B", "B"))])
    alpha_low = copy.deepcopy(p["blocks"][0])
    alpha_low["props"]["fields"][0]["value"] = "low"
    titled = copy.deepcopy(moved_b)
    titled["title"] = "Other"
    unflat = copy.deepcopy(moved_b)
    unflat["markup"].reverse()
    kind_change = n(p, ["A", "B"], [("lane:todo", None, ("A", "B")), ("lane:doing", None, None), ("lane:done", None, None),
                                     (lane("C", "Gamma lane"), None, None)])
    diffs = [
        d("edit moves a block", moved_b, E(mv("B", "lane:done"))),
        d("edit moves the top block and replaces it",
          n(p, ["B", "C", alpha_low], [("lane:todo", None, ("B", "B")), ("lane:doing", None, ("C", "C")), ("lane:done", None, ("A", "A"))]),
          E(mv("A", "lane:done"), blocks=["A"])),
        d("edit inserts a block", n(p, ["A", "B", delta, "C"], [("lane:todo", None, ("A", "D")), ("lane:doing", None, ("C", "C")), ("lane:done", None, None)]),
          E(ins("lane:todo", "B", block=delta))),
        d("edit removes a block", n(p, ["B", "C"], [("lane:todo", None, ("B", "B")), ("lane:doing", None, ("C", "C")), ("lane:done", None, None)]),
          E(rm("A"))),
        d("edit inserts markup", n(p, ["A", "B", "C"], [("lane:todo", None, ("A", "B")), ("lane:doing", None, ("C", "C")), (review, None, None), ("lane:done", None, None)]),
          E(ins(after="lane:doing", markup=review))),
        d("edit removes markup with its blocks", n(p, ["C"], [("lane:doing", None, ("C", "C")), ("lane:done", None, None)]),
          E(rm("lane:todo"))),
        d("edit moves markup into another parent",
          n(s, ["A", "B", "C", "D"], [
              ("group:high", None, ("A", "B")), ("lane:high:todo", "group:high", ("A", "A")), ("lane:high:doing", "group:high", "B"),
              ("lane:high:done", "group:high", ("B", "B")), ("lane:low:done", "group:high", None),
              ("group:low", None, ("C", "D")), ("lane:low:todo", "group:low", "C"), ("lane:low:doing", "group:low", ("C", "D"))]),
          E(mv("lane:low:done", "group:high", "lane:high:done"))),
        d("edit unwraps a group",
          n(s, ["A", "B", "C", "D"], [
              ("group:high", None, ("A", "B")), ("lane:high:todo", "group:high", ("A", "A")), ("lane:high:doing", "group:high", "B"),
              ("lane:high:done", "group:high", ("B", "B")), ("lane:low:todo", None, "C"), ("lane:low:doing", None, ("C", "D")),
              ("lane:low:done", None, None)]),
          E(mv("lane:low:todo", after="group:high"), mv("lane:low:doing", after="lane:low:todo"),
            mv("lane:low:done", after="lane:low:doing"), rm("group:low"))),
        d("unchanged structure is still a patch", reshape(p, ["A", "B", "C"], [("lane:todo", None, ("A", "B")), ("lane:doing", None, ("C", "C")), ("lane:done", None, None)], position="p2"),
          {"kind": "patch", "blocks": [], "markup": [], "classes": []}),
        d("move without edit@1 is a page", moved_b, {"kind": "page"}, edit=False),
        d("move with a title change is a page", titled, {"kind": "page"}),
        d("page not in flattened form is a page", unflat, {"kind": "page"}),
        d("id that changes kind is a page", kind_change, {"kind": "page"}),
        d("invalid new page is a page", dict(copy.deepcopy(p), blocks=list(reversed(p["blocks"])), position="p2"), {"kind": "page"}),
    ]
    return frames, diffs


def optimistic_vectors():
    b = board()
    s = swim()

    set_b = copy.deepcopy(b)
    set_b["blocks"][0]["props"]["fields"][0]["value"] = "low"
    typed_b = board()
    typed_b["blocks"][0]["props"]["fields"] = [
        {"field": "priority", "label": "Priority", "value": "€ 3", "kind": "money", "raw": "3", "currency": "EUR"},
        {"field": "due", "label": "Due", "value": "3 Dec", "kind": "date", "raw": "2026-12-03"}]
    typed_set = copy.deepcopy(typed_b)
    typed_set["blocks"][0]["props"]["fields"][0] = {"field": "priority", "label": "Priority", "value": "low"}
    write("optimistic", {"name": "optimistic", "description": "Optimistic changes (spec 6.7, 4.4).", "cases": [
        {"name": "move to an empty lane", "op": "move", "page": b, "id": "B", "target": "lane:done",
         "expect": moved(b, ["A", "C", "B"], [("lane:todo", ("A", "A")), ("lane:doing", ("C", "C")), ("lane:done", ("B", "B"))])},
        {"name": "emptied lane gets at", "op": "move", "page": b, "id": "C", "target": "lane:done",
         "expect": moved(b, ["A", "B", "C"], [("lane:todo", ("A", "B")), ("lane:doing", "C"), ("lane:done", ("C", "C"))])},
        {"name": "move across groups", "op": "move", "page": s, "id": "A", "target": "lane:low:done",
         "expect": moved(s, ["B", "C", "D", "A"], [
             ("group:high", ("B", "B")), ("lane:high:todo", "B"), ("lane:high:doing", "B"), ("lane:high:done", ("B", "B")),
             ("group:low", ("C", "A")), ("lane:low:todo", "C"), ("lane:low:doing", ("C", "D")), ("lane:low:done", ("A", "A"))])},
        {"name": "set a field", "op": "set", "page": b, "id": "A", "field": "priority", "value": "low", "expect": set_b},
        {"name": "flatten round trip", "op": "flatten", "page": s, "expect": s},
        {"name": "set removes the raw value", "op": "set", "page": typed_b, "id": "A", "field": "priority",
         "value": "low", "expect": typed_set},
    ]})


def op_page():
    p = board()
    p["blocks"][0]["props"]["fields"] = [
        {"field": "priority", "label": "Priority", "value": "high"},
        {"field": "effort", "label": "Effort", "value": "1"},
        {"field": "flag", "label": "Flag", "value": "false"},
    ]
    p["actions"] = [
        {"id": "move", "kind": "submit", "label": "Move", "scope": {"level": "gesture", "gesture": "drop", "target": {"kind": "section@1"}}, "submit": True, "optimistic": "move"},
        {"id": "prio", "kind": "submit", "label": "Priority", "scope": {"level": "field", "field": "priority"}, "submit": True, "optimistic": "set"},
        {"id": "edit", "kind": "submit", "label": "Edit", "scope": {"level": "block"}, "submit": True, "optimistic": "set"},
        {"id": "span", "kind": "submit", "label": "Span", "scope": {"level": "block"}, "submit": True, "optimistic": "span"},
        {"id": "plain", "kind": "submit", "label": "Plain", "scope": {"level": "block"}, "submit": True},
        {"id": "look", "kind": "open", "label": "Look", "scope": {"level": "block"}, "to": "/look", "optimistic": "set"},
    ]
    p["classes"] = {"c1": {"actions": ["edit", "span", "plain"], "edit": ["priority"], "drop": ["*"]}, "c2": {"drop": ["*"]}}
    return p


def with_fields(p, id, **vals):
    x = copy.deepcopy(p)
    for b in x["blocks"]:
        if b["id"] == id:
            for f in b["props"]["fields"]:
                if f["field"] in vals:
                    f["value"] = vals[f["field"]]
    return x


def pending_vectors():
    p = op_page()
    sub = lambda action, subject, **kw: dict({"path": "/board", "position": "p1", "action": action, "subject": subject}, **kw)
    o = lambda name, submit, expect: {"name": name, "op": "optimistic", "page": p, "submit": submit, "expect": expect}
    move_b = sub("move", "B", target="lane:done")
    move_a = sub("move", "A", target="lane:done")
    after_b = moved(p, ["A", "C", "B"], [("lane:todo", ("A", "A")), ("lane:doing", ("C", "C")), ("lane:done", ("B", "B"))])
    write("pending", {"name": "pending", "description": "Optimistic changes from submits and pending lists (spec 6.7, 7.3).", "cases": [
        o("move", move_b, after_b),
        o("field set", sub("prio", "A", field="priority", values={"value": "low"}), with_fields(p, "A", priority="low")),
        o("block set changes every named field", sub("edit", "A", values={"priority": "low", "effort": 3, "flag": True, "missing": "x"}),
          with_fields(p, "A", priority="low", effort="3", flag="true")),
        o("unknown kind is not optimistic", sub("span", "A", values={"start": "2026-12-01"}), None),
        o("no kind is not optimistic", sub("plain", "A"), None),
        o("optimistic on another action kind is ignored", sub("look", "A", values={"priority": "low"}), None),
        o("unknown target is not optimistic", sub("move", "A", target="lane:nope"), None),
        o("unknown action is not optimistic", sub("nope", "A"), None),
        {"name": "pending changes apply in order", "op": "display", "page": p, "pending": [move_b, move_a],
         "expect": moved(p, ["C", "B", "A"], [("lane:todo", "C"), ("lane:doing", ("C", "C")), ("lane:done", ("B", "A"))])},
        {"name": "a change that no longer applies is skipped", "op": "display", "page": p,
         "pending": [sub("edit", "Z", values={"priority": "x"}), move_b], "expect": after_b},
        {"name": "no pending changes", "op": "display", "page": p, "pending": [], "expect": p},
    ] + set_vectors()})


DEMO = {
    "halyardManifest": 1,
    "vocabulary": "demo",
    "doc": "A vocabulary for the vectors.",
    "structs": {
        "span": {"doc": "A time span.", "members": {
            "start": {"type": "string", "role": "core", "doc": "First day."},
            "end": {"type": "string", "default": "", "doc": "Last day."},
        }},
    },
    "blocks": {
        "card@1": {"doc": "A card.", "props": {
            "owner": {"type": "string", "role": "core", "doc": "Who owns it."},
            "facts": {"type": "list<halyard.field>", "default": [], "doc": "Fields."},
            "tone": {"type": "enum", "values": ["neutral", "warning"], "default": "neutral", "doc": "Tone."},
            "count": {"type": "integer", "default": -1, "doc": "A count."},
            "ratio": {"type": "number", "default": 0.5, "doc": "A ratio."},
            "done": {"type": "boolean", "default": False, "doc": "Done."},
            "span": {"type": "span", "doc": "When."},
            "spans": {"type": "list<span>", "default": [], "doc": "More spans."},
            "tags": {"type": "list<enum>", "values": ["a", "b"], "default": [], "doc": "Tags."},
        }},
    },
    "markup": {"lane@1": {"doc": "A lane.", "props": {"count": {"type": "integer", "default": -1}}}},
    "links": {"depends@1": {"doc": "Waits for."}},
    "lenses": {"board@1": {"doc": "A board.", "props": {"columns": {"type": "list<string>", "default": []}},
                           "blocks": ["card@1"], "markup": ["lane@1"]}},
    "decorations": {
        "glow@1": {"doc": "A glow around anything.", "props": {
            "tone": {"type": "enum", "values": ["neutral", "warning"], "default": "neutral", "doc": "Tone."}}},
        "edge@1": {"doc": "An edge on lanes and blocks.", "appliesTo": ["block", "lane@1"], "props": {
            "width": {"type": "integer", "role": "core", "doc": "Width."}}},
        "badge@1": {"doc": "An image beside a page title.", "appliesTo": ["page"], "props": {
            "path": {"type": "string", "role": "core", "doc": "Image path."}}},
    },
}

CARD_DEFAULTS = {"facts": [], "tone": "neutral", "count": -1, "ratio": 0.5, "done": False, "spans": [], "tags": []}


def decode_vectors():
    def d(name, props, expect, type="card@1", kind="block", manifests=True):
        c = {"name": name, "op": "decode", "kind": kind, "type": type, "props": props, "expect": expect}
        if manifests:
            c["manifests"] = [DEMO]
        return c

    def ok(value, problems=None, valid=True):
        return {"ok": valid, "value": value, "problems": problems or []}

    full = {"owner": "ann", "facts": [{"field": "p", "label": "P", "value": "1"}], "tone": "warning",
            "count": 3, "ratio": 2, "done": True, "span": {"start": "2026-01-01", "end": "2026-01-02"},
            "spans": [{"start": "2026-02-01", "end": ""}], "tags": ["b", "a"]}
    write("decode", {"name": "decode", "description": "Tolerant decoding of props against a manifest (manifest.md 4).", "cases": [
        d("every member good", full, ok(dict(full, facts=[fd(field="p", label="P", value="1")]))),
        d("defaults fill missing optional members", {"owner": "ann"}, ok(dict(CARD_DEFAULTS, owner="ann"))),
        d("missing core member", {}, ok(CARD_DEFAULTS, [{"path": "/owner", "code": "missing"}], False)),
        d("absent props", None, ok(CARD_DEFAULTS, [{"path": "/owner", "code": "missing"}], False)),
        d("ill-typed core member", {"owner": 7}, ok(CARD_DEFAULTS, [{"path": "/owner", "code": "type"}], False)),
        d("ill-typed optional members read as defaults",
          {"owner": "ann", "tone": "purple", "count": 1.5, "ratio": "x", "done": "yes", "span": "today", "facts": {}},
          ok(dict(CARD_DEFAULTS, owner="ann"), [
              {"path": "/count", "code": "type"}, {"path": "/done", "code": "type"}, {"path": "/facts", "code": "type"},
              {"path": "/ratio", "code": "type"}, {"path": "/span", "code": "type"}, {"path": "/tone", "code": "value"}])),
        d("integer range", {"owner": "ann", "count": 9007199254740992}, ok(dict(CARD_DEFAULTS, owner="ann", count=9007199254740992))),
        d("integer out of range", {"owner": "ann", "count": 1e16},
          ok(dict(CARD_DEFAULTS, owner="ann"), [{"path": "/count", "code": "type"}])),
        d("integer written with a zero fraction", {"owner": "ann", "count": 4.0}, ok(dict(CARD_DEFAULTS, owner="ann", count=4))),
        d("bad list elements are dropped",
          {"owner": "ann", "facts": [{"label": "A"}, {"value": "x"}, 3, {"label": "B", "value": 1}], "tags": ["a", "z", 1]},
          ok(dict(CARD_DEFAULTS, owner="ann", facts=[fd(label="A"), fd(label="B")], tags=["a"]), [
              {"path": "/facts/1/label", "code": "missing"}, {"path": "/facts/2", "code": "type"},
              {"path": "/facts/3/value", "code": "type"},
              {"path": "/tags/1", "code": "value"}, {"path": "/tags/2", "code": "type"}])),
        d("struct with a missing core member is absent",
          {"owner": "ann", "span": {"end": "x"}, "spans": [{"end": "y"}, {"start": "s"}]},
          ok(dict(CARD_DEFAULTS, owner="ann", spans=[{"start": "s", "end": ""}]), [
              {"path": "/span/start", "code": "missing"}, {"path": "/spans/0/start", "code": "missing"}])),
        d("unknown props are ignored", {"owner": "ann", "title": "Old", "extra": [1]}, ok(dict(CARD_DEFAULTS, owner="ann"))),
        d("a name without a vocabulary or version is no type", {"owner": "ann"}, None, type="card"),
        d("unknown type", {}, None, type="card@2"),
        d("wrong kind", {}, None, kind="markup"),
        d("markup kind", {"count": "x"}, ok({"count": -1}, [{"path": "/count", "code": "type"}]), type="lane@1", kind="markup"),
        d("lens props", {"columns": ["a", 2]}, ok({"columns": ["a"]}, [{"path": "/columns/1", "code": "type"}]),
          type="board@1", kind="lens"),
        d("baseline entry", {"text": "hi", "fields": [{"label": "L"}]},
          ok({"text": "hi", "fields": [fd(label="L")]}), type="entry@1", manifests=False),
        d("baseline typed field", {"fields": [{"label": "C", "value": "€ 1", "kind": "money", "raw": "1", "currency": "EUR"}]},
          ok({"text": "", "fields": [fd(label="C", value="€ 1", kind="money", raw="1", currency="EUR")]}),
          type="entry@1", manifests=False),
        d("baseline unknown field kind", {"fields": [{"label": "D", "value": "1h", "kind": "duration", "raw": "PT1H"}]},
          ok({"text": "", "fields": [fd(label="D", value="1h", raw="PT1H")]}, [{"path": "/fields/0/kind", "code": "value"}]),
          type="entry@1", manifests=False),
        d("baseline section", {"x": 1}, ok({}), type="section@1", kind="markup", manifests=False),
        d("baseline link", None, ok({}), type="related@1", kind="link", manifests=False),
        d("decoration", {"tone": "loud"}, ok({"tone": "neutral"}, [{"path": "/tone", "code": "value"}]),
          type="glow@1", kind="decoration"),
        d("decoration with the wrong kind", {}, None, type="glow@1", kind="block"),
        dict(d("action kind", {"permission": "camera"}, ok({"permission": "camera"}), type="permission@1", kind="action",
               manifests=False), manifests=[DEVICE]),
        dict(d("action kind with a bad core prop", {"permission": "location"},
               ok({}, [{"path": "/permission", "code": "value"}], False), type="permission@1", kind="action",
               manifests=False), manifests=[DEVICE]),
    ]})


def decor_vectors():
    def c(name, kind, type, decor, expect, caps="glow@1,edge@1", manifests=True):
        out = {"name": name, "op": "decor", "kind": kind, "type": type, "caps": caps, "decor": decor, "expect": expect}
        if manifests:
            out["manifests"] = [DEMO]
        return out

    glow = lambda tone="neutral": {"name": "glow@1", "props": {"tone": tone}}
    edge = lambda w: {"name": "edge@1", "props": {"width": w}}
    write("decor", {"name": "decor", "description": "Which decorations a client draws on an item (spec 20.3).", "cases": [
        c("defaults fill props", "block", "entry@1", [{"name": "glow@1"}], [glow()]),
        c("order is kept, outermost first", "block", "card@1", [{"name": "edge@1", "props": {"width": 2}}, {"name": "glow@1"}],
          [edge(2), glow()]),
        c("a bare name is no decoration", "block", "card@1", [{"name": "glow"}], []),
        c("absent decor", "block", "entry@1", None, []),
        c("outside caps is dropped", "block", "entry@1", [{"name": "glow@1"}, {"name": "edge@1", "props": {"width": 1}}],
          [edge(1)], caps="edge@1"),
        c("baseline caps draw none", "block", "entry@1", [{"name": "glow@1"}], [], caps=""),
        c("unknown is dropped", "block", "entry@1", [{"name": "sparkle@1"}, {"name": "glow@2"}, {"name": "Not A Name"}],
          [], caps="glow@1,sparkle@1,glow@2"),
        c("a type that is not a decoration is dropped", "block", "entry@1", [{"name": "card@1"}], [], caps="card@1"),
        c("applies to a listed type", "markup", "lane@1", [{"name": "edge@1", "props": {"width": 3}}], [edge(3)]),
        c("applies to a listed category", "block", "entry@1", [{"name": "edge@1", "props": {"width": 3}}], [edge(3)]),
        c("outside appliesTo is dropped", "markup", "section@1", [{"name": "edge@1", "props": {"width": 3}}, {"name": "glow@1"}],
          [glow()]),
        c("bad core prop is dropped", "block", "entry@1", [{"name": "edge@1", "props": {"width": "wide"}}, {"name": "edge@1"}], []),
        c("bad optional prop reads its default", "markup", "section@1", [{"name": "glow@1", "props": {"tone": 5, "x": 1}}], [glow()]),
        c("without the manifest a client draws none", "block", "entry@1", [{"name": "glow@1"}], [], manifests=False),
        c("a page decoration draws on a page", "page", "", [{"name": "badge@1", "props": {"path": "/logo.png"}}, {"name": "glow@1"}],
          [{"name": "badge@1", "props": {"path": "/logo.png"}}], caps="glow@1,badge@1"),
        c("a page decoration is dropped on a block", "block", "entry@1", [{"name": "badge@1", "props": {"path": "/logo.png"}}], [],
          caps="badge@1"),
    ]})


FB = {
    "halyardManifest": 1,
    "vocabulary": "fb",
    "doc": "A vocabulary for the fallback vectors.",
    "structs": {
        "owner": {"doc": "A person.", "members": {
            "name": {"type": "string", "role": "core", "doc": "Name."},
            "role": {"type": "string", "default": "Owner", "doc": "Role."},
        }},
    },
    "blocks": {
        "task@1": {"doc": "A task.", "props": {
            "status": {"type": "enum", "values": ["open", "blocked"], "default": "open", "doc": "Status."},
            "facts": {"type": "list<halyard.field>", "default": [], "doc": "Facts."},
            "slug": {"type": "string", "default": "", "doc": "Slug."},
        }},
        "task@2": {"doc": "A task.", "props": {
            "status": {"type": "enum", "values": ["open", "blocked", "late", "done"], "default": "open", "doc": "Status."},
            "owners": {"type": "list<owner>", "default": [], "doc": "Owners."},
            "due": {"type": "string", "default": "", "doc": "Due."},
            "points": {"type": "number", "default": 0, "doc": "Points."},
            "done": {"type": "boolean", "default": False, "doc": "Done."},
            "slug": {"type": "string", "default": "", "doc": "Slug."},
        }, "fallback": [
            {"to": "task@1", "props": {
                "status": {"from": "/props/status", "map": {"open": "open", "blocked": "blocked", "late": "blocked"}},
                "facts": {"each": "/props/owners", "to": {"object": {
                    "field": {"value": "owner"}, "label": {"from": "/role"}, "value": {"from": "/name"}}}},
                "slug": {"from": "/props/slug"},
            }},
            {"to": "entry@1", "props": {
                "text": {"template": "{/props/status} {{due}} {/props/due}: {/props/points} pts, done {/props/done}{/props/missing}{/props/owners}"},
                "fields": {"each": "/props/owners", "to": {"object": {"label": {"from": "/role"}, "value": {"from": "/name"}}}},
            }},
        ]},
        "task@3": {"doc": "A task.", "props": {
            "title": {"type": "string", "role": "core", "doc": "Title."},
        }, "fallback": [
            {"to": "task@2", "label": {"template": "{/label}: {/props/title}"}, "props": {"status": {"value": "late"}}},
        ]},
        "need@1": {"doc": "Needs an owner.", "props": {"owner": {"type": "string", "role": "core", "doc": "Owner."}}},
        "bad@1": {"doc": "Falls through.", "props": {
            "kind": {"type": "string", "default": "x", "doc": "Kind."},
        }, "fallback": [
            {"to": "need@1", "props": {"owner": {"from": "/props/missing"}}},
            {"to": "entry@1", "label": {"value": 5}},
            {"to": "task@1", "props": {"status": {"from": "/props/kind", "map": {"b": "blocked"}, "else": "open"}}},
        ]},
        "lonely@1": {"doc": "No fallback.", "props": {}},
    },
    "markup": {
        "col@2": {"doc": "A column.", "props": {
            "count": {"type": "integer", "default": 0, "doc": "Count."},
            "ratio": {"type": "number", "default": 0.5, "doc": "Ratio."},
        }, "fallback": [{"to": "section@1", "label": {"template": "{/label} ({/props/count}, {/props/ratio})"}}]},
    },
    "links": {"blocks@2": {"doc": "Blocks.", "props": {}, "fallback": [{"to": "related@1"}]}},
    "regions": {
        "pane@1": {"doc": "A pane.", "props": {"label": {"type": "string", "default": "", "doc": "Label."}}},
        "pane@2": {"doc": "A pane.", "props": {
            "title": {"type": "string", "role": "core", "doc": "Title."},
            "wide": {"type": "boolean", "default": False, "doc": "Wide."},
        }, "fallback": [{"to": "pane@1", "props": {"label": {"from": "/props/title"}}}]},
        "dock@1": {"doc": "No fallback.", "props": {}},
    },
    "decorations": {
        "hl@1": {"doc": "Highlight.", "appliesTo": ["task@2"], "props": {}},
        "glow@1": {"doc": "Glow.", "props": {}},
    },
}


def fallback_vectors():
    def c(name, caps, blocks, expect_blocks=None, markup=None, links=None, actions=None,
          expect_markup=None, expect_links=None, expect_actions=None, strict=False, error=False,
          regions=None, expect_regions=None):
        pg = page("/f", blocks, markup)
        if regions is not None:
            pg["regions"] = regions
        if links:
            pg["links"] = links
        if actions:
            pg["actions"] = actions
        out = {"name": name, "op": "fallback", "manifests": [FB], "caps": caps, "page": pg}
        if strict:
            out["strict"] = True
        if error:
            out["expect"] = "error"
            return out
        exp = copy.deepcopy(pg)
        exp["blocks"] = expect_blocks if expect_blocks is not None else exp["blocks"]
        if expect_markup is not None:
            exp["markup"] = expect_markup
        if expect_links is not None:
            exp["links"] = expect_links
        if expect_actions is not None:
            exp["actions"] = expect_actions
        if expect_regions is not None:
            exp["regions"] = expect_regions
        out["expect"] = exp
        return out

    t1 = {"id": "T1", "type": "task@2", "label": "Fix login", "class": "c1", "v": {"status": "s1"},
          "props": {"status": "late", "owners": [{"name": "Ann"}, {"name": "Bo", "role": "Reviewer"}, {"role": "x"}],
                    "slug": "fix-login", "due": "2026-12-24", "points": 2.0, "done": True},
          "decor": [{"name": "hl@1"}, {"name": "glow@1"}]}
    t1_v1 = {"id": "T1", "type": "task@1", "label": "Fix login", "class": "c1", "v": {"status": "s1"},
             "props": {"status": "blocked", "slug": "fix-login", "facts": [
                 fd(field="owner", label="Owner", value="Ann"),
                 fd(field="owner", label="Reviewer", value="Bo")]},
             "decor": [{"name": "glow@1"}]}
    t1_entry = {"id": "T1", "type": "entry@1", "label": "Fix login", "class": "c1", "v": {"status": "s1"},
                "props": {"text": "late {due} 2026-12-24: 2 pts, done true",
                          "fields": [fd(label="Owner", value="Ann"),
                                     fd(label="Reviewer", value="Bo")]},
                "decor": [{"name": "glow@1"}]}
    entry = {"id": "E1", "type": "entry@1", "label": "Plain"}
    num = lambda id, points, text: (
        {"id": id, "type": "task@2", "props": {"points": points}},
        {"id": id, "type": "entry@1", "props": {"text": text, "fields": []}})
    nums = [num("N1", 1e21, "open {due} : 1e+21 pts, done false"),
            num("N2", -0.0, "open {due} : 0 pts, done false"),
            num("N3", 1.5e-7, "open {due} : 1.5e-7 pts, done false"),
            num("N4", 0.1, "open {due} : 0.1 pts, done false"),
            num("N5", 123456789012, "open {due} : 123456789012 pts, done false"),
            num("N6", 1e-6, "open {due} : 0.000001 pts, done false")]
    ab = [{"id": "A", "type": "entry@1"}, {"id": "B", "type": "entry@1"}]
    def sel(id, target, kind=None, **kw):
        kind = kind or ("open" if "to" in kw else "submit")
        a = dict({"id": id, "kind": kind, "label": id, "scope": {"level": "block", "target": target}}, **kw)
        if kind == "submit":
            a["submit"] = True
        return a
    write("fallback", {"name": "fallback", "description": "Type fallback on a server (manifest.md 6).", "cases": [
        c("renderable types are kept", "task@2", [t1, entry]),
        c("one step to an older version", "task@1,glow@1", [t1, entry], [t1_v1, entry]),
        c("a map without else gives nothing, so the default", "task@1",
          [{"id": "T2", "type": "task@2", "props": {"status": "done"}}],
          [{"id": "T2", "type": "task@1", "props": {"status": "open", "facts": [], "slug": ""}}]),
        c("to the baseline with a template and each", "", [t1], [t1_entry]),
        c("numbers in templates", "", [n[0] for n in nums], [n[1] for n in nums]),
        c("two steps with a label template", "task@1", [{"id": "T3", "type": "task@3", "props": {"title": "Ship"}}],
          [{"id": "T3", "type": "task@1", "label": "T3: Ship", "props": {"status": "blocked", "facts": [], "slug": ""}}]),
        c("the first renderable target wins", "task@1,task@2", [{"id": "T3", "type": "task@3", "props": {"title": "Ship"}}],
          [{"id": "T3", "type": "task@2", "label": "T3: Ship", "props": {
              "status": "late", "owners": [], "due": "", "points": 0, "done": False, "slug": ""}}]),
        c("a failed entry falls to the next candidate", "need@1,task@1",
          [{"id": "B1", "type": "bad@1", "props": {"kind": "b"}}, {"id": "B2", "type": "bad@1"}],
          [{"id": "B1", "type": "task@1", "props": {"status": "blocked", "facts": [], "slug": ""}},
           {"id": "B2", "type": "task@1", "props": {"status": "open", "facts": [], "slug": ""}}]),
        c("source props that do not decode give the last resort", "task@1",
          [{"id": "T4", "type": "task@3", "label": "Broken", "props": {"title": 7}}],
          [{"id": "T4", "type": "entry@1", "label": "Broken"}]),
        c("no candidate succeeds: the last resort", "",
          [{"id": "B3", "type": "bad@1", "label": "Bad"}, {"id": "L1", "type": "lonely@1"}, {"id": "X1", "type": "mystery@4"}],
          [{"id": "B3", "type": "entry@1", "label": "Bad"}, {"id": "L1", "type": "entry@1"}, {"id": "X1", "type": "entry@1"}]),
        c("the last resort is an error under strict checking", "", [{"id": "L1", "type": "lonely@1"}], strict=True, error=True),
        c("markup and links", "", ab,
          markup=[{"id": "m1", "kind": "col@2", "label": "Doing", "start": "A", "end": "B", "props": {"count": 3, "ratio": 0.1}},
                  {"id": "m2", "kind": "col@2", "at": "B"}],
          links=[{"id": "l1", "kind": "blocks@2", "from": "A", "to": "B"},
                 {"id": "l2", "kind": "blocks@2", "label": "waits", "from": "B", "to": "A"}],
          expect_markup=[{"id": "m1", "kind": "section@1", "label": "Doing (3, 0.1)", "start": "A", "end": "B"},
                         {"id": "m2", "kind": "section@1", "label": "m2 (0, 0.5)", "at": "B"}],
          expect_links=[{"id": "l1", "kind": "related@1", "label": "blocks", "from": "A", "to": "B"},
                        {"id": "l2", "kind": "related@1", "label": "waits", "from": "B", "to": "A"}]),
        c("selectors follow the rewritten type", "task@1",
          [{"id": "T2", "type": "task@2"}], [{"id": "T2", "type": "task@1", "props": {"status": "open", "facts": [], "slug": ""}}],
          markup=[{"id": "m1", "kind": "col@2", "at": "T2"}],
          actions=[sel("a1", {"type": "task@2"}), sel("a2", {"kind": "col@2"}), sel("a3", {"class": "c1"}),
                   sel("a4", {"type": "task@1"})],
          expect_markup=[{"id": "m1", "kind": "section@1", "label": "m1 (0, 0.5)", "at": "T2"}],
          expect_actions=[sel("a1", {"type": "task@1"}), sel("a2", {"kind": "section@1"}), sel("a3", {"class": "c1"}),
                          sel("a4", {"type": "task@1", "unmatched": "fallback"})]),
        c("a selector that would widen never matches", "",
          [{"id": "T2", "type": "task@2"}, entry],
          [{"id": "T2", "type": "entry@1", "props": {"text": "open {due} : 0 pts, done false", "fields": []}}, entry],
          actions=[sel("a1", {"type": "task@2"}), sel("a2", {"type": "entry@1"}), sel("a3", {"type": "lonely@1"}),
                   sel("a4", {"parent": ""})],
          expect_actions=[sel("a1", {"type": "entry@1", "unmatched": "fallback"}),
                          sel("a2", {"type": "entry@1", "unmatched": "fallback"}),
                          sel("a3", {"type": "lonely@1"}), sel("a4", {"parent": ""})]),
        c("both selector members are checked", "",
          [{"id": "T2", "type": "task@2"}, entry],
          [{"id": "T2", "type": "entry@1", "props": {"text": "open {due} : 0 pts, done false", "fields": []}}, entry],
          markup=[{"id": "m1", "kind": "col@2", "at": "T2"}],
          actions=[sel("a1", {"type": "task@2", "kind": "col@2"})],
          expect_markup=[{"id": "m1", "kind": "section@1", "label": "m1 (0, 0.5)", "at": "T2"}],
          expect_actions=[sel("a1", {"type": "entry@1", "kind": "section@1", "unmatched": "fallback"})]),
        c("region types fall back, and a region with no route is removed", "pane@1",
          [entry], regions=[
              {"id": "a", "type": "pane@2", "path": "/a", "props": {"title": "Nav", "wide": True}},
              {"id": "b", "type": "pane@1"},
              {"id": "c", "type": "dock@1", "path": "/c"},
              {"id": "d", "type": "mystery@3"}],
          expect_regions=[{"id": "a", "type": "pane@1", "path": "/a", "props": {"label": "Nav"}},
                          {"id": "b", "type": "pane@1"}]),
        c("no renderable region type: none are left", "", [entry],
          regions=[{"id": "a", "type": "pane@2", "props": {"title": "Nav"}}], expect_regions=[]),
        c("a region with no route is not an error under strict checking", "", [entry],
          regions=[{"id": "c", "type": "dock@1"}], strict=True, expect_regions=[]),
        c("a region whose fallback fails is removed", "pane@1", [entry],
          regions=[{"id": "a", "type": "pane@2", "props": {"title": 7}}, {"id": "b", "type": "pane@1"}],
          expect_regions=[{"id": "b", "type": "pane@1"}]),
        c("a region whose fallback fails is an error under strict checking", "pane@1", [entry],
          regions=[{"id": "a", "type": "pane@2", "props": {"title": 7}}], strict=True, error=True),
        c("a widening selector is an error under strict checking", "",
          [{"id": "T2", "type": "task@2"}, entry], actions=[sel("a1", {"type": "task@2"})], strict=True, error=True),
        c("placeholders that read a changed prop are unmatched", "task@1",
          [{"id": "T2", "type": "task@2", "props": {"slug": "s", "due": "d"}}],
          [{"id": "T2", "type": "task@1", "props": {"status": "open", "facts": [], "slug": "s"}}],
          actions=[sel("a1", {"type": "task@2"}, to="/t/{props.slug}"),
                   sel("a2", {"type": "task@2"}, "dismiss", to="/t/{id}/{props.due}", until="/u/{props.due}"),
                   {"id": "a3", "kind": "open", "label": "a3", "scope": {"level": "page"}, "to": "/p/{props.due}"}],
          expect_actions=[sel("a1", {"type": "task@1"}, to="/t/{props.slug}"),
                          sel("a2", {"type": "task@1"}, "dismiss", to="/t/{id}/{unmatched}", until="/u/{unmatched}"),
                          {"id": "a3", "kind": "open", "label": "a3", "scope": {"level": "page"}, "to": "/p/{unmatched}"}]),
    ]})


def caps_hash(names):
    """The caps hash (design vocabulary-split 2.5): canonical names, sorted,
    without duplicates, joined by commas, SHA-256 cut to 128 bits, base64url
    without padding, after "h:"."""
    import base64
    text = ",".join(sorted(set(names)))
    digest = hashlib.sha256(text.encode("utf-8")).digest()[:16]
    return "h:" + base64.urlsafe_b64encode(digest).decode("ascii").rstrip("=")


def caps_vectors():
    c = lambda name, caps, expect: {"name": name, "op": "caps", "caps": caps, "expect": expect, "raw_names": True}
    f = lambda name, names, expect: {"name": name, "op": "format_caps", "names": names, "expect": expect, "raw_names": True}
    h = lambda name, names: {"name": name, "op": "caps_hash", "names": names, "expect": caps_hash(names), "raw_names": True}
    v = lambda name, caps, expect: {"name": name, "op": "caps_value", "caps": caps, "expect": expect, "raw_names": True}
    sn = lambda name, profiles, posted, expect: {"name": name, "op": "caps_snap", "profiles": profiles, "posted": posted,
                                                "expect": expect, "raw_names": True}
    many = ",".join("v.t%d@1" % i for i in range(257))
    big = "v." + "b" * 4092 + "@1"
    ui = ["ui.board@1", "ui.card@1", "ui.table@1"]
    write("caps", {"name": "caps", "description": "Parsing caps, caps hashes and profiles (spec 18.2).", "cases": [
        c("empty means baseline only", "", []),
        c("a list of names", "halyard.entry@1,ui.card@1,ui.board@1", ["halyard.entry@1", "ui.board@1", "ui.card@1"]),
        c("core caps are bare", "nav@1,edit@1,ui.card@1", ["edit@1", "nav@1", "ui.card@1"]),
        c("an unknown bare cap is ignored", "later@1,ui.card@1", ["ui.card@1"]),
        c("a name without a version is refused", "ui.card", None),
        c("a bare name@major is an unknown core cap", "card@1", []),
        c("a bare word is refused", "card", None),
        c("two dots are refused", "a.b.c@1", None),
        c("an empty vocabulary is refused", ".card@1", None),
        c("an empty name is refused", "ui.@1", None),
        c("an empty version is refused", "ui.card@", None),
        c("two versions are refused", "ui.card@1@2", None),
        c("duplicates collapse", "ui.card@1,ui.card@1,ui.card@2", ["ui.card@1", "ui.card@2"]),
        c("upper case is refused", "UI.card@1", None),
        c("version zero is refused", "ui.card@0", None),
        c("leading zero is refused", "ui.card@01", None),
        c("ten-digit version is refused", "ui.card@1234567890", None),
        c("empty entry is refused", "ui.card@1,,halyard.entry@1", None),
        c("trailing comma is refused", "ui.card@1,", None),
        c("white space is refused", "ui.card@1, halyard.entry@1", None),
        c("bad characters are refused", "ui.card@1;drop", None),
        c("257 names are refused", many, None),
        c("more than 4096 bytes is refused", "v." + "b" * 4093 + "@1", None),
        c("4096 bytes is accepted", big, [big]),
        f("format sorts", ["halyard.entry@1", "ui.card@1", "ui.board@1", "ui.card@1"], "halyard.entry@1,ui.board@1,ui.card@1"),
        f("format of nothing", [], ""),
        h("hash of nothing", []),
        h("hash of one name", ["ui.card@1"]),
        h("hash of a list", ui),
        {"name": "hash ignores order and duplicates", "op": "caps_hash", "raw_names": True,
         "names": ["ui.table@1", "ui.card@1", "ui.board@1", "ui.card@1"], "expect": caps_hash(ui)},
        v("absent is the baseline", "", {"kind": "list", "names": []}),
        v("a list", "ui.card@1", {"kind": "list", "names": ["ui.card@1"]}),
        v("a hash token", caps_hash(ui), {"kind": "token", "token": caps_hash(ui)}),
        v("a server token", "s:Zk3q9a1bX0c", {"kind": "token", "token": "s:Zk3q9a1bX0c"}),
        v("a token over 64 characters is refused", "s:" + "a" * 63, None),
        v("a token with a bad character is refused", "s:a/b", None),
        sn("a known list is its own profile", [ui, ["ui.card@1"]], ui, caps_hash(ui)),
        sn("the largest subset wins", [ui, ["ui.card@1"], ["ui.card@1", "ui.table@1"]],
           ["ui.card@1", "ui.table@1", "x.chart@1"], caps_hash(["ui.card@1", "ui.table@1"])),
        sn("a profile with an unlisted type is never chosen", [ui], ["ui.card@1"], caps_hash([])),
        sn("the empty profile is always there", [], ["ui.card@1"], caps_hash([])),
        sn("ties go to the smaller hash", [["ui.card@1"], ["ui.board@1"]], ["ui.board@1", "ui.card@1", "x.y@1"],
           min(caps_hash(["ui.card@1"]), caps_hash(["ui.board@1"]))),
    ]})


def set_vectors():
    demo_page = page("/demo", [
        {"id": "K", "type": "card@1", "label": "Kay", "class": "c", "props": {
            "owner": "ann",
            "facts": [{"field": "priority", "label": "Priority", "value": "high"}],
            "fields": [{"field": "priority", "label": "Priority", "value": "high"}]}},
        {"id": "M", "type": "mystery@1", "label": "Em", "class": "c", "props": {
            "fields": [{"field": "priority", "label": "Priority", "value": "high"}]}},
        {"id": "E", "type": "entry@1", "label": "Ee", "class": "c", "props": {
            "fields": [{"field": "priority", "label": "Priority", "value": "high"}]}},
    ], [])
    demo_page["actions"] = [
        {"id": "prio", "kind": "submit", "label": "Priority", "scope": {"level": "field", "field": "priority"}, "submit": True, "optimistic": "set"},
    ]
    demo_page["classes"] = {"c": {"edit": ["priority"]}}

    def after(id, prop):
        x = copy.deepcopy(demo_page)
        for b in x["blocks"]:
            if b["id"] == id:
                b["props"][prop][0]["value"] = "low"
        return x

    sub = lambda subject: {"path": "/demo", "position": "p1", "action": "prio", "subject": subject,
                           "field": "priority", "values": {"value": "low"}}
    o = lambda name, subject, expect, manifests: {"name": name, "op": "optimistic", "page": demo_page,
                                                  "manifests": manifests, "submit": sub(subject), "expect": expect}
    return [
        o("set uses the manifest's field lists", "K", after("K", "facts"), [DEMO]),
        o("set on a type the client does not know waits", "M", None, [DEMO]),
        o("set on a vocabulary type without its manifest waits", "K", None, []),
        o("set on a baseline type", "E", after("E", "fields"), []),
    ]


def nav_vectors():
    S = lambda *ps: [{"path": x} if isinstance(x, str) else {"path": x[0], "intent": x[1]} for x in ps]
    n = lambda name, stack, nav, expect: {"name": name, "op": "navigate", "stack": stack, "nav": nav,
                                          "home": "/home", "expect": expect}
    deep = ["/s%d" % i for i in range(40)]
    sc = lambda name, path, stack, expect: {"name": name, "op": "screens",
                                            "submit": dict({"path": path, "position": "p1", "action": "save"},
                                                           **({} if stack is None else {"stack": stack})),
                                            "expect": expect}
    act = lambda **kw: dict({"id": "a", "label": "A", "scope": {"level": "page"}}, **kw)
    fo = lambda name, item, expect: {"name": name, "op": "nav_fallback_outcome", "item": item, "expect": expect}
    fa = lambda name, item, expect: {"name": name, "op": "nav_fallback_action", "item": item, "expect": expect}
    st = lambda **kw: dict({"outcome": "stored"}, **kw)
    write("nav", {"name": "nav", "description": "Navigation: the stack, the stack on a submit, and the fallback without nav@1 (spec 10.1).", "cases": [
        fa("prefetch is removed from a dismiss turned into open", act(kind="dismiss", to="/a", prefetch="intent"),
           act(kind="open", to="/a")),
        fa("prefetch stays on open", act(kind="open", to="/a", intent="task", prefetch="visible"), act(kind="open", to="/a", prefetch="visible")),
        n("drill pushes", S("/a"), {"to": "/b"}, S("/a", "/b")),
        n("absent intent is drill", S("/a"), {"to": "/b", "intent": "drill"}, S("/a", "/b")),
        n("unknown intent is drill", S("/a"), {"to": "/b", "intent": "sheet"}, S("/a", "/b")),
        n("drill to the current path pushes nothing", S("/a", "/b"), {"to": "/b"}, S("/a", "/b")),
        n("task pushes a task", S("/a"), {"to": "/t", "intent": "task"}, S("/a", ("/t", "task"))),
        n("task to the current path still pushes", S("/a"), {"to": "/a", "intent": "task"}, S("/a", ("/a", "task"))),
        n("replace keeps the intent", S("/a", ("/t", "task")), {"to": "/t2", "intent": "replace"}, S("/a", ("/t2", "task"))),
        n("replace on an empty stack pushes", [], {"to": "/x", "intent": "replace"}, S("/x")),
        n("dismiss removes the last entry", S("/a", ("/t", "task")), {"dismiss": True}, S("/a")),
        n("dismiss of the bottom entry gives home", S("/a"), {"dismiss": True}, S("/home")),
        n("dismiss on an empty stack gives home", [], {"dismiss": True}, S("/home")),
        n("dismiss then open", S("/p", ("/new", "task")), {"dismiss": True, "to": "/ticket/42"}, S("/p", "/ticket/42")),
        n("dismiss then open the revealed path pushes nothing", S("/p", ("/new", "task")), {"dismiss": True, "to": "/p"}, S("/p")),
        n("dismiss then open a task", S("/p", ("/new", "task")), {"dismiss": True, "to": "/n2", "intent": "task"}, S("/p", ("/n2", "task"))),
        n("until goes back to the entry", S("/home", "/project/7", "/folder/3", "/folder/9"),
          {"dismiss": True, "until": "/project/7"}, S("/home", "/project/7")),
        n("until takes the nearest match", S("/a", "/x", "/b", "/x", "/c"), {"dismiss": True, "until": "/x"}, S("/a", "/x", "/b", "/x")),
        n("until never matches the current entry", S("/a", ("/x", "task")), {"dismiss": True, "until": "/x"}, S("/a", "/x")),
        n("until not found replaces the current entry", S("/home", "/folder/9"), {"dismiss": True, "until": "/project/7"}, S("/home", "/project/7")),
        n("until after a deep link", S("/folder/9"), {"dismiss": True, "until": "/project/7"}, S("/project/7")),
        n("until on an empty stack", [], {"dismiss": True, "until": "/project/7"}, S("/home")),
        n("until then open", S("/home", "/project/7", "/folder/3"), {"dismiss": True, "until": "/home", "to": "/project/8"}, S("/home", "/project/8")),
        n("until without dismiss does nothing", S("/a", "/b"), {"until": "/a"}, S("/a", "/b")),
        n("dismiss false does nothing", S("/a", "/b"), {"dismiss": False, "to": "/c"}, S("/a", "/b", "/c")),
        n("to with two slashes is ignored", S("/a"), {"to": "//evil.example/x"}, S("/a")),
        n("to with a scheme is ignored", S("/a"), {"to": "https://evil.example/"}, S("/a")),
        n("relative to is ignored", S("/a"), {"to": "b"}, S("/a")),
        n("a bad to cancels the dismiss too", S("/a", "/b"), {"dismiss": True, "to": "evil"}, S("/a", "/b")),
        n("until with a backslash is ignored", S("/a", "/b"), {"dismiss": True, "until": "/\\evil.example"}, S("/a", "/b")),
        n("a tab in to is ignored", S("/a"), {"to": "/\t/evil.example"}, S("/a")),
        n("a line break in until is ignored", S("/a", "/b"), {"dismiss": True, "until": "/\n/evil.example"}, S("/a", "/b")),
        n("DEL in to is ignored", S("/a"), {"to": "/x\x7f"}, S("/a")),
        n("a space and percent escapes are kept", S("/a"), {"to": "/q?x=a b%2F%09"}, S("/a", "/q?x=a b%2F%09")),
        n("paths compare exactly", S("/p?tab=1", "/f"), {"dismiss": True, "until": "/p"}, S("/p?tab=1", "/p")),
        sc("no stack", "/b", None, []),
        sc("stack as sent", "/b", S("/a", ("/b", "task")), S("/a", ("/b", "task"))),
        sc("last entry is not the path", "/c", S("/a", "/b"), []),
        sc("other intents read as drill", "/b", S(("/a", "sheet"), ("/b", "drill")), S("/a", "/b")),
        sc("at most the last 32", "/s39", S(*deep), S(*deep[8:])),
        sc("not a list", "/b", "x", []),
        sc("an entry without a string path", "/b", [{"path": 1}, {"path": "/b"}], []),
        fo("dismiss until without to opens until", st(dismiss=True, until="/p"), st(to="/p")),
        fo("dismiss with to keeps to", st(dismiss=True, until="/p", to="/t/1", intent="replace"), st(to="/t/1")),
        fo("dismiss alone is removed", st(dismiss=True), st()),
        fo("no navigation is unchanged", st(to="/x", focus="A"), st(to="/x", focus="A")),
        fa("done with until opens until", act(kind="dismiss", until="/p/{subject}"), act(kind="open", to="/p/{subject}")),
        fa("dismiss then open opens to", act(kind="dismiss", until="/p", to="/t/1", intent="task"), act(kind="open", to="/t/1")),
        fa("done without until is left out", act(kind="dismiss"), None),
        fa("intent is removed", act(kind="open", to="/t", intent="task"), act(kind="open", to="/t")),
        fa("plain action is unchanged", act(kind="open", to="/t"), act(kind="open", to="/t")),
        fa("a submit is unchanged", act(kind="submit", submit=True), act(kind="submit", submit=True)),
    ]})


def stream_vectors():
    c = lambda name, status, expect: {"name": name, "op": "stream_status", "status": status, "expect": expect}
    write("stream", {"name": "stream", "description": "The status of a stream request (spec 11).", "cases": [
        c("200 reads frames", 200, "frames"),
        c("204 is a static page", 204, "static"),
        c("403 is gone", 403, "gone"),
        c("404 is gone", 404, "gone"),
        c("410 is gone", 410, "gone"),
        c("500 retries", 500, "retry"),
        c("502 retries", 502, "retry"),
        c("503 retries", 503, "retry"),
        c("401 retries", 401, "retry"),
    ]})


def sse_vectors():
    f1 = {"position": "p2", "reload": True}
    f2 = {"position": "p3", "gone": {"code": "not_found"}}
    j1, j2 = json.dumps(f1), json.dumps(f2)
    c = lambda name, chunks, expect: {"name": name, "op": "sse", "chunks": chunks, "expect": expect}
    write("sse", {"name": "sse", "description": "Parsing the event stream (spec 11).", "cases": [
        c("one frame", ["event: frame\ndata: " + j1 + "\n\n"], [f1]),
        c("comments and heartbeats are ignored", [": hb\n\nevent: frame\ndata: " + j1 + "\n\n: hb\n\n"], [f1]),
        c("chunks split anywhere", ["eve", "nt: fra", "me\nda", "ta: " + j1[:5], j1[5:] + "\n", "\n"], [f1]),
        c("CRLF and a split between CR and LF", ["event: frame\r\ndata: " + j1 + "\r", "\n\r\n"], [f1]),
        c("CR only", ["event: frame\rdata: " + j1 + "\r\r"], [f1]),
        c("multi-line data is joined with LF", ["event: frame\ndata: {\"position\":\ndata: \"p2\", \"reload\": true}\n\n"], [f1]),
        c("no space after the colon", ["event:frame\ndata:" + j1 + "\n\n"], [f1]),
        c("other events and unnamed events are ignored", ["event: ping\ndata: {}\n\ndata: " + j1 + "\n\n"], []),
        c("id and retry are ignored", ["id: 7\nretry: 100\nevent: frame\ndata: " + j2 + "\n\n"], [f2]),
        c("two frames", ["event: frame\ndata: " + j1 + "\n\nevent: frame\ndata: " + j2 + "\n\n"], [f1, f2]),
        c("unterminated event is discarded", ["event: frame\ndata: " + j1 + "\n\nevent: frame\ndata: " + j2], [f1]),
    ]})


def inp(fid, name, type="text", label=None, **kw):
    props = {"name": name}
    if type != "text":
        props["input"] = type
    props.update(kw)
    return {"id": f"{fid}/{name}", "type": "halyard.input@1", "label": label or name, "props": props}


def form_page(path, before, forms, actions, after=()):
    """A page with blocks `before`, one form markup per (fid, inputs), then `after`."""
    blocks = list(before)
    markup = []
    for fid, inputs, *rest in forms:
        label = rest[0] if rest else fid
        for i, b in enumerate(inputs):
            b = dict(b, id=f"{b['id']}#{i}")
            blocks.append(b)
        if inputs:
            markup.append({"id": fid, "kind": "halyard.form@1", "label": label,
                           "start": blocks[-len(inputs)]["id"], "end": blocks[-1]["id"]})
        else:
            markup.append({"id": fid, "kind": "halyard.form@1", "label": label})
    blocks += list(after)
    return page(path, blocks, markup, actions=actions)


def query_vectors():
    a = card("A", "Alpha", "c")
    qa = lambda id, to, fid=None: {"id": id, "kind": "open", "label": id, "form": fid or "f:" + id,
                                   "scope": {"level": "markup", "target": fid or "f:" + id}, "to": to}
    F = []
    A = []
    def q(id, to, inputs, label=None):
        fid = "f:" + id
        F.append((fid, [b(fid) for b in inputs], label if label is not None else id))
        A.append(qa(id, to))
    T = lambda name, type="text", **kw: (lambda fid: inp(fid, name, type, **kw))
    q("search", "/search", [T("q"), T("status", "multichoice"), T("mine", "boolean")])
    q("filtered", "/list?view=all", [T("q")])
    q("frag", "/a#top", [T("q")])
    q("noname", "/n", [T("")])
    q("dup", "/d", [T("q"), T("q")])
    q("num", "/num", [T("n", "number", value=3)])
    q("req", "/r", [T("q", required=True)])
    q("reqbool", "/rb", [T("on", "boolean", required=True)])
    q("unk", "/u", [T("c", "color")])
    q("app", "/a", [T("c", "acme.color")])
    q("prefilled", "/p", [T("q", value="x"), T("tags", "multichoice", values=["a", "b"]), T("on", "boolean", value="true")])
    q("odd", "/o", [T("a b")])
    q("long", "/s", [T("q")])
    q("reqmulti", "/rm", [T("s", "multichoice", required=True)])
    q("reqlong", "/rl", [T("q", required=True), T("z")])
    q("qmark", "/s?", [T("q")])
    q("uni", "/é", [T("q")])
    q("place", "/m/{id}", [T("q")])
    q("oddname", "/on", [T("a&b=c?d#e/f%g")])
    q("lsep", "/ls", [T("x\u2028y")])
    q("file", "/fi", [T("q"), T("up", "file")])
    q("nolabel", "/nl", [T("q")], label="")
    q("ro", "/ro", [T("q", value="x", readonly=True)])
    F.append(("f:empty", [], "empty"))
    A.append(qa("empty", "/e"))
    p = form_page("/search", [a], F, A)
    # a nested form: neither form offers a form action
    p["blocks"].append(inp("f:outer", "o", label="o") | {"id": "f:outer/o"})
    p["blocks"].append(inp("f:inner", "i", label="i") | {"id": "f:inner/i"})
    p["markup"] += [{"id": "f:outer", "kind": "halyard.form@1", "label": "outer", "start": "f:outer/o", "end": "f:inner/i"},
                    {"id": "f:inner", "kind": "halyard.form@1", "label": "inner", "parent": "f:outer",
                     "start": "f:inner/i", "end": "f:inner/i"}]
    p["actions"] += [qa("outer", "/out"), qa("inner", "/in"),
                     {"id": "new", "kind": "submit", "label": "new", "submit": True, "form": "f:search",
                      "scope": {"level": "markup", "target": "f:search"}},
                     {"id": "plain", "kind": "open", "label": "plain", "scope": {"level": "page"}, "to": "/plain"}]
    c = lambda name, action, values, expect: {
        "name": name, "op": "query", "page": p, "action": action, "values": values, "expect": expect}
    room = 2048 - len("/s?q=")
    write("query", {"name": "query", "description": "Query forms (spec 6.5.1).", "cases": [
        {"name": "a form offers its query form", "op": "markup_actions", "page": p, "id": "f:search", "expect": ["search", "new"]},
        {"name": "a form without a label offers nothing", "op": "markup_actions", "page": p, "id": "f:nolabel", "expect": []},
        {"name": "a nested form offers nothing", "op": "markup_actions", "page": p, "id": "f:inner", "expect": []},
        {"name": "a form that holds a form offers nothing", "op": "markup_actions", "page": p, "id": "f:outer", "expect": []},
        {"name": "a duplicate name offers nothing", "op": "markup_actions", "page": p, "id": "f:dup", "expect": []},
        {"name": "the form inputs", "op": "form_inputs", "page": p, "id": "f:outer", "expect": ["f:outer/o", "f:inner/i"]},
        {"name": "page actions hold no query form", "op": "page_actions", "page": p, "expect": ["plain"]},
        c("no values", "search", {}, "/search"),
        c("the spec example", "search", {"q": "login bug", "status": ["open", "blocked"], "mine": False},
          "/search?q=login%20bug&status=open&status=blocked"),
        c("empty values give no pair", "search", {"q": "", "status": [], "mine": None}, "/search"),
        c("true gives true", "search", {"mine": True}, "/search?mine=true"),
        c("pairs follow block order", "search", {"mine": True, "q": "a"}, "/search?q=a&mine=true"),
        c("to with a query", "filtered", {"q": "x"}, "/list?view=all&q=x"),
        c("to with a query and no pairs", "filtered", {}, "/list?view=all"),
        c("a dot is a normal value", "search", {"q": "."}, "/search?q=."),
        c("two dots are a normal value", "search", {"q": ".."}, "/search?q=.."),
        c("values are percent-encoded", "search", {"q": "a b&c=d+e?f#g%h/i é"},
          "/search?q=a%20b%26c%3Dd%2Be%3Ff%23g%25h%2Fi%20%C3%A9"),
        c("names are percent-encoded", "odd", {"a b": "1"}, "/o?a%20b=1"),
        c("the form id fills {id}", "place", {"q": "x"}, "/m/f%3Aplace?q=x"),
        c("# in to hides", "frag", {"q": "x"}, None),
        c("an empty name hides", "noname", {}, None),
        c("a duplicate name hides", "dup", {}, None),
        c("a non-string value reads as empty", "num", {}, "/num"),
        c("a user number is refused", "search", {"q": 3}, None),
        c("a user string for multichoice is refused", "search", {"status": "open"}, None),
        c("a user string for boolean is refused", "search", {"mine": "true"}, None),
        c("an unknown type is text", "unk", {"c": "red"}, "/u?c=red"),
        c("an app type is text", "app", {"c": "#3366cc"}, "/a?c=%233366cc"),
        c("initial values are used", "prefilled", {}, "/p?q=x&tags=a&tags=b&on=true"),
        c("user values replace initial values", "prefilled", {"q": "y", "tags": [], "on": False}, "/p?q=y"),
        c("null clears an initial value", "prefilled", {"q": None}, "/p?tags=a&tags=b&on=true"),
        c("required text missing", "req", {}, "required"),
        c("required text empty", "req", {"q": ""}, "required"),
        c("required text given", "req", {"q": "a"}, "/r?q=a"),
        c("required boolean false", "reqbool", {"on": False}, "required"),
        c("required boolean true", "reqbool", {"on": True}, "/rb?on=true"),
        c("a submit is not a query form", "new", {"q": "x"}, None),
        c("a page open is not a query form", "plain", {}, None),
        c("a form with a file input hides", "file", {"q": "x"}, None),
        c("a form without a label hides", "nolabel", {"q": "x"}, None),
        c("a nested form hides", "inner", {"i": "x"}, None),
        c("a form that holds a form hides", "outer", {"o": "1", "i": "2"}, None),
        c("a readonly input sends its value", "ro", {}, "/ro?q=x"),
        c("a readonly input ignores user values", "ro", {"q": "y"}, "/ro?q=x"),
        c("an empty form opens to", "empty", {}, "/e"),
        c("2048 bytes pass", "long", {"q": "x" * room}, "/s?q=" + "x" * room),
        c("2049 bytes are too long", "long", {"q": "x" * (room + 1)}, "too_long"),
        c("the limit counts encoded bytes", "long", {"q": "é" * (room // 6 + 1)}, "too_long"),
        c("a non-ASCII to is kept", "uni", {"q": "x"}, "/é?q=x"),
        c("the limit counts the bytes of to", "uni", {"q": "x" * 2043}, "too_long"),
        c("empty multichoice items give no pair", "search", {"status": ["", "open", ""]}, "/search?status=open"),
        c("a multichoice of empty items has no value", "reqmulti", {"s": [""]}, "required"),
        c("required comes before too long", "reqlong", {"z": "x" * 3000}, "required"),
        c("a wrong shape comes before required", "reqlong", {"z": 3}, None),
        c("to ending in ?", "qmark", {"q": "x"}, "/s?&q=x"),
        c("names with delimiters are percent-encoded", "oddname", {"a&b=c?d#e/f%g": "1"},
          "/on?a%26b%3Dc%3Fd%23e%2Ff%25g=1"),
        c("line separators are percent-encoded", "lsep", {"x\u2028y": "a\u0085b\u2028c"},
          "/ls?x%E2%80%A8y=a%C2%85b%E2%80%A8c"),
        c("a huge value is too long", "long", {"q": "x" * 20000}, "too_long"),
        c("a huge required value after a missing one", "reqlong", {"z": "x" * 20000}, "required"),
    ]})
    pq = lambda name, path, expect: {"name": name, "op": "parse_query", "path": path, "expect": expect}
    write("parse_query", {"name": "parse_query", "description": "Reading the query of a path (spec 6.5.1).", "cases": [
        pq("pairs in order, repeated names kept", "/search?q=login%20bug&status=open&status=blocked",
           [["q", "login bug"], ["status", "open"], ["status", "blocked"]]),
        pq("no query", "/board", []),
        pq("empty query", "/board?", []),
        pq("empty parts are skipped", "/b?a=1&&b=2&", [["a", "1"], ["b", "2"]]),
        pq("a name without = has an empty value", "/b?a", [["a", ""]]),
        pq("an empty name", "/b?=v", [["", "v"]]),
        pq("only the first = splits", "/b?a=1=2", [["a", "1=2"]]),
        pq("plus is a space", "/b?a=x+y", [["a", "x y"]]),
        pq("an encoded plus is a plus", "/b?a=%2B", [["a", "+"]]),
        pq("a bad escape drops the pair", "/b?a=%zz&b=1&c=%4", [["b", "1"]]),
        pq("invalid UTF-8 drops the pair", "/b?a=%C3&b=1", [["b", "1"]]),
        pq("a semicolon is data", "/b?a;b=1", [["a;b", "1"]]),
        pq("only the first ? starts the query", "/b?x=1?y=2", [["x", "1?y=2"]]),
        pq("an encoded ? in the path is not a query", "/item/%3F?a=1", [["a", "1"]]),
        pq("a # is data", "/b?a=1#f", [["a", "1#f"]]),
        pq("non-ASCII", "/b?q=%C3%A9", [["q", "é"]]),
        pq("lower-case hex", "/b?q=%c3%a9", [["q", "é"]]),
        pq("line separators", "/b?q=%E2%80%A8&r=%C2%85&s=a\u2028b", [["q", "\u2028"], ["r", "\u0085"], ["s", "a\u2028b"]]),
        pq("the most pairs in 2048 bytes", "/b?" + "a&" * 1022, [["a", ""]] * 1022),
        pq("the most escapes in 2048 bytes", "/b?q=" + "%C3%A9" * 340, [["q", "é" * 340]]),
    ]})


def regions_vectors():
    sh = lambda regions=None: dict({"halyard": "2.1", "title": "App"}, **({} if regions is None else {"regions": regions}))
    R = lambda id, typ="pane@1", path=None, **kw: dict({"id": id, "type": typ}, **({} if path is None else {"path": path}), **kw)
    ro = lambda name, regions, shell, expect: {
        "name": name, "op": "regions_of",
        "page": page("/x", [], [], **({} if regions is None else {"regions": regions})),
        "shell": sh(shell), "expect": expect}
    nav, peek, det = R("nav", "pane@1", "/_side"), R("peek"), R("detail", "pane@2", props={"title": "Details"})
    many = [R("r%d" % i) for i in range(33)]
    op = lambda to, region=None, **kw: dict({"id": "o", "kind": "open", "label": "O", "scope": {"level": "block"}, "to": to},
                                            **({} if region is None else {"region": region}), **kw)
    oc = lambda name, frm, action, stacks, expect: {
        "name": name, "op": "region_open", "regions": [nav, peek, det], "stacks": stacks, "from": frm,
        "open": action, "expect": expect}
    S = lambda *ps: [{"path": x} if isinstance(x, str) else {"path": x[0], "intent": x[1]} for x in ps]
    n = lambda name, rule, stack, nav_, expect, close=False: {
        "name": name, "op": "region_navigate", "rule": rule, "stack": stack, "nav": nav_,
        "expect": {"stack": expect, "close": close}}
    k = lambda name, old, new, stacks, expect: {"name": name, "op": "region_keep", "before": old, "after": new,
                                                "stacks": stacks, "expect": expect}
    write("regions", {"name": "regions", "description": "Regions: which regions a screen has, opening a page in a region, navigation from a region and what a screen change keeps (spec 10.2).", "cases": [
        ro("the page's regions win", [nav], [peek], [nav]),
        ro("the shell's regions are the default", None, [nav, peek], [nav, peek]),
        ro("an empty list means no regions", [], [nav], []),
        ro("no regions anywhere", None, None, []),
        ro("a bad id is dropped", [R("Nav"), R(""), R("1a"), R("a_b"), R("ok-1")], None, [R("ok-1")]),
        ro("a repeated id is dropped, the first stays", [R("a", "pane@1"), R("a", "pane@2"), R("b")], None,
           [R("a", "pane@1"), R("b")]),
        ro("a bad path is dropped", [R("a", path="//evil.example/x"), R("b", path="https://evil.example/"),
                                     R("c", path="/s/\n/x".replace("\\n", "\n")), R("d", path="side"), R("e", path="/ok")], None,
           [R("e", path="/ok")]),
        ro("an empty path is absent", [R("a", path="")], None, [R("a")]),
        ro("a missing type is dropped", [{"id": "a"}, R("b")], None, [R("b")]),
        ro("at most 32 entries are used", many, None, many[:32]),
        oc("from the screen, a region open replaces the region stack", None, op("/e/1", "detail"),
           {"detail": ["/e/9", "/e/8"]}, {"nav": [], "peek": [], "detail": ["/e/1"]}),
        oc("from the same region, it pushes", "peek", op("/e/2", "peek"),
           {"peek": ["/list"]}, {"nav": [], "peek": ["/list", "/e/2"], "detail": []}),
        oc("from the region's own path, it pushes onto an empty stack", "nav", op("/e/2", "nav"),
           {}, {"nav": ["/e/2"], "peek": [], "detail": []}),
        oc("from another region, it replaces", "nav", op("/list", "peek"),
           {"peek": ["/old", "/e/2"]}, {"nav": [], "peek": ["/list"], "detail": []}),
        oc("intent is ignored", None, op("/e/1", "detail", intent="task"),
           {}, {"nav": [], "peek": [], "detail": ["/e/1"]}),
        oc("an unknown region opens a screen", None, op("/e/1", "nowhere", intent="task"), {}, None),
        oc("no region opens a screen", "peek", op("/e/1"), {}, None),
        oc("a bad to is ignored", None, op("//evil.example", "detail"),
           {"detail": ["/e/9"]}, {"nav": [], "peek": [], "detail": ["/e/9"]}),
        oc("a control character in to is ignored", None, op("/\t/evil".replace("\\t", "\t"), "detail"),
           {}, {"nav": [], "peek": [], "detail": []}),
        n("reset replaces the screen stack", "reset", S("/a", ("/t", "task")), {"to": "/c"}, S("/c")),
        n("reset ignores intent", "reset", S("/a"), {"to": "/c", "intent": "task"}, S("/c")),
        n("an unknown rule resets", None, S("/a", "/b"), {"to": "/c", "intent": "replace"}, S("/c")),
        n("push drills", "push", S("/a"), {"to": "/c"}, S("/a", "/c")),
        n("push keeps a task intent", "push", S("/a"), {"to": "/c", "intent": "task"}, S("/a", ("/c", "task"))),
        n("push with replace replaces the current screen", "push", S("/a", "/b"), {"to": "/c", "intent": "replace"}, S("/a", "/c")),
        n("push to the current path pushes nothing", "push", S("/a", "/b"), {"to": "/b"}, S("/a", "/b")),
        n("dismiss closes the region page", "push", S("/a", "/b"), {"dismiss": True}, S("/a", "/b"), True),
        n("dismiss until only closes", "reset", S("/a", "/b"), {"dismiss": True, "until": "/a"}, S("/a", "/b"), True),
        n("dismiss with to closes and opens to", "reset", S("/a", "/b"), {"dismiss": True, "until": "/a", "to": "/c"}, S("/c"), True),
        n("no navigation", "reset", S("/a"), {}, S("/a")),
        n("until without dismiss has no effect", "push", S("/a"), {"until": "/x"}, S("/a")),
        n("a bad navigation to is ignored", "reset", S("/a", "/b"), {"to": "//evil.example"}, S("/a", "/b")),
        n("a bad to with dismiss ignores the whole navigation", "reset", S("/a"), {"dismiss": True, "to": "/\t/x".replace("\\t", "\t")}, S("/a")),
        k("the same id, type and path keep their stack", [nav, peek, det],
          [R("nav", "pane@1", "/_side"), R("peek"), R("detail", "pane@2", props={"title": "Other"})],
          {"nav": ["/a"], "peek": ["/b", "/c"], "detail": ["/d"]},
          {"nav": ["/a"], "peek": ["/b", "/c"], "detail": ["/d"]}),
        k("a new path starts again", [nav], [R("nav", "pane@1", "/s/x/_side")], {"nav": ["/a"]}, {"nav": []}),
        k("a new type starts again", [peek], [R("peek", "pane@2")], {"peek": ["/a"]}, {"peek": []}),
        k("a new id starts empty", [peek], [R("look")], {"peek": ["/a"]}, {"look": []}),
        k("a removed region is gone", [nav, peek], [nav], {"nav": ["/a"], "peek": ["/b"]}, {"nav": ["/a"]}),
        k("an absent path and an empty path are the same", [R("a")], [R("a", path="")], {"a": ["/x"]}, {"a": ["/x"]}),
    ]})


def check_vectors():
    blocks = [card("A", "Alpha", "c1"), card("B", "Beta", "c1"), card("C", "Gamma", "c2")]
    p = page("/list", blocks, [lane("lane:all", "All", "A", "C")])
    p["actions"] = [
        {"id": "close", "kind": "submit", "label": "Close", "scope": {"level": "block"}, "submit": True, "many": True},
        {"id": "archive", "kind": "submit", "label": "Archive", "scope": {"level": "block"}, "submit": True},
        {"id": "tag", "kind": "submit", "label": "Tag", "scope": {"level": "block"}, "submit": True, "many": True},
        {"id": "peek", "kind": "open", "label": "Peek", "scope": {"level": "block"}, "to": "/item/{id}", "many": True},
        {"id": "export", "kind": "submit", "label": "Export", "scope": {"level": "page"}, "submit": True, "many": True},
        {"id": "prio", "kind": "submit", "label": "Priority", "scope": {"level": "field", "field": "priority"}, "submit": True, "many": True},
    ]
    p["classes"] = {"c1": {"actions": ["close", "archive", "tag"], "edit": ["priority"]}, "c2": {"actions": ["archive"]}}
    big = page("/big", [card("b%d" % i, "B%d" % i, "c1") for i in range(500)], [])
    big["actions"] = p["actions"][:1]
    big["classes"] = {"c1": {"actions": ["close"]}}
    opt = page("/list", [card("A", "Alpha", "c1", [("status", "Status", "open")])], [])
    opt["actions"] = [{"id": "done", "kind": "submit", "label": "Done", "scope": {"level": "block"}, "submit": True, "many": True, "optimistic": "set"}]
    opt["classes"] = {"c1": {"actions": ["done"]}}
    opt_done = copy.deepcopy(opt)
    opt_done["blocks"][0]["props"]["fields"][0]["value"] = "done"
    sub = lambda **kw: dict({"path": "/list", "position": "p1"}, **kw)
    c = lambda name, s, expect, pg=None: {"name": name, "op": "check", "page": pg or p, "submit": s, "expect": expect}
    ok = lambda a: {"action": a}
    unk = lambda subj=None: dict({"code": "unknown_action"}, **({"subject": subj} if subj else {}))
    inv = {"code": "invalid"}
    write("check", {"name": "check", "description": "Re-resolving a submit on the server, with bulk subjects (spec 7.1, 6.8).", "cases": [
        c("one subject", sub(action="close", subject="A"), ok("close")),
        c("a bulk action for one subject", sub(action="close", subject="B"), ok("close")),
        c("subjects", sub(action="close", subjects=["A", "B"]), ok("close")),
        c("subjects with values", sub(action="tag", subjects=["B", "A"], values={"tag": "x"}), ok("tag")),
        c("one subject in subjects", sub(action="close", subjects=["A"]), ok("close")),
        c("a subject outside the scope is named", sub(action="close", subjects=["A", "C"]), unk("C")),
        c("an unknown subject is named", sub(action="close", subjects=["A", "Z"]), unk("Z")),
        c("a markup id is not a block", sub(action="close", subjects=["lane:all"]), unk("lane:all")),
        c("an action without many", sub(action="archive", subjects=["A", "B"]), unk("A")),
        c("a navigation action is not a bulk action", sub(action="peek", subjects=["A"]), unk("A")),
        c("many on a page action has no effect", sub(action="export", subjects=["A"]), unk("A")),
        c("many on a field action has no effect", sub(action="prio", subjects=["A"]), unk("A")),
        c("an unknown action", sub(action="nope", subjects=["A"]), unk("A")),
        c("duplicates are invalid", sub(action="close", subjects=["A", "B", "A"]), inv),
        c("an empty id is invalid", sub(action="close", subjects=["A", ""]), inv),
        c("subjects and subject are invalid", sub(action="close", subject="A", subjects=["B"]), inv),
        c("subjects and field are invalid", sub(action="close", field="priority", subjects=["A"]), inv),
        c("subjects and target are invalid", sub(action="close", target="lane:all", subjects=["A"]), inv),
        c("subjects and preconditions are invalid", sub(action="close", subjects=["A"], preconditions={"status": "s1"}), inv),
        c("more than 500 is invalid", sub(action="close", subjects=["b%d" % i for i in range(501)]), inv),
        c("500 is allowed", dict(sub(action="close", subjects=["b%d" % i for i in range(500)]), path="/big"), ok("close"), big),
        c("an empty list is absent", sub(action="close", subjects=[]), unk()),
        c("one subject outside the scope", sub(action="close", subject="C"), unk("C")),
        {"name": "a bulk submit applies no optimistic change", "op": "optimistic", "page": opt,
         "submit": sub(action="done", subjects=["A"], values={"status": "done"}), "expect": None},
        {"name": "the same action for one subject does", "op": "optimistic", "page": opt,
         "submit": sub(action="done", subject="A", values={"status": "done"}), "expect": opt_done},
    ]})


def caps_fallback_vectors():
    acts = [
        {"id": "close", "kind": "submit", "label": "Close", "scope": {"level": "block"}, "submit": True, "many": True},
        {"id": "single", "kind": "submit", "label": "Single", "scope": {"level": "block"}, "submit": True},
        {"id": "attach", "kind": "submit", "label": "Attach", "form": "f:attach", "scope": {"level": "markup", "target": "f:attach"}, "submit": True},
        {"id": "link", "kind": "submit", "label": "Link", "form": "f:link", "scope": {"level": "markup", "target": "f:link"}, "submit": True},
        {"id": "new", "kind": "open", "label": "New", "scope": {"level": "page"}, "to": "/new", "intent": "task"},
    ]
    regions = [{"id": "nav", "type": "pane@1", "path": "/s/x/_side"}, {"id": "detail", "type": "pane@2", "props": {"title": "D"}}]
    p = form_page("/list", [card("A", "Alpha")], [
        ("f:attach", [inp("f:attach", "note", label="Note"), inp("f:attach", "file", "file", "File")], "Attach"),
        ("f:link", [inp("f:link", "to", "relation", "Project", source="/projects"),
                    inp("f:link", "body", "longtext", "Body", format="markdown")], "Link"),
    ], acts)
    p["regions"] = regions
    def strip(side=False, many=False, upload=False, nav=False):
        q = copy.deepcopy(p)
        q["regions"] = [r for r in q["regions"] if r["type"] == "pane@1"] if side == "pane@1" else (q["regions"] if side else [])
        out = []
        for a in q["actions"]:
            if not many:
                a.pop("many", None)
            if not upload and a.get("form") == "f:attach":
                continue
            if not nav:
                a.pop("intent", None)
            out.append(a)
        q["actions"] = out
        return q
    c = lambda name, caps, expect: {"name": name, "op": "caps_fallback", "page": p, "caps": caps, "expect": expect}
    shell = {"halyard": "2.1", "title": "App", "home": "/list", "menu": "/_menu", "regions": regions}
    plain = {k: v for k, v in shell.items() if k != "regions"}
    one = dict(shell, regions=regions[:1])
    cs = lambda name, caps, expect: {"name": name, "op": "caps_fallback_shell", "shell": shell, "caps": caps, "expect": expect}
    write("caps-fallback", {"name": "caps-fallback", "description": "What a server leaves out or removes for the caps of the request: region types, many@1, upload@1 and nav@1 (spec 10.2, 6.8, 6.5.2, 10.1).", "cases": [
        c("baseline only", "", strip()),
        c("a region type in the caps keeps its regions", "pane@1", strip(side="pane@1")),
        c("all region types keep every region", "pane@1,pane@2", strip(side=True)),
        c("many@1 keeps many", "many@1", strip(many=True)),
        c("upload@1 keeps file inputs", "upload@1", strip(upload=True)),
        c("nav@1 keeps intents", "nav@1", strip(nav=True)),
        c("all caps keep everything", "many@1,nav@1,pane@1,pane@2,upload@1", p),
        cs("the shell without region types", "", plain),
        cs("the shell with one region type", "pane@1", one),
        cs("the shell with every region type", "pane@1,pane@2", shell),
        cs("other caps keep no regions", "nav@1,many@1", plain),
    ]})


def relation_vectors():
    r = lambda name, source, text, expect: {"name": name, "op": "relation_path", "source": source, "text": text, "expect": expect}
    write("relation", {"name": "relation", "description": "The path a relation input fetches its choices from (spec 6.5.2).", "cases": [
        r("text becomes q", "/people", "ann", "/people?q=ann"),
        r("a query in source is kept", "/people?team=7", "ann b", "/people?team=7&q=ann%20b"),
        r("empty text adds nothing", "/people", "", "/people"),
        r("text is percent-encoded", "/p", "é&=?#", "/p?q=%C3%A9%26%3D%3F%23"),
        r("a source with two slashes is ignored", "//evil.example/p", "a", None),
        r("a relative source is ignored", "people", "a", None),
        r("an empty source is ignored", "", "a", None),
        r("a source with # is ignored", "/p#x", "a", None),
        r("a control character in source is ignored", "/p\t", "a", None),
        r("a path over 2048 bytes is ignored", "/p", "a" * 2044, None),
        r("a path of 2048 bytes is allowed", "/p", "a" * 2043, "/p?q=" + "a" * 2043),
    ]})


def order_vectors():
    sub = lambda subject="A", path="/board", **kw: dict({"path": path, "position": "p1", "action": "prio", "subject": subject}, **kw)
    s = sub(preconditions={"priority": "t1", "status": "s1"})
    blk = lambda id="A", **v: {"id": id, "type": "entry@1", "v": v}
    pg = lambda *blocks: {"position": "p2", "page": page("/board", list(blocks), [])}
    patch = lambda *blocks: {"position": "p2", "base": "p1", "patch": {"blocks": list(blocks)}}
    stored = lambda frame=None: {"outcome": "stored", "frame": frame} if frame else {"outcome": "stored"}
    ans = lambda outcome, touches=("priority",), submit=None: {"submit": submit or sub(), "touches": list(touches), "outcome": outcome}
    r = lambda name, answers, expect, submit=s: {"name": name, "op": "refresh_preconditions", "submit": submit, "answers": answers, "expect": expect}
    rec = {"priority": "t1", "status": "s1"}
    write("order", {"name": "order", "description": "Updating a queued submit's preconditions from own answers (spec 7.3).", "cases": [
        r("no answers keeps the recorded tokens", [], rec),
        r("a page frame gives the token", [ans(stored(pg(blk(priority="t2", status="s2"))))], {"priority": "t2", "status": "s1"}),
        r("a patch frame gives the token", [ans(stored(patch(blk(priority="t2"))))], {"priority": "t2", "status": "s1"}),
        r("an edit frame's blocks give the token",
          [ans(stored({"position": "p2", "base": "p1", "edit": {"ops": [], "blocks": [blk(priority="t2")]}}))], {"priority": "t2", "status": "s1"}),
        r("an inserted block gives the token",
          [ans(stored({"position": "p2", "base": "p1", "edit": {"ops": [{"op": "insert", "block": blk(priority="t2")}]}}))], {"priority": "t2", "status": "s1"}),
        r("only touched fields change", [ans(stored(patch(blk(priority="t2", status="s2"))), touches=["priority"])], {"priority": "t2", "status": "s1"}),
        r("every touched field changes", [ans(stored(patch(blk(priority="t2", status="s2"))), touches=["priority", "status"])], {"priority": "t2", "status": "s2"}),
        r("the last answer wins", [ans(stored(patch(blk(priority="t2")))), ans(stored(patch(blk(priority="t3"))))], {"priority": "t3", "status": "s1"}),
        r("a last answer without a token keeps the recorded token",
          [ans(stored(patch(blk(priority="t2")))), ans(stored())], rec),
        r("an answer that touches another field does not hide an earlier one",
          [ans(stored(patch(blk(priority="t2")))), ans(stored(), touches=["status"])], {"priority": "t2", "status": "s1"}),
        r("a refused answer is skipped",
          [ans(stored(patch(blk(priority="t2")))), ans({"outcome": "refused", "refused": [{"code": "stale"}], "frame": patch(blk(priority="t9"))})],
          {"priority": "t2", "status": "s1"}),
        r("another subject is skipped", [ans(stored(patch(blk("B", priority="t2"))), submit=sub("B"))], rec),
        r("another path is skipped", [ans(stored(patch(blk(priority="t2"))), submit=sub(path="/item/A"))], rec),
        r("a frame without the subject keeps the recorded token", [ans(stored(patch(blk("B", priority="t2"))))], rec),
        r("a block without the token keeps the recorded token", [ans(stored(patch(blk(status="s2"))))], rec),
        r("a reload frame keeps the recorded token", [ans(stored({"position": "p2", "reload": True}))], rec),
        r("a gone frame keeps the recorded token", [ans(stored({"position": "p2", "gone": {"code": "not_found"}}))], rec),
        r("no preconditions stay none", [ans(stored(patch(blk(priority="t2"))))], {}, submit=sub()),
    ]})
def robust_vectors():
    """Edge cases across ops: odd text, stream framing, frame and edit limits."""
    import base64
    cases = []
    # Outline: text is drawn as sent.
    odd = page("/odd", [
        card("emoji", "\U0001F469\U0001F3FD\u200D\U0001F4BB done"),
        card("rtl", "\u05e9\u05dc\u05d5\u05dd \u0645\u0631\u062d\u0628\u0627"),
        card("combining", "e\u0301 a\u0308"),
        card("invisible", "a\u200bb\ufeffc"),
        card("script", "</script><b>x</b>"),
        {"id": "empty", "type": "entry@1", "label": ""},
    ], [lane("s", "\u00c9t\u00e9 \U0001F31E", "emoji", "empty")])
    cases.append({"name": "outline keeps odd text as sent", "op": "outline", "page": odd, "expect": (
        "# \u00c9t\u00e9 \U0001F31E\n"
        "  - \U0001F469\U0001F3FD\u200D\U0001F4BB done\n"
        "  - \u05e9\u05dc\u05d5\u05dd \u0645\u0631\u062d\u0628\u0627\n"
        "  - e\u0301 a\u0308\n"
        "  - a\u200bb\ufeffc\n"
        "  - </script><b>x</b>\n"
        "  - empty\n")})
    nested = page("/nested", [card("A", "Alpha")], [
        {"id": "m%d" % i, "kind": "section@1", "label": "L%d" % i, "start": "A", "end": "A",
         **({"parent": "m%d" % (i - 1)} if i else {})} for i in range(6)])
    cases.append({"name": "outline of deep nesting", "op": "outline", "page": nested, "expect":
                  "".join("  " * i + "# L%d\n" % i for i in range(6)) + "  " * 6 + "- Alpha\n"})

    # Stream framing (spec 11).
    f1 = {"position": "p2", "reload": True}
    j1 = json.dumps(f1)
    ev = "event: frame\ndata: " + j1 + "\n\n"
    sse = lambda name, chunks, expect: cases.append({"name": "sse: " + name, "op": "sse", "chunks": chunks, "expect": expect})
    sse("one character per chunk", list(": hb\n\n" + ev), [f1])
    sse("a line without a colon is a field with an empty value", ["event: frame\ndata: " + j1 + "\ndata\n\n"], [f1])
    sse("event names are case-sensitive", ["event: Frame\ndata: " + j1 + "\n\n"], [])
    sse("trailing white space is part of the event name", ["event: frame \ndata: " + j1 + "\n\n"], [])
    sse("only one leading space is removed", ["event: frame\ndata:  " + j1 + "\n\n"], [f1])
    sse("a comment that looks like a field", [": event: frame\n: data: " + j1 + "\n\n"], [])
    sse("an event with only empty data is ignored", ["event: frame\ndata:\n\n"], [])
    sse("the event name does not carry over", ["event: frame\ndata: " + j1 + "\n\ndata: " + j1 + "\n\n"], [f1])
    sse("data before the event name", ["data: " + j1 + "\nevent: frame\n\n"], [f1])
    sse("a field name with a space is unknown", ["event: frame\ndata : x\ndata: " + j1 + "\n\n"], [f1])
    sse("blank lines between events", ["\n\n\r\n\r" + ev + "\n\n"], [f1])

    f3 = {"position": "\u00e9\U0001F469\U0001F3FD\u200D\U0001F4BB", "reload": True}
    raw = ("event: frame\ndata: " + json.dumps(f3, ensure_ascii=False) + "\n\n").encode("utf-8")
    at = raw.index("\u00e9".encode("utf-8")) + 1
    emoji = raw.index("\U0001F469".encode("utf-8")) + 2
    parts = [raw[:at], raw[at:emoji], raw[emoji:emoji + 1], raw[emoji + 1:]]
    cases.append({"name": "sse: UTF-8 characters split across chunks", "op": "sse_bytes",
                  "chunks_b64": [base64.b64encode(x).decode() for x in parts], "expect": [f3]})
    crlf = ("event: frame\r\ndata: " + j1 + "\r\n\r\n").encode()
    cases.append({"name": "sse: bytes split between CR and LF", "op": "sse_bytes",
                  "chunks_b64": [base64.b64encode(x).decode() for x in (crlf[:13], crlf[13:-1], crlf[-1:])], "expect": [f1]})

    # Frames (spec 9, 9.1).
    two = page("/two", [card("A", "Alpha"), card("B", "Beta")], [])
    after = lambda blocks, position="p2": dict(copy.deepcopy(two), blocks=blocks, position=position)
    fr = lambda name, frame, expect, pg=two: cases.append({"name": "apply_frame: " + name, "op": "apply_frame", "page": pg, "frame": frame, "expect": expect})
    fr("unknown members of a frame and a patch are ignored",
       {"position": "p2", "base": "p1", "halyard-future": {"x": 1},
        "patch": {"blocks": [card("A", "Alpha 2")], "halyard-future": [1]}},
       after([card("A", "Alpha 2"), card("B", "Beta")]))
    fr("an empty patch moves the position", {"position": "p2", "base": "p1", "patch": {}}, after(two["blocks"]))
    fr("a patch with no base reloads", {"position": "p2", "patch": {}}, "reload")
    edit = lambda *ops: {"position": "p2", "base": "p1", "edit": {"ops": list(ops)}}
    first = {"op": "move", "id": "A"}
    behind = {"op": "move", "id": "A", "after": "B"}
    fr("an edit inserts at the root first", edit({"op": "insert", "block": card("Z", "Zed")}),
       after([card("Z", "Zed"), card("A", "Alpha"), card("B", "Beta")]))
    fr("an edit removes and inserts the same id",
       edit({"op": "remove", "id": "A"}, {"op": "insert", "block": card("A", "Alpha 2"), "after": "B"}),
       after([card("B", "Beta"), card("A", "Alpha 2")]))
    fr("an edit moving into the root with an empty into", edit({"op": "move", "id": "B", "into": "", "after": ""}),
       after([card("B", "Beta"), card("A", "Alpha")]))
    # The limit is blocks plus markup plus 64: here 66 ops.
    at_limit = [behind, first] * 32 + [behind, behind]
    fr("an edit with exactly the op limit applies", edit(*at_limit), after([card("B", "Beta"), card("A", "Alpha")]))
    fr("an edit one op over the limit reloads", edit(*(at_limit + [first])), "reload")
    fr("an edit with an empty op list moves the position", edit(), after(two["blocks"]))
    fr("an edit op that is not an object reloads", edit("move"), "reload")

    write("robust", {"name": "robust", "description": "Edge cases across ops: odd text, stream framing, frame and edit limits.", "cases": cases})


def scale_outline(gen):
    """The outline of a scale page, from its pattern (spec/vectors/README.md)."""
    k = gen["kind"]
    if k == "flat":
        return "# All\n" + "".join("  - Item %d\n" % i for i in range(gen["n"]))
    if k == "sections":
        out = []
        for j in range(gen["s"]):
            out.append("# Section %d\n" % j)
            out += ["  - Item %d\n" % i for i in range(j * gen["k"], (j + 1) * gen["k"])]
        return "".join(out)
    if k == "deep":
        return "".join("  " * j + "# Level %d\n" % j for j in range(gen["d"])) + "  " * gen["d"] + "- Item 0\n"
    if k == "actions":
        return "# All\n  - Item 0\n"
    raise ValueError(k)


def digest(text):
    import hashlib
    b = text.encode("utf-8")
    return {"sha256": hashlib.sha256(b).hexdigest(), "bytes": len(b)}


def scale_vectors():
    cases = []

    def case(name, gen, small, run, expect, ratio=32):
        c = {"name": name, "op": "scale", "gen": gen, "small": small, "run": run, "expect": expect}
        if ratio:
            c["ratio"] = ratio
        cases.append(c)

    n = 40000
    flat = {"kind": "flat", "n": n}
    case("one section of 40000 entries", flat, {"kind": "flat", "n": n // 8},
         ["validate", "outline", "diff_patch", "diff_edit"],
         {"validate": None, "outline": digest(scale_outline(flat)),
          "diff_patch": {"kind": "patch", "blocks": ["b%d" % (n - 1)]}, "diff_edit": {"kind": "edit"}})
    # Spec 9.1 lets one op cost a walk of the tree, so an edit with many ops
    # may take O(ops x page): no ratio.
    rev = "# All\n" + "".join("  - Item %d\n" % i for i in reversed(range(5000)))
    case("an edit of 4999 moves", {"kind": "flat", "n": 5000}, {"kind": "flat", "n": 625}, ["apply_reverse"],
         {"apply_reverse": digest(rev)}, ratio=None)
    secs = {"kind": "sections", "s": 400, "k": 100}
    case("400 sections of 100 entries", secs, {"kind": "sections", "s": 50, "k": 100},
         ["validate", "outline", "diff_patch", "diff_edit"],
         {"validate": None, "outline": digest(scale_outline(secs)),
          "diff_patch": {"kind": "patch", "blocks": ["b39999"]}, "diff_edit": {"kind": "edit"}})
    sib = {"kind": "sections", "s": 20000, "k": 2}
    case("20000 sibling sections", sib, {"kind": "sections", "s": 2500, "k": 2},
         ["validate", "outline"], {"validate": None, "outline": digest(scale_outline(sib))})
    # Core sets no depth limit; Swift refuses more than 64 levels (spec gap,
    # spec/design/conformance.md section 8), so stay under it.
    deep = {"kind": "deep", "d": 60}
    case("60 nested sections", deep, {"kind": "deep", "d": 8}, ["validate", "outline"],
         {"validate": None, "outline": digest(scale_outline(deep))}, ratio=None)
    acts = {"kind": "actions", "n": 20000}
    case("20000 page actions", acts, {"kind": "actions", "n": 2500}, ["validate", "outline"],
         {"validate": None, "outline": digest(scale_outline(acts))})
    stream = {"kind": "stream", "frames": 20000, "chunk": 7}
    case("20000 frames in chunks of 7 bytes", stream, {"kind": "stream", "frames": 2500, "chunk": 7}, ["sse"],
         {"sse": {"count": 20000, "last": "19999"}})
    big = {"kind": "bigframe", "n": n, "chunk": 65536}
    case("one page frame of 40000 entries", big, {"kind": "bigframe", "n": n // 8, "chunk": 65536}, ["sse"],
         {"sse": {"count": 1, "last": "1"}})
    q = {"kind": "query", "pairs": 50000}
    case("a query of 50000 pairs", q, {"kind": "query", "pairs": 50000 // 8}, ["parse_query"],
         {"parse_query": {"count": 50000, "last": ["a49999", "v49999"]}})
    write("scale", {"name": "scale", "description": "Large generated inputs, with a check that work grows about linearly. See README.", "cases": cases})


def prefetch_vectors():
    def op(id, to, level="block", prefetch="intent", **kw):
        scope = {"level": level}
        for k in ("target", "field", "gesture"):
            if k in kw:
                scope[k] = kw.pop(k)
        a = {"id": id, "kind": "open", "label": id, "scope": scope}
        if to:
            a["to"] = to
        if prefetch is not None:
            a["prefetch"] = prefetch
        a.update(kw)
        return a

    def c(name, expect, actions=None, **kw):
        p = board()
        p["actions"] = actions or []
        p.update(kw)
        return {"name": name, "op": "prefetch_paths", "page": p, "expect": expect}

    items = {p: "intent" for p in ("/item/A", "/item/B", "/item/C")}
    def lv(*paths):
        return {p: "intent" for p in paths}

    # 18 marked actions; the ones that cannot count do not use up the 16.
    many = [op("g", "/g", "gesture", gesture="drag"), op("n", "/n", "page", prefetch=None)]
    many += [op("a%d" % i, "/a/%d" % i, "page") for i in range(18)]

    write("prefetch", {"name": "prefetch", "description": "Which paths may be prefetched and at which level (spec 10.3).", "cases": [
        c("a block action gives one path per block", items, [op("open", "/item/{id}")]),
        c("visible is a level", {p: "visible" for p in items}, [op("open", "/item/{id}", prefetch="visible")]),
        c("absent means no prefetch", {}, [op("open", "/item/{id}", prefetch=None)]),
        c("a boolean means no prefetch", {}, [dict(op("open", "/item/{id}"), prefetch=True)]),
        c("another string means no prefetch", {}, [op("open", "/item/{id}", prefetch="always")]),
        c("a value of another type means no prefetch", {}, [dict(op("open", "/item/{id}"), prefetch={"level": "intent"}),
                                                            dict(op("n", "/n", "page"), prefetch=1)]),
        c("visible wins over intent on a shared path", {p: "visible" for p in items},
          [op("a", "/item/{id}"), op("b", "/item/{id}", prefetch="visible"), op("c", "/item/{id}")]),
        c("a submit never counts", {}, [{"id": "s", "kind": "submit", "label": "S", "to": "/s", "prefetch": "visible", "scope": {"level": "page"}}]),
        c("a dismiss never counts", {}, [{"id": "d", "kind": "dismiss", "label": "D", "to": "/d", "prefetch": "visible", "scope": {"level": "page"}}]),
        c("gesture actions never count", {}, [op("g", "/g/{id}", "gesture", gesture="drag"),
                                              op("h", "/h/{id}", "gesture", gesture="drop")]),
        c("a selector limits the blocks", lv("/item/A", "/item/C"), [op("open", "/item/{id}", target={"class": "c1"})]),
        c("an unknown selector member matches nothing", {}, [op("open", "/item/{id}", target={"color": "red"})]),
        c("another action without it does not veto a shared path", items,
          [op("peek", "/item/{id}", prefetch=None), op("open", "/item/{id}")]),
        c("markup, field and page actions count", lv("/f/A", "/f/B", "/f/C", "/lane/lane%3Adone", "/new"),
          [op("lane", "/lane/{id}", "markup", target="lane:done"),
           op("field", "/f/{id}", "field", field="priority"), op("new", "/new", "page")]),
        c("an action with a missing placeholder gives nothing", {}, [op("m", "/s/{subject}", "page")]),
        c("a region action counts", lv("/d"), [op("d", "/d", "page", region="detail")]),
        c("a path off the server never counts", lv("/ok"),
          [op("a", "//evil.example/x", "page"), op("b", "https://evil.example/", "page"), op("c", "/ok", "page")]),
        c("a template or path over 2048 bytes never counts", lv("/ok"),
          [op("t", "/" + "t" * 2048, "page"), op("v", "/v/{subject}/{subject}", "page"),
           op("ok", "/ok", "page")],
          subject="x" * 2000),
        c("a to over 2048 bytes in UTF-8 does not use one of the 16", lv("/ok"),
          [op("u%d" % i, "/" + "\u00e9" * 1100, "page") for i in range(16)] + [op("ok", "/ok", "page")]),
        c("only the first 16 actions that can count are read", lv(*["/a/%d" % i for i in range(16)]), many),
    ]})


def menu_vectors():
    """The menu page: entries, main entries, keys and which menu a screen has (spec 10.6, 10.4)."""
    def op(id, to, target=None, **kw):
        scope = {"level": "block"}
        if target is not None:
            scope["target"] = target
        a = {"id": id, "kind": "open", "label": id, "scope": scope, "to": to}
        a.update(kw)
        return a

    def mp(actions, blocks=None, **kw):
        blocks = blocks or [card("A", "Alpha", "c1"), card("B", "Beta", "c2"), card("C", "Gamma", "c1")]
        return page("/_menu", blocks, [lane("s:work", "Work", blocks[0]["id"], blocks[-1]["id"])],
                    title="Menu", actions=actions, **kw)

    def e(name, page_, expect):
        return {"name": name, "op": "menu_entries", "page": page_, "expect": expect}

    def m(name, page_, expect):
        return {"name": name, "op": "menu_main", "page": page_, "expect": expect}

    def k(name, page_, expect):
        return {"name": name, "op": "menu_keys", "page": page_, "expect": expect}

    def w(name, shell, page_, expect):
        sh = {"halyard": "2.1", "title": "T"}
        if shell is not None:
            sh["menu"] = shell
        pg = page("/x", [], [])
        if page_ is not None:
            pg["menu"] = page_
        return {"name": name, "op": "menu_of", "shell": sh, "page": pg, "expect": expect}

    def cur(name, paths, path, expect, region=False):
        blocks = [card("e%d" % i, "E%d" % i) for i in range(len(paths))]
        acts = [op("go%d" % i, p_, "e%d" % i, **({"region": "peek"} if region else {})) for i, p_ in enumerate(paths)]
        return {"name": name, "op": "current_entry", "page": mp(acts, blocks=blocks), "path": path, "expect": expect}

    def tm(name, n, expect, same=False):
        blocks = [card("e%d" % i, "E%d" % i) for i in range(n)]
        return {"name": name, "op": "menu_too_many_main", "page": mp([op("go", "/same" if same else "/item/{id}", weight="main")], blocks=blocks),
                "expect": expect}

    E = lambda id, label, path: {"id": id, "label": label, "path": path}
    all3 = [E("A", "Alpha", "/item/A"), E("B", "Beta", "/item/B"), E("C", "Gamma", "/item/C")]
    write("menu", {"name": "menu", "description": "The menu page: its entries, main entries and keys, and the menu of a screen (spec 10.6, 10.4).", "cases": [
        e("one action gives every block an entry", mp([op("go", "/item/{id}")]), all3),
        e("a selector limits the entries", mp([op("go", "/item/{id}", {"class": "c1"})]),
          [E("A", "Alpha", "/item/A"), E("C", "Gamma", "/item/C")]),
        e("the first open action in page order is the entry action", mp([op("one", "/one/{id}", "B"), op("go", "/item/{id}")]),
          [E("A", "Alpha", "/item/A"), E("B", "Beta", "/one/B"), E("C", "Gamma", "/item/C")]),
        e("submit and dismiss actions are skipped", mp([
            {"id": "s", "kind": "submit", "label": "S", "scope": {"level": "block"}},
            {"id": "d", "kind": "dismiss", "label": "D", "to": "/d", "scope": {"level": "block"}},
            op("go", "/item/{id}")]), all3),
        e("page, field and gesture actions are skipped", mp([
            {"id": "p", "kind": "open", "label": "P", "to": "/p", "scope": {"level": "page"}},
            {"id": "f", "kind": "open", "label": "F", "to": "/f/{id}", "scope": {"level": "field", "field": "priority"}},
            op("go", "/item/{id}")]), all3),
        e("an action with a missing placeholder is not offered", mp([op("sub", "/s/{subject}"), op("go", "/item/{id}")]), all3),
        e("a bad path makes no entry and does not fall back", mp([op("bad", "//evil.example/{id}", "B"), op("go", "/item/{id}")]),
          [E("A", "Alpha", "/item/A"), E("C", "Gamma", "/item/C")]),
        e("a block label falls back to its id", mp([op("go", "/item/{id}")], blocks=[{"id": "Z", "type": "entry@1"}]),
          [E("Z", "Z", "/item/Z")]),
        e("no actions, no entries", mp([]), []),
        m("weight main makes a main entry", mp([op("main", "/item/{id}", "B", weight="main"), op("go", "/item/{id}")]), ["B"]),
        m("at most 3, in block order", mp([op("go", "/item/{id}", weight="main")],
          blocks=[card("A", "A"), card("B", "B"), card("C", "C"), card("D", "D")]), ["A", "B", "C"]),
        m("a repeated path is not honoured", mp([op("go", "/same", weight="main")]), ["A"]),
        m("a region or task entry is not main", mp([op("r", "/r/{id}", "A", weight="main", region="peek"),
                                                    op("t", "/t/{id}", "B", weight="main", intent="task"),
                                                    op("go", "/item/{id}", weight="main")]), ["C"]),
        m("weight on another action does not count", mp([op("go", "/item/{id}"), op("more", "/more/{id}", weight="main")]), []),
        m("a bad entry is skipped", mp([op("bad", "/\\x", "A", weight="main"), op("go", "/item/{id}", weight="main")]), ["B", "C"]),
        k("keys map to entry paths", mp([op("a", "/a", "A", key="a"), op("b", "/b", "B", key="2"), op("go", "/item/{id}")]),
          {"a": "/a", "2": "/b"}),
        k("one action key names every entry it opens; the first entry wins", mp([op("go", "/item/{id}", key="g")]), {"g": "/item/A"}),
        k("invalid keys are ignored and do not block later ones", mp([
            op("u", "/u", "A", key="U"), op("l", "/l", "B", key="ab"), op("ok", "/ok", "C", key="u")]), {"u": "/ok"}),
        k("a key on another action does not count", mp([op("go", "/item/{id}"), op("more", "/more/{id}", key="m")]), {}),
        cur("an equal path is current", ["/board", "/board/sub"], "/board/sub?x=1", "e1"),
        cur("the longest prefix wins", ["/s", "/s/eng", "/t"], "/s/eng/board", "e1"),
        cur("a prefix ends at a segment", ["/board"], "/boardroom", None),
        cur("the root entry is current only on the root", ["/", "/a"], "/elsewhere", None),
        cur("the root entry on the root", ["/", "/a"], "/?q=1", "e0"),
        cur("a tie goes to the first", ["/a?x=1", "/a?y=2"], "/a/b", "e0"),
        cur("an entry that opens a region is never current", ["/a"], "/a", None, region=True),
        tm("three main entries are fine", 3, False),
        tm("four main entries are reported", 4, True),
        tm("repeated paths still count", 4, True, same=True),
        w("the page's menu wins", "/_menu", "/s/x/_menu", "/s/x/_menu"),
        w("the shell's menu is the default", "/_menu", None, "/_menu"),
        w("a bad page menu counts as absent", "/_menu", "//evil.example", "/_menu"),
        w("a bad shell menu means no menu", "https://evil.example/", None, None),
        w("no menu", None, None, None),
    ]})


def pair_vectors():
    def b(id, match=None, **kw):
        x = card(id, id)
        if match is not None or kw.get("null"):
            x["match"] = match
        return x

    def m(id, match=None):
        x = {"id": id, "kind": "section@1", "label": id}
        if match is not None:
            x["match"] = match
        return x

    def c(name, old_blocks, new_blocks, same, expect, old_markup=None, new_markup=None):
        return {"name": name, "op": "pair", "page": page("/a", old_blocks, old_markup),
                "new": page("/a" if same else "/b", new_blocks, new_markup), "same": same, "expect": expect}

    k128, k129 = "k" * 128, "k" * 129
    write("pair", {"name": "pair", "description": "Pairing items of an old and a new page by match key and, within one page, by id (match.md).", "cases": [
        c("across pages equal keys pair and equal ids do not",
          [b("A", "ticket:1"), b("B")], [b("X", "ticket:1"), b("B")], False, [["A", "X"]]),
        c("a block pairs with markup",
          [b("A", "ticket:1")], [b("C")], False, [["A", "L"]], new_markup=[m("L", "ticket:1")]),
        c("one page pairs ids in new block order",
          [b("A"), b("B")], [b("B"), b("A")], True, [["B", "B"], ["A", "A"]]),
        c("one page pairs markup by id",
          [b("A")], [b("A")], True, [["A", "A"], ["L", "L"]], old_markup=[m("L")], new_markup=[m("L")]),
        c("one page pairs keys across an id change",
          [b("A", "ticket:1")], [b("Z", "ticket:1")], True, [["A", "Z"]]),
        c("one page does not pair ids when the keys differ",
          [b("A", "ticket:1")], [b("A", "ticket:2")], True, []),
        c("one page does not pair ids when one side has no key",
          [b("A", "ticket:1")], [b("A")], True, []),
        c("an item pairs once, by key first",
          [b("A", "ticket:1")], [b("A"), b("X", "ticket:1")], True, [["A", "X"]]),
        c("a key used twice is ignored",
          [b("A", "ticket:1"), b("B", "ticket:1")], [b("X", "ticket:1")], False, []),
        c("a key used twice on both sides still allows id pairs",
          [b("A", "ticket:1"), b("B", "ticket:1")], [b("A", "ticket:1"), b("B", "ticket:1")], True, [["A", "A"], ["B", "B"]]),
        c("an id pair is refused when the keys differ and one is used twice",
          [b("A", "ticket:1"), b("B", "ticket:1")], [b("A", "ticket:2")], True, []),
        c("an empty key is ignored and blocks id pairing",
          [b("A", "")], [b("A", "")], True, []),
        c("a key of 128 characters pairs and one of 129 does not",
          [b("A", k128), b("B", k129)], [b("X", k128), b("Y", k129)], False, [["A", "X"]]),
        c("a key with a non-ASCII character is ignored",
          [b("A", "caf\u00e9")], [b("X", "caf\u00e9")], False, []),
        c("a key with a control character is ignored",
          [b("A", "a\tb")], [b("X", "a\tb")], False, []),
        c("a number reads as absent",
          [b("A", 5)], [b("A", 5)], True, [["A", "A"]]),
        c("a number never pairs across pages",
          [b("A", 5)], [b("X", 5)], False, []),
        c("null reads as absent",
          [b("A", null=True)], [b("A")], True, [["A", "A"]]),
        c("an invalid page gives no pairs",
          [b("A", "ticket:1"), b("A")], [b("X", "ticket:1")], False, []),
    ]})


def raw_vectors():
    def c(name, kind, raw, expect, currency=""):
        case = {"name": name, "op": "field_raw", "kind": kind, "raw": raw, "currency": currency}
        if expect == "ok":
            expect = {"kind": kind, "raw": raw, "currency": currency if kind == "money" else ""}
        case["expect"] = expect
        return case
    bad = "malformed"
    write("raw", {"name": "raw", "description": "Typed field values: the forms of raw (spec 17).", "cases": [
        c("no kind", "", "", None),
        c("raw without a kind is ignored", "", "2026-12-03", None),
        c("empty raw is no raw value", "date", "", None),
        c("empty raw money without currency", "money", "", None),
        c("date", "date", "2026-12-03", "ok"),
        c("date leap day", "date", "2024-02-29", "ok"),
        c("date leap day in 2000", "date", "2000-02-29", "ok"),
        c("date year 0000", "date", "0000-01-01", "ok"),
        c("date no leap day in 1900", "date", "1900-02-29", bad),
        c("date no leap day in 2026", "date", "2026-02-29", bad),
        c("date February 30", "date", "2026-02-30", bad),
        c("date April 31", "date", "2026-04-31", bad),
        c("date month 13", "date", "2026-13-01", bad),
        c("date month 00", "date", "2026-00-10", bad),
        c("date day 00", "date", "2026-01-00", bad),
        c("date short", "date", "2026-1-3", bad),
        c("date with a time is not a date", "date", "2026-12-03T00:00:00Z", bad),
        c("date five-digit year", "date", "12026-12-03", bad),
        c("date with spaces", "date", " 2026-12-03", bad),
        c("instant UTC", "instant", "2026-12-03T14:00:00Z", "ok"),
        c("instant offset", "instant", "2026-12-03T14:00:00+01:00", "ok"),
        c("instant negative offset", "instant", "2026-12-03T14:00:00-05:30", "ok"),
        c("instant fraction", "instant", "2026-12-03T14:00:00.5Z", "ok"),
        c("instant nine-digit fraction", "instant", "2026-12-03T14:00:00.123456789Z", "ok"),
        c("instant ten-digit fraction", "instant", "2026-12-03T14:00:00.1234567890Z", bad),
        c("instant empty fraction", "instant", "2026-12-03T14:00:00.Z", bad),
        c("instant lower case t", "instant", "2026-12-03t14:00:00Z", bad),
        c("instant lower case z", "instant", "2026-12-03T14:00:00z", bad),
        c("instant space separator", "instant", "2026-12-03 14:00:00Z", bad),
        c("instant without offset", "instant", "2026-12-03T14:00:00", bad),
        c("instant without seconds", "instant", "2026-12-03T14:00Z", bad),
        c("instant leap second", "instant", "2016-12-31T23:59:60Z", bad),
        c("instant hour 24", "instant", "2026-12-03T24:00:00Z", bad),
        c("instant minute 60", "instant", "2026-12-03T14:60:00Z", bad),
        c("instant offset -00:00", "instant", "2026-12-03T14:00:00-00:00", bad),
        c("instant offset +00:00", "instant", "2026-12-03T14:00:00+00:00", "ok"),
        c("instant offset hour 24", "instant", "2026-12-03T14:00:00+24:00", bad),
        c("instant offset minute 60", "instant", "2026-12-03T14:00:00+01:60", bad),
        c("instant offset without colon", "instant", "2026-12-03T14:00:00+0100", bad),
        c("instant bad date", "instant", "2026-02-30T14:00:00Z", bad),
        c("instant date only", "instant", "2026-12-03", bad),
        c("number zero", "number", "0", "ok"),
        c("number integer", "number", "42", "ok"),
        c("number negative decimal", "number", "-12.50", "ok"),
        c("number zero decimal", "number", "0.5", "ok"),
        c("number negative fraction", "number", "-0.5", "ok"),
        c("number leading zero", "number", "007", bad),
        c("number negative zero", "number", "-0", bad),
        c("number negative zero decimal", "number", "-0.00", bad),
        c("number no integer part", "number", ".5", bad),
        c("number no fraction digits", "number", "5.", bad),
        c("number plus sign", "number", "+5", bad),
        c("number exponent", "number", "1e3", bad),
        c("number comma", "number", "1,5", bad),
        c("number spaces", "number", " 5", bad),
        c("number 64 characters", "number", "1" * 64, "ok"),
        c("number 65 characters", "number", "1" * 65, bad),
        c("number with a currency ignores it", "number", "5", "ok", currency="EUR"),
        c("money", "money", "12.50", "ok", currency="EUR"),
        c("money negative", "money", "-3", "ok", currency="USD"),
        c("money list code not checked", "money", "1", "ok", currency="XYZ"),
        c("money without currency", "money", "12.50", bad),
        c("money lower case currency", "money", "12.50", bad, currency="eur"),
        c("money two-letter currency", "money", "12.50", bad, currency="EU"),
        c("money four-letter currency", "money", "12.50", bad, currency="EURO"),
        c("money bad number", "money", "12,50", bad, currency="EUR"),
        c("unknown kind is no raw value", "duration", "PT1H", None),
    ]})


def form_action_vectors():
    """Form actions name their form; the scope only places them (spec 6.5)."""
    I = lambda name, type="text", **kw: inp("f:new", name, type, **kw)
    blocks = [I("title", required=True), I("due", "date"), card("hint", "Hint")]
    markup = [{"id": "f:new", "kind": "halyard.form@1", "label": "New ticket", "start": "f:new/title", "end": "f:new/due",
               "v": {"title": "t1"}},
              {"id": "side", "kind": "x.aside@1", "label": "Actions", "start": "hint", "end": "hint"},
              {"id": "bare", "kind": "x.aside@1", "at": "hint"}]
    A = lambda id, scope, **kw: dict({"id": id, "kind": "submit", "label": id, "scope": scope}, **kw)
    side = {"level": "markup", "target": "side"}
    on_form = {"level": "markup", "target": "f:new"}
    acts = [
        A("create", side, form="f:new", weight="main", touches=["title"]),
        A("draft", {"level": "page"}, form="f:new"),
        A("plain", on_form),
        A("cancel", side, kind="dismiss"),
        A("row", {"level": "block"}, form="f:new"),
        A("field", {"level": "field", "field": "x"}, form="f:new"),
        A("dangling", side, form="f:none"),
        A("notform", side, form="side"),
        A("hidden", {"level": "markup", "target": "bare"}, form="f:new"),
        A("drag", {"level": "gesture", "gesture": "drag"}, form="f:new"),
        A("drop", {"level": "gesture", "gesture": "drop", "target": "side"}, form="f:new"),
        {"id": "find", "kind": "open", "label": "Find", "form": "f:new", "to": "/find", "scope": {"level": "page"}},
    ]
    p = page("/new", blocks, markup)
    p["actions"] = acts
    p["classes"] = {"c": {"actions": ["row", "drag", "drop"], "drop": ["*"]}}
    p["blocks"][2]["class"] = "c"
    def variant(keep, **changes):
        q = copy.deepcopy(p)
        q["actions"] = [dict(a, **changes.get(a["id"], {})) for a in q["actions"] if a["id"] in keep]
        return q
    fa = lambda name, expect, pg=p: {"name": name, "op": "form_actions", "page": pg, "id": "f:new", "expect": expect}
    fe = lambda name, expect, pg=p: {"name": name, "op": "form_enter", "page": pg, "id": "f:new", "expect": expect}
    sub = lambda action, subject, values=None, **kw: dict({"path": "/new", "position": "p1", "action": action,
                                                         "subject": subject}, **({"values": values} if values is not None else {}), **kw)
    k = lambda name, s, expect: {"name": name, "op": "check", "page": p, "submit": s, "expect": expect}
    write("form-actions", {"name": "form-actions", "description": "Form actions: form names the form, scope places the action (spec 6.5).", "cases": [
        fa("the form's actions, wherever drawn", ["create", "draft", "find"]),
        {"name": "an aside draws a form action", "op": "markup_actions", "page": p, "id": "side",
         "expect": ["create", "cancel"]},
        {"name": "a scope on the form without form is a plain markup action", "op": "markup_actions", "page": p,
         "id": "f:new", "expect": ["plain"]},
        {"name": "a page form action is a page action", "op": "page_actions", "page": p, "expect": ["draft", "find"]},
        {"name": "a block-level or gesture form action is not offered", "op": "block_actions", "page": p, "id": "hint", "expect": []},
        {"name": "a drop form action has no targets", "op": "drop_targets", "page": p, "id": "hint", "action": "drop", "expect": []},
        {"name": "layout markup carries no form action", "op": "markup_actions", "page": p, "id": "bare", "expect": []},
        fa("a field-level form action is not a form action", ["create", "draft", "find"]),
        fe("enter runs the one main action", "create"),
        fe("enter runs the only action", "draft", variant(["draft", "plain", "cancel"])),
        fe("enter runs nothing with two actions and no main", None, variant(["create", "draft"], create={"weight": "other"})),
        fe("enter keeps in an autosave form", None,
           variant(["create", "draft"], draft={"commit": "change"})),
        {"name": "a page query form opens", "op": "query", "page": p, "action": "find", "values": {"title": "x"},
         "expect": "/find?title=x"},
        {"name": "the preconditions come from the form", "op": "preconditions", "page": p, "id": "f:new",
         "action": "create", "expect": {"title": "t1"}},
        k("an aside action submits with the form as subject", sub("create", "f:new", {"title": "a", "due": ""}), {"action": "create"}),
        k("a page form action submits with the form as subject", sub("draft", "f:new", {"title": "a"}), {"action": "draft"}),
        k("the aside is not the subject", sub("create", "side", {"title": "a"}),
          {"code": "unknown_action", "subject": "side"}),
        k("a page form action without subject is unknown", sub("draft", "", {"title": "a"}),
          {"code": "unknown_action"}),
        k("a plain action on the form takes no form values", sub("plain", "f:new"), {"action": "plain"}),
        k("a value that is no input is refused", sub("create", "f:new", {"title": "a", "x/y": "1"}),
          {"code": "invalid", "path": "/values/x~1y", "subject": "f:new"}),
        k("a dangling form is unknown", sub("dangling", "f:none", {}), {"code": "unknown_action", "subject": "f:none"}),
    ]})


def autosave_vectors():
    """Autosave forms (spec 6.5.4)."""
    I = lambda name, type="text", **kw: inp("f:task", name, type, **kw)
    blocks = [I("title", value="Fix login", required=True), I("status", "choice", value="open",
              choices=[{"value": "open", "label": "Open"}, {"value": "done", "label": "Done"}]),
              I("tags", "multichoice", values=["a"]), I("urgent", "boolean"),
              I("note", "longtext"), I("id", value="T-1", readonly=True)]
    markup = [{"id": "f:task", "kind": "halyard.form@1", "label": "Task", "start": "f:task/title", "end": "f:task/id",
               "v": {"title": "t1", "status": "s1", "tags": "g1", "urgent": "u1", "other": "o1"}}]
    save = {"id": "save", "kind": "submit", "label": "Save", "commit": "change",
            "touches": ["title", "status", "tags", "urgent", "note", "other"], "form": "f:task",
            "scope": {"level": "markup", "target": "f:task"}}
    button = {"id": "delete", "kind": "submit", "label": "Delete", "weight": "danger", "form": "f:task",
              "scope": {"level": "markup", "target": "f:task"}}
    p = page("/t/1", blocks, markup)
    p["actions"] = [button, save]
    def variant(actions=None, extra=None):
        q = copy.deepcopy(p)
        if actions is not None:
            q["actions"] = actions
        if extra:
            q["blocks"].append(extra)
            q["markup"][0]["end"] = extra["id"]
        return q
    c = lambda name, input, kept, expect, pg=p, **kw: dict({"name": name, "op": "commit", "page": pg, "id": "f:task",
                                                           "input": input, "kept": kept, "expect": expect}, **kw)
    ok = lambda values, pre: {"action": "save", "values": values, "preconditions": pre}

    def k(name, action, values, expect, pg=p):
        sub = {"path": "/t/1", "position": "p1", "action": action, "subject": "f:task"}
        if values is not None:
            sub["values"] = values
        return {"name": name, "op": "check", "page": pg, "submit": sub, "expect": expect}
    write("autosave", {"name": "autosave", "description": "Autosave forms (spec 6.5.4).", "cases": [
        {"name": "an autosave action is a form action", "op": "markup_actions", "page": p, "id": "f:task",
         "expect": ["delete", "save"]},
        c("a pick sends that input only", "status", "done", ok({"status": "done"}, {"status": "s1"})),
        c("text sends that input only", "title", "Fix logout", ok({"title": "Fix logout"}, {"title": "t1"})),
        c("a boolean sends a bool", "urgent", True, ok({"urgent": True}, {"urgent": "u1"})),
        c("a multichoice sends a list", "tags", ["a", "b"], ok({"tags": ["a", "b"]}, {"tags": "g1"})),
        c("an input without a token sends no precondition", "note", "x", ok({"note": "x"}, {})),
        c("an input not in touches sends no precondition", "status", "done", ok({"status": "done"}, {}),
          pg=variant([button, dict(save, touches=["title"])])),
        c("a value equal to the page sends nothing", "status", "open", "unchanged"),
        c("an unchecked boolean equal to the page sends nothing", "urgent", False, "unchanged"),
        c("a revert to the page value differs from a pending change", "status", "open",
          ok({"status": "open"}, {"status": "s1"}), effective="done"),
        c("a value equal to a pending change sends nothing", "status", "done", "unchanged", effective="done"),
        c("a readonly input is not sent", "id", "T-2", None),
        c("an unknown name is not sent", "nope", "x", None),
        c("a required input with no value", "title", "", "required"),
        c("a wrong shape is refused", "urgent", "true", None),
        c("another commit value is a button", "status", "done", None,
          pg=variant([button, dict(save, commit="blur")])),
        c("two autosave actions are buttons", "status", "done", None,
          pg=variant([button, save, dict(save, id="again")])),
        c("an autosave action with confirm is a button", "status", "done", None,
          pg=variant([button, dict(save, confirm="Sure?")])),
        c("a file input makes it a button", "status", "done", None, pg=variant(extra=inp("f:task", "doc", "file"))),
        k("the server takes one input", "save", {"status": "done"}, {"action": "save"}),
        k("the server takes the whole form of an old client", "save",
          {"title": "Fix login", "status": "done", "tags": ["a"], "urgent": False, "note": "", "id": "T-1"},
          {"action": "save"}),
        k("the server refuses no input", "save", None, {"code": "invalid", "subject": "f:task"}),
        k("the server refuses an unknown name", "save", {"status": "done", "a/b": "x"},
          {"code": "invalid", "path": "/values/a~1b", "subject": "f:task"}),
        k("the server names the first unknown name", "save", {"zz": "x", "b": "y"},
          {"code": "invalid", "path": "/values/b", "subject": "f:task"}),
        k("a button of the same form sends the whole form", "delete", {"title": "x", "status": "done"},
          {"action": "delete"}),
        k("a button refuses a name that is no input", "delete", {"title": "x", "zz": "y"},
          {"code": "invalid", "path": "/values/zz", "subject": "f:task"}),
        c("an autosave action scoped to the page", "status", "done", ok({"status": "done"}, {"status": "s1"}),
          pg=variant([button, dict(save, scope={"level": "page"})])),
    ]})


def marks_vectors():
    text = "The token expires after one hour. The token is signed."  # 54 code points
    def page(blocks=None, actions=None, classes=None, extra=None):
        p = {"halyard": "2.0", "path": "/doc", "title": "Doc", "position": "p1",
             "blocks": blocks, "actions": actions or [], "classes": classes or {}}
        if extra: p.update(extra)
        return p
    def blk(id, marks, text=text, cls=None, typ="halyard.entry@1"):
        b = {"id": id, "type": typ, "label": id, "props": {"text": text} if text is not None else {}}
        if marks is not None: b["marks"] = marks
        if cls: b["class"] = cls
        return b
    M = lambda id, s, e, label="Comment", **kw: dict({"id": id, "start": s, "end": e, "label": label}, **kw)
    actions = [
        {"id": "open-thread", "kind": "open", "label": "Open thread", "scope": {"level": "mark"}, "to": "/threads/{id}", "prefetch": "intent"},
        {"id": "open-prop", "kind": "open", "label": "Open by prop", "scope": {"level": "mark"}, "to": "/x/{props.text}"},
        {"id": "resolve", "kind": "submit", "label": "Resolve", "scope": {"level": "mark"}, "submit": True},
        {"id": "resolve-b", "kind": "submit", "label": "Resolve B only", "scope": {"level": "mark", "target": "B"}, "submit": True},
        {"id": "comment", "kind": "submit", "label": "Comment", "scope": {"level": "gesture", "gesture": "quote"}, "submit": True},
        {"id": "comment-open", "kind": "open", "label": "Comment (open)", "scope": {"level": "gesture", "gesture": "quote"}, "to": "/new"},
        {"id": "close", "kind": "submit", "label": "Close", "scope": {"level": "block"}, "submit": True, "optimistic": "set"},
    ]
    classes = {"blk": {"actions": ["comment", "comment-open", "resolve", "close"]}, "own": {"actions": ["resolve", "resolve-b"]}}
    main = page([
        blk("A", [M("c1", 4, 9, "Ann: which token?", **{"class": "own"}), M("c2", 0, 33, "Bob"), M("c3", 4, 9, "No class")], cls="blk"),
        blk("B", [M("c4", 34, 54, "Cy", **{"class": "own"})], cls="blk"),
        blk("C", None),
    ], actions, classes)
    cases = []
    def case(name, op, expect, **kw):
        c = {"name": name, "op": op}; c.update(kw); c["expect"] = expect; cases.append(c)

    # marks op
    case("kept marks, in order", "marks", [
        {"id": "c1", "start": 4, "end": 9, "label": "Ann: which token?", "class": "own"},
        {"id": "c2", "start": 0, "end": 33, "label": "Bob"},
        {"id": "c3", "start": 4, "end": 9, "label": "No class"}], page=main, id="A")
    case("no marks", "marks", [], page=main, id="C")
    bad = page([blk("A", [
        M("ok", 0, 3), "not an object", {"start": 0, "end": 3, "label": "x"}, M("", 0, 3), M(7, 0, 3),
        M("s", "0", 3), M("f", 0.5, 3), M("neg", -1, 3), M("eq", 3, 3), M("rev", 5, 3), M("past", 50, 55),
        M("end", 50, 54), M("nolabel", 0, 3, None), M("emptylabel", 0, 3, ""), M("numlabel", 0, 3, 5),
        M("longlabel", 0, 3, "x" * 257), M("label256", 0, 3, "x" * 256), M("badclass", 0, 3, **{"class": 5}),
        M("intfloat", 1.0, 2.0)])])
    for m in bad["blocks"][0]["marks"]:
        if isinstance(m, dict) and m.get("label") is None and "label" in m: del m["label"]
    case("ignored marks", "marks", [
        {"id": "ok", "start": 0, "end": 3, "label": "Comment"},
        {"id": "end", "start": 50, "end": 54, "label": "Comment"},
        {"id": "label256", "start": 0, "end": 3, "label": "x" * 256},
        {"id": "intfloat", "start": 1, "end": 2, "label": "Comment"}], page=bad, id="A")
    astral = page([blk("A", [M("e", 1, 2, "Emoji"), M("e2", 2, 3, "After")], text="a😀b")])
    case("offsets count code points", "marks", [
        {"id": "e", "start": 1, "end": 2, "label": "Emoji"}, {"id": "e2", "start": 2, "end": 3, "label": "After"}], page=astral, id="A")
    case("a mark past the last code point", "marks", [], page=page([blk("A", [M("e", 0, 4)], text="a😀b")]), id="A")
    case("text not a string", "marks", [], page=page([blk("A", [M("e", 0, 1)], text=None)]), id="A")
    case("text a number", "marks", [], page=page([dict(blk("A", [M("e", 0, 1)]), props={"text": 5})]), id="A")
    case("marks not a list", "marks", [], page=page([dict(blk("A", None), marks={"id": "e"})]), id="A")
    many = [M("m%d" % i, 0, 1) for i in range(257)]
    many[0] = M("m0", 0, 99)  # ignored, still counts toward 256
    case("only the first 256 entries", "marks", [{"id": "m%d" % i, "start": 0, "end": 1, "label": "Comment"} for i in range(1, 256)],
         page=page([blk("A", many)]), id="A")
    # validate
    case("valid with marks", "validate", None, page=main)
    case("mark id equals a block id", "validate", "duplicate_id", page=page([blk("A", [M("B", 0, 1)]), blk("B", None)]))
    case("mark id equals a markup id", "validate", "duplicate_id",
         page=page([blk("A", [M("s", 0, 1)])], extra={"markup": [{"id": "s", "kind": "halyard.section@1", "label": "S", "start": "A", "end": "A"}]}))
    case("two marks share an id", "validate", "duplicate_id", page=page([blk("A", [M("m", 0, 1)]), blk("B", [M("m", 2, 3)])]))
    case("an ignored mark still counts", "validate", "duplicate_id", page=page([blk("A", [M("m", 0, 1), M("m", 9, 1)])]))
    case("an ignored mark without text still counts", "validate", "duplicate_id", page=page([blk("A", [M("A", 0, 1)], text=None)]))
    case("a non-string mark id does not count", "validate", None, page=page([blk("A", [M(5, 0, 1), M(5, 0, 1)])]))
    # mark_actions
    case("open needs no class; submit needs the mark's class", "mark_actions", ["open-thread", "resolve"], page=main, id="c1")
    case("a mark without a class has no submit", "mark_actions", ["open-thread"], page=main, id="c2")
    case("the block's class does not count", "mark_actions", ["open-thread"], page=main, id="c3")
    case("target matches the mark's block", "mark_actions", ["open-thread", "resolve", "resolve-b"], page=main, id="c4")
    case("an ignored mark has no actions", "mark_actions", [], page=bad, id="rev")
    case("a block id is not a mark", "mark_actions", [], page=main, id="A")
    case("mark actions are not block actions", "block_actions", ["comment", "close"], page=main, id="A")
    case("no quote twin without the class", "block_actions", [], page=main, id="C")
    # fill
    case("{id} is the mark id", "fill", "/threads/c1", page=main, action="open-thread", subject="c1", target="")
    case("a mark has no props", "fill", None, page=main, action="open-prop", subject="c1", target="")
    # prefetch
    case("mark actions give one path per kept mark", "prefetch_paths",
         {"/threads/c1": "intent", "/threads/c2": "intent", "/threads/c3": "intent", "/threads/c4": "intent"}, page=main)
    # check
    sub = lambda action, subject, **kw: dict({"path": "/doc", "position": "p1", "action": action, "subject": subject}, **kw)
    case("a submit on a mark", "check", {"action": "resolve"}, page=main, submit=sub("resolve", "c1"))
    case("a mark submit the mark's class does not list", "check", {"code": "unknown_action", "subject": "c2"}, page=main, submit=sub("resolve", "c2"))
    case("a mark action on a block", "check", {"code": "unknown_action", "subject": "A"}, page=main, submit=sub("resolve", "A"))
    q = {"quote": "token", "prefix": "The ", "suffix": " expires after one hour"[:32]}
    case("a quote", "check", {"action": "comment"}, page=main, submit=sub("comment", "A", values=q))
    case("a quote twin without values", "check", {"action": "comment"}, page=main, submit=sub("comment", "A"))
    case("a quote of kind open is no action", "check", {"code": "unknown_action", "subject": "A"}, page=main, submit=sub("comment-open", "A"))
    case("a quote without a class", "check", {"code": "unknown_action", "subject": "C"}, page=main, submit=sub("comment", "C", values=q))
    case("an empty quote", "check", {"code": "invalid", "subject": "A", "path": "/values/quote"}, page=main, submit=sub("comment", "A", values={"quote": ""}))
    case("a quote of 1000 code points", "check", {"action": "comment"}, page=main, submit=sub("comment", "A", values={"quote": "😀" * 1000}))
    case("a quote of 1001 code points", "check", {"code": "invalid", "subject": "A", "path": "/values/quote"}, page=main, submit=sub("comment", "A", values={"quote": "x" * 1001}))
    case("a quote that is not a string", "check", {"code": "invalid", "subject": "A", "path": "/values/quote"}, page=main, submit=sub("comment", "A", values={"quote": 5}))
    case("values without a quote", "check", {"code": "invalid", "subject": "A", "path": "/values/quote"}, page=main, submit=sub("comment", "A", values={"prefix": "x"}))
    case("a prefix of 33 code points", "check", {"code": "invalid", "subject": "A", "path": "/values/prefix"}, page=main, submit=sub("comment", "A", values={"quote": "x", "prefix": "y" * 33}))
    case("a suffix that is not a string", "check", {"code": "invalid", "subject": "A", "path": "/values/suffix"}, page=main, submit=sub("comment", "A", values={"quote": "x", "suffix": None}))
    case("other values are the type's", "check", {"action": "comment"}, page=main, submit=sub("comment", "A", values={"quote": "x", "part": "2"}))
    # hostile text is data: marks and quotes keep it as sent
    odd = "a\u2028b\u0085c\u001b[31m**d**<b>e</b>"
    oddp = page([blk("A", [M("o", 0, 3, odd)], text=odd)])
    case("odd characters in a label and text stay as sent", "marks", [{"id": "o", "start": 0, "end": 3, "label": odd}], page=oddp, id="A")
    case("odd characters in a quote", "check", {"action": "comment"}, page=main,
         submit=sub("comment", "A", values={"quote": odd, "prefix": "\u2028\u0085", "suffix": "\u001b"}))
    # optimistic
    qset = copy.deepcopy(main)
    qset["actions"][4]["optimistic"] = "set"
    qset["actions"][2]["optimistic"] = "set"
    case("a quote has no optimistic change", "optimistic", None, page=qset, submit=sub("comment", "A", values={"quote": "token"}))
    case("a mark action has no optimistic change", "optimistic", None, page=qset, submit=sub("resolve", "c1", values={"status": "done"}))
    # outline ignores marks
    case("the outline ignores marks", "outline", "- C\n  > %s\n" % text, page=page([blk("C", [M("m", 0, 3)])]))
    write("marks", {"name": "marks", "description": "Marks, mark actions and the quote gesture (spec 3.1, 6.2 to 6.4, 6.7).", "cases": cases})


def facts_vectors():
    def fp(facts, actions=None, **kw):
        p = page("/vwr-12", [card("A", "Alpha")], [], title="Personeelsadministratie", subject="vwr-12", **kw)
        p["halyard"] = "2.1"
        if facts is not None:
            p["facts"] = facts
        if actions:
            p["actions"] = actions
        return p

    def ft(label, value, tone="neutral", action="", kind="", raw="", currency=""):
        """A fact as a client keeps it: every member, defaults included."""
        return {"label": label, "value": value, "kind": kind, "raw": raw, "currency": currency,
                "tone": tone, "action": action}

    def kept(facts, problems=None):
        return {"facts": facts, "problems": problems or []}

    status = {"id": "status", "kind": "open", "label": "Status wijzigen", "to": "/vwr-12/status",
              "scope": {"level": "page"}}
    archive = {"id": "archive", "kind": "submit", "label": "Archive", "scope": {"level": "block"}, "submit": True}
    main_facts = [
        {"label": "Status", "value": "In review", "tone": "waiting", "action": "status"},
        {"label": "Deadline", "value": "3 dec. 2026", "kind": "date", "raw": "2026-12-03"},
    ]
    main = fp(main_facts, [status])
    main_kept = [ft("Status", "In review", tone="waiting", action="status"),
                 ft("Deadline", "3 dec. 2026", kind="date", raw="2026-12-03")]
    linked = copy.deepcopy(main)
    linked["blocks"].append(card("B", "Beta"))
    linked["links"] = [{"id": "l1", "kind": "related@1", "from": "A", "to": "B"}]
    linked["warnings"] = [{"code": "invalid", "detail": "Check this"}]
    five = [{"label": "F%d" % i, "value": "v"} for i in range(5)]
    long_text = [{"label": "Note", "value": "x" * 116}]  # 4 + 116 = 120
    over_text = [{"label": "Note", "value": "x" * 117}]
    astral = [{"label": "Mood", "value": "😀" * 116}]  # code points, not bytes or UTF-16 units
    ten = [{"label": "L" * 300, "value": "V" * 300}] + [{"label": "F%d" % i, "value": "v"} for i in range(1, 10)]
    ten_kept = [ft("L" * 256, "V" * 256)] + [ft("F%d" % i, "v") for i in range(1, 8)]
    bad = [
        {"label": "Empty", "value": ""},
        {"label": "No value"},
        {"value": "No label"},
        {"label": 5, "value": "x"},
        "junk",
        {"label": "Kept", "value": "yes"},
    ]
    odd = [{"label": "St\u202eatus", "value": "In\u0007review\u2066x\u200f"},
           {"label": "Esc", "value": "\u001b[31mred\u001b[0m\nline"}]
    case = lambda name, p, expect: {"name": name, "op": "facts", "page": p, "expect": expect}
    outline = lambda name, p, expect: {"name": name, "op": "outline", "page": p, "expect": expect}
    cases = [
        case("a page with facts", main, kept(main_kept)),
        case("no facts", fp(None), kept([])),
        case("facts that are not a list read as absent", fp({"label": "Status", "value": "x"}), kept([])),
        case("five facts are over the budget and all shown", fp(five), kept(
            [ft("F%d" % i, "v") for i in range(5)], [{"path": "/facts", "code": "budget"}])),
        case("120 code points are within the budget", fp(long_text), kept([ft("Note", "x" * 116)])),
        case("121 code points are over the budget", fp(over_text), kept(
            [ft("Note", "x" * 117)], [{"path": "/facts", "code": "budget"}])),
        case("the budget counts code points", fp(astral), kept([ft("Mood", "😀" * 116)])),
        case("over the client cap: 8 facts of 256 code points", fp(ten), kept(ten_kept, [
            {"path": "/facts", "code": "budget"}, {"path": "/facts", "code": "cut"},
            {"path": "/facts/0/label", "code": "cut"}, {"path": "/facts/0/value", "code": "cut"}])),
        case("an action that names no page action", fp([
            {"label": "A", "value": "page action", "action": "status"},
            {"label": "B", "value": "missing", "action": "nope"},
            {"label": "C", "value": "block action", "action": "archive"},
            {"label": "D", "value": "not a string", "action": 7}], [status, archive]), kept(
            [ft("A", "page action", action="status"), ft("B", "missing"), ft("C", "block action"),
             ft("D", "not a string")],
            [{"path": "/facts/1/action", "code": "value"}, {"path": "/facts/2/action", "code": "value"},
             {"path": "/facts/3/action", "code": "type"}])),
        case("facts that do not decode or have an empty value are dropped", fp(bad), kept(
            [ft("Kept", "yes")], [
                {"path": "/facts/0/value", "code": "value"},
                {"path": "/facts/1/value", "code": "missing"},
                {"path": "/facts/2/label", "code": "missing"},
                {"path": "/facts/3/label", "code": "type"},
                {"path": "/facts/4", "code": "type"}])),
        case("a value that cleans to blank is dropped", fp([
            {"label": "Mark", "value": "\u200f"}, {"label": "Blank", "value": " \t\u3000"},
            {"label": "", "value": "no label"}]), kept(
            [ft("", "no label")],
            [{"path": "/facts/0/value", "code": "value"}, {"path": "/facts/1/value", "code": "value"}])),
        case("the client budget counts kept facts", fp(five[:4] + ["junk"]), kept(
            [ft("F%d" % i, "v") for i in range(4)], [{"path": "/facts/4", "code": "type"}])),
        case("an empty tone is reported", fp([{"label": "Status", "value": "Open", "tone": ""}]), kept(
            [ft("Status", "Open")], [{"path": "/facts/0/tone", "code": "value"}])),
        case("an unknown tone reads as neutral", fp([{"label": "Status", "value": "Hot", "tone": "purple"},
                                                    {"label": "Level", "value": "High", "tone": 3}]), kept(
            [ft("Status", "Hot"), ft("Level", "High")],
            [{"path": "/facts/0/tone", "code": "value"}, {"path": "/facts/1/tone", "code": "type"}])),
        case("kind, raw and currency follow halyard.field", fp([
            {"label": "Cost", "value": "€ 12.50", "kind": "money", "raw": "12.50", "currency": "EUR"},
            {"label": "Span", "value": "1h", "kind": "duration", "raw": "PT1H"}]), kept(
            [ft("Cost", "€ 12.50", kind="money", raw="12.50", currency="EUR"), ft("Span", "1h", raw="PT1H")],
            [{"path": "/facts/1/kind", "code": "value"}])),
        case("control and bidi characters become spaces", fp(odd), kept(
            [ft("St atus", "In review x "), ft("Esc", " [31mred [0m line")])),
        outline("the outline prints facts after links and before warnings", linked,
                "- Alpha\n- Beta\nlink related: Alpha -> Beta\nfact Status: In review\nfact Deadline: 3 dec. 2026\n"
                "warning invalid: Check this\n"),
        outline("the outline prints the facts a client keeps", fp(bad + odd),
                "- Alpha\nfact Kept: yes\nfact St atus: In review x \nfact Esc:  [31mred [0m line\n"),
        outline("the outline cuts facts", fp(ten),
                "- Alpha\n" + "".join("fact %s: %s\n" % (f["label"], f["value"]) for f in ten_kept)),
    ]

    def after(fn):
        x = copy.deepcopy(main)
        fn(x)
        x["position"] = "p2"
        return x

    d = lambda name, new, expect: {"name": name, "op": "diff", "page": main, "new": new, "expect": expect}
    alpha2 = dict(card("A", "Alpha 2"))
    cases += [
        d("a block change is a patch", after(lambda x: x["blocks"].__setitem__(0, alpha2)),
          {"kind": "patch", "blocks": ["A"], "markup": [], "classes": []}),
        d("a facts change is a page", after(lambda x: x["facts"][0].update(value="Approved", tone="success")),
          {"kind": "page"}),
        d("added facts are a page", after(lambda x: x["facts"].append({"label": "Owner", "value": "Ann"})),
          {"kind": "page"}),
        d("removed facts are a page", after(lambda x: x.pop("facts")), {"kind": "page"}),
        d("a facts change with a block change is a page", after(
            lambda x: (x["facts"].pop(), x["blocks"].__setitem__(0, alpha2))), {"kind": "page"}),
        d("a title change is a page", after(lambda x: x.__setitem__("title", "Other")), {"kind": "page"}),
        d("an actions change is a page", after(lambda x: x["actions"][0].__setitem__("label", "Wijzig")),
          {"kind": "page"}),
        d("a subject change is a page", after(lambda x: x.__setitem__("subject", "vwr-13")), {"kind": "page"}),
        dict(d("a facts change is a page, also with edit@1", after(lambda x: x["facts"][0].update(value="Approved")),
               {"kind": "page"}), edit=True),
    ]
    write("facts", {"name": "facts", "description": "Page facts: tolerant reading, the client cap, the server budget, "
                    "the outline and frames (spec 2.2, 9, 13, 17, 19).", "cases": cases})


if __name__ == "__main__":
    import sys
    if sys.argv[1:]:
        for n in sys.argv[1:]:
            globals()[n + "_vectors"]()
        sys.exit(0)
    raw_vectors()
    caps_vectors()
    decode_vectors()
    decor_vectors()
    fallback_vectors()
    pending_vectors()
    sse_vectors()
    stream_vectors()
    nav_vectors()
    menu_vectors()
    regions_vectors()
    check_vectors()
    caps_fallback_vectors()
    relation_vectors()
    tree_vectors()
    validate_vectors()
    outline_vectors()
    actions_vectors()
    fill_vectors()
    query_vectors()
    frame_vectors()
    optimistic_vectors()
    order_vectors()
    pair_vectors()
    prefetch_vectors()
    robust_vectors()
    scale_vectors()
    autosave_vectors()
    form_action_vectors()
    marks_vectors()
    facts_vectors()
    print("wrote", sorted(os.listdir(OUT)))
