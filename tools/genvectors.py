#!/usr/bin/env python3
"""Writes spec/vectors/*.json.

The expectations here are written by hand from the spec. This script only
saves typing: it builds the pages and copies them. It does not implement the
algorithms it tests. Run: python3 tools/genvectors.py
"""
import copy
import json
import os

OUT = os.path.join(os.path.dirname(__file__), "..", "spec", "vectors")


def card(id, title, cls=None, fields=None, text=None, v=None):
    b = {"id": id, "type": "card", "props": {"title": title}}
    if fields:
        b["props"]["fields"] = [{"field": f, "label": l, "value": val} for f, l, val in fields]
    if text:
        b["props"]["text"] = text
    if cls:
        b["class"] = cls
    if v:
        b["v"] = v
    return b


def lane(id, title, start=None, end=None, at=None, parent=None):
    m = {"id": id, "kind": "lane", "axis": "column", "props": {"title": title}}
    if parent:
        m["parent"] = parent
    if start:
        m["start"], m["end"] = start, end or start
    if at:
        m["at"] = at
    return m


def page(path, blocks, markup, **kw):
    p = {"halyard": "1.0", "path": path, "title": kw.pop("title", "Board"), "position": "p1",
         "blocks": blocks}
    if markup:
        p["markup"] = markup
    p.update(kw)
    return p


def M(id, *children):
    return {"m": id, "c": list(children)}


ACTIONS = [
    {"id": "new", "label": "New", "scope": {"level": "page"}, "submit": True},
    {"id": "needs-subject", "label": "Mine", "scope": {"level": "page"}, "to": "/item/{subject}"},
    {"id": "open", "label": "Open", "scope": {"level": "block"}, "to": "/item/{id}"},
    {"id": "start", "label": "Start", "scope": {"level": "block", "target": {"type": "card"}}, "submit": True, "touches": ["status"]},
    {"id": "archive", "label": "Archive", "scope": {"level": "block"}, "submit": True},
    {"id": "add-here", "label": "Add", "scope": {"level": "markup", "target": {"kind": "lane"}}, "submit": True},
    {"id": "clear", "label": "Clear", "scope": {"level": "markup", "target": "lane:done"}, "submit": True},
    {"id": "prio", "label": "Priority", "scope": {"level": "field", "field": "priority", "target": {"type": "card"}}, "submit": True, "optimistic": "set", "touches": ["priority"]},
    {"id": "move", "label": "Move", "scope": {"level": "gesture", "gesture": "drop", "target": {"kind": "lane"}}, "submit": True, "optimistic": "move", "touches": ["status"]},
    {"id": "odd", "label": "Odd", "scope": {"level": "block", "target": {"color": "red"}}},
    {"id": "doing-only", "label": "Doing only", "scope": {"level": "block", "target": {"parent": "lane:doing"}}, "to": "/x/{id}"},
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
    g = lambda id, t, s, e: {"id": id, "kind": "group", "axis": "row", "props": {"title": t}, "start": s, "end": e}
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


def write(name, doc):
    os.makedirs(OUT, exist_ok=True)
    with open(os.path.join(OUT, name + ".json"), "w") as f:
        json.dump(doc, f, indent=2, ensure_ascii=False)
        f.write("\n")


def tree_vectors():
    mixed = page("/mixed", [card("A", "A"), card("B", "B"), card("C", "C"), card("D", "D")],
                 [{"id": "s", "kind": "section", "start": "B", "end": "C"}])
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
            {"id": "x", "label": "x", "scope": {"level": "page"}}, {"id": "x", "label": "y", "scope": {"level": "page"}}]),
        invalid("unknown start", "unknown_block", [A], [lane("l", "L", "Z")]),
        invalid("unknown at", "unknown_block", [A], [lane("l", "L", at="Z")]),
        invalid("unknown parent", "unknown_parent", [A], [lane("l", "L", "A", parent="nope")]),
        invalid("parent cycle", "parent_cycle", [A], [lane("x", "X", parent="y"), lane("y", "Y", parent="x")]),
        invalid("half range", "half_range", [A], [{"id": "l", "kind": "lane", "start": "A"}]),
        invalid("reversed range", "reversed_range", [A, B], [lane("l", "L", "B", "A")]),
        invalid("child outside parent", "outside_parent", [A, B], [lane("p", "P", "A"), lane("c", "C", "B", parent="p")]),
        invalid("at outside parent", "outside_parent", [A, B], [lane("p", "P", "A"), lane("c", "C", at="B", parent="p")]),
        invalid("overlapping siblings", "overlap", [A, B, C], [lane("x", "X", "A", "B"), lane("y", "Y", "B", "C")]),
        invalid("at on range", "at_on_range", [A, B], [dict(lane("l", "L", "A"), at="B")]),
    ]})


def outline_vectors():
    b = board()
    b["links"] = [{"id": "d1", "kind": "depends", "from": "A", "to": "C"},
                  {"id": "d2", "kind": "depends", "from": "A", "to": "Z"}]
    b["warnings"] = [{"code": "invalid", "detail": "Check this"}]
    future = board()
    future["halyard"] = "1.7"
    future["lens"] = "hologram"
    future["blocks"][0]["future"] = {"x": 1}
    future["blocks"][1]["type"] = "unknown-type"
    future["markup"][0]["kind"] = "unknown-kind"
    future["markup"][0]["glow"] = True
    future["somethingNew"] = [1, 2]
    untitled = page("/u", [{"id": "X", "type": "row"}], [{"id": "m", "kind": "section", "start": "X", "end": "X"}])
    board_outline = ("# Todo\n  - Alpha\n    Priority: high\n  - Beta\n# Doing\n  - Gamma\n    > Some text\n# Done\n")
    write("outline", {"name": "outline", "description": "Canonical outline (spec 13) and tolerance (spec 14).", "cases": [
        {"name": "board", "op": "outline", "page": board(), "expect": board_outline},
        {"name": "links and warnings", "op": "outline", "page": b,
         "expect": board_outline + "link depends: Alpha -> Gamma\nwarning invalid: Check this\n"},
        {"name": "swimlanes", "op": "outline", "page": swim(), "expect": (
            "# High\n  # Todo\n    - Alpha\n  # Doing\n  # Done\n    - Beta\n"
            "# Low\n  # Todo\n  # Doing\n    - Gamma\n    - Delta\n  # Done\n")},
        {"name": "unknown members, kinds, lens and minor version", "op": "outline", "page": future, "expect": board_outline},
        {"name": "no titles fall back to ids", "op": "outline", "page": untitled, "expect": "# m\n  - X\n"},
    ]})


def actions_vectors():
    p = board()
    p["actions"] = ACTIONS
    p["classes"] = CLASSES
    q = lambda op, expect, **kw: dict({"op": op, "page": p, "expect": expect}, **kw)
    future = copy.deepcopy(p)
    future["actions"].append({"id": "hover", "label": "Hover", "scope": {"level": "hover"}})
    future["actions"].append({"id": "pinch", "label": "Pinch", "scope": {"level": "gesture", "gesture": "pinch"}})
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
    ]})


def fill_vectors():
    p = page("/item/TKT 1", [card("A", "Alpha beta")], [lane("lane:done", "Done", "A")], subject="TKT 1/ü")
    p["actions"] = [
        {"id": "open", "label": "o", "scope": {"level": "block"}, "to": "/item/{id}"},
        {"id": "subj", "label": "s", "scope": {"level": "page"}, "to": "/item/{subject}"},
        {"id": "tgt", "label": "t", "scope": {"level": "gesture", "gesture": "drop"}, "to": "/move/{id}/{target}"},
        {"id": "prop", "label": "p", "scope": {"level": "block"}, "to": "/by/{props.title}"},
        {"id": "unknown", "label": "u", "scope": {"level": "block"}, "to": "/u/{nope}"},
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
    ]})


def frame_vectors():
    p = board()
    p["classes"] = copy.deepcopy(CLASSES)

    def after(fn):
        x = copy.deepcopy(p)
        fn(x)
        x["position"] = "p2"
        return x

    alpha2 = copy.deepcopy(p["blocks"][0])
    alpha2["props"]["title"] = "Alpha 2"
    todo2 = copy.deepcopy(p["markup"][0])
    todo2["props"]["count"] = 7
    moved = copy.deepcopy(p["markup"][0])
    moved["end"] = "A"
    new_page = page("/board", [card("Z", "Zed")], [], position="p9")
    f = lambda name, frame, expect: {"name": name, "op": "apply_frame", "page": p, "frame": frame, "expect": expect}
    write("frame", {"name": "frame", "description": "Applying frames (spec 9).", "cases": [
        f("patch a block", {"position": "p2", "base": "p1", "patch": {"blocks": [alpha2]}},
          after(lambda x: x["blocks"].__setitem__(0, alpha2))),
        f("patch markup props", {"position": "p2", "base": "p1", "patch": {"markup": [todo2]}},
          after(lambda x: x["markup"].__setitem__(0, todo2))),
        f("patch adds a class", {"position": "p2", "base": "p1", "patch": {"classes": {"c3": {"edit": ["x"]}}}},
          after(lambda x: x["classes"].__setitem__("c3", {"edit": ["x"]}))),
        f("unknown block reloads", {"position": "p2", "base": "p1", "patch": {"blocks": [card("Z", "Zed")]}}, "reload"),
        f("structural markup change reloads", {"position": "p2", "base": "p1", "patch": {"markup": [moved]}}, "reload"),
        f("reload frame", {"position": "p2", "reload": True}, "reload"),
        f("gone frame", {"position": "p2", "gone": {"code": "forbidden", "detail": "No access."}}, "gone"),
        f("patch on another base reloads", {"position": "p2", "base": "p0", "patch": {"blocks": [alpha2]}}, "reload"),
        f("page frame replaces", {"position": "p9", "page": new_page}, new_page),
    ]})

    d = lambda name, new, expect: {"name": name, "op": "diff", "page": p, "new": new, "expect": expect}
    write("diff", {"name": "diff", "description": "The diff rule (spec 9).", "cases": [
        d("block props change is a patch", after(lambda x: x["blocks"].__setitem__(0, alpha2)),
          {"kind": "patch", "blocks": ["A"], "markup": [], "classes": []}),
        d("count change is a patch", after(lambda x: x["markup"].__setitem__(0, todo2)),
          {"kind": "patch", "blocks": [], "markup": ["lane:todo"], "classes": []}),
        d("new class is a patch", after(lambda x: x["classes"].__setitem__("c3", {})),
          {"kind": "patch", "blocks": [], "markup": [], "classes": ["c3"]}),
        d("reorder is a page", after(lambda x: x["blocks"].reverse()), {"kind": "page"}),
        d("range change is a page", after(lambda x: x["markup"].__setitem__(0, moved)), {"kind": "page"}),
        d("title change is a page", after(lambda x: x.__setitem__("title", "Other")), {"kind": "page"}),
        d("removed class is a page", after(lambda x: x["classes"].pop("c2")), {"kind": "page"}),
    ]})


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


def optimistic_vectors():
    b = board()
    s = swim()

    set_b = copy.deepcopy(b)
    set_b["blocks"][0]["props"]["fields"][0]["value"] = "low"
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
    ]})


def op_page():
    p = board()
    p["blocks"][0]["props"]["fields"] = [
        {"field": "priority", "label": "Priority", "value": "high"},
        {"field": "effort", "label": "Effort", "value": "1"},
        {"field": "flag", "label": "Flag", "value": "false"},
    ]
    p["actions"] = [
        {"id": "move", "label": "Move", "scope": {"level": "gesture", "gesture": "drop", "target": {"kind": "lane"}}, "submit": True, "optimistic": "move"},
        {"id": "prio", "label": "Priority", "scope": {"level": "field", "field": "priority"}, "submit": True, "optimistic": "set"},
        {"id": "edit", "label": "Edit", "scope": {"level": "block"}, "submit": True, "optimistic": "set"},
        {"id": "span", "label": "Span", "scope": {"level": "block"}, "submit": True, "optimistic": "span"},
        {"id": "plain", "label": "Plain", "scope": {"level": "block"}, "submit": True},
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
        o("unknown target is not optimistic", sub("move", "A", target="lane:nope"), None),
        o("unknown action is not optimistic", sub("nope", "A"), None),
        {"name": "pending changes apply in order", "op": "display", "page": p, "pending": [move_b, move_a],
         "expect": moved(p, ["C", "B", "A"], [("lane:todo", "C"), ("lane:doing", ("C", "C")), ("lane:done", ("B", "A"))])},
        {"name": "a change that no longer applies is skipped", "op": "display", "page": p,
         "pending": [sub("edit", "Z", values={"priority": "x"}), move_b], "expect": after_b},
        {"name": "no pending changes", "op": "display", "page": p, "pending": [], "expect": p},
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


if __name__ == "__main__":
    pending_vectors()
    sse_vectors()
    tree_vectors()
    validate_vectors()
    outline_vectors()
    actions_vectors()
    fill_vectors()
    frame_vectors()
    optimistic_vectors()
    print("wrote", sorted(os.listdir(OUT)))
