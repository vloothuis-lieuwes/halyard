defmodule Halyard.ServerTest do
  use ExUnit.Case, async: true

  alias Halyard.{
    Action,
    Block,
    Caps,
    Catalog,
    Class,
    Decoration,
    Frame,
    Manifest,
    Markup,
    Page,
    Patch,
    Problem,
    Scope,
    Server,
    Submit
  }

  @manifest ~s({"halyardManifest": 1, "vocabulary": "d",
    "blocks": {"card@1": {"props": {"owner": {"type": "string", "role": "core"}}}},
    "lenses": {"board@1": {"props": {"n": {"type": "integer", "default": 0}}}},
    "decorations": {"glow@1": {"props": {"tone": {"type": "enum", "values": ["a", "b"], "default": "a"}}},
      "edge@1": {"appliesTo": ["markup"]}},
    "actions": {"permission@1": {"doc": "Asks the OS for a permission. Nothing leaves the client.",
      "props": {"permission": {"type": "enum", "values": ["camera"], "role": "core"}}}}})

  setup_all do
    {:ok, m} = Manifest.parse(@manifest)
    {:ok, full} = Caps.new(["d.card@1", "d.board@1", "d.glow@1", "d.edge@1", "d.permission@1"])
    {:ok, no_glow} = Caps.new(["d.card@1"])
    %{cat: Catalog.new!([m]), full: full, no_glow: no_glow}
  end

  defp page(b), do: %Page{halyard: "2.0", path: "/p", position: "1", blocks: [b]}
  defp decorated(ds), do: %Block{id: "a", type: "halyard.entry@1", decor: ds}

  test "check_page", %{cat: cat, full: full, no_glow: no_glow} do
    none = %Caps{}
    {:ok, upload} = Caps.new(["upload@1"])

    cases = [
      {"good", full, page(%Block{id: "a", type: "d.card@1", props: %{"owner" => "x"}}), ""},
      {"baseline without caps", none, page(%Block{id: "a", type: "halyard.entry@1"}), ""},
      {"not in caps", none, page(%Block{id: "a", type: "d.card@1", props: %{"owner" => "x"}}),
       "not in the caps"},
      {"not in catalog", full, page(%Block{id: "a", type: "d.nope@1"}), "not in the catalog"},
      {"wrong kind", full, page(%Block{id: "a", type: "halyard.related@1"}),
       "not in the catalog"},
      {"undeclared", full,
       page(%Block{id: "a", type: "d.card@1", props: %{"owner" => "x", "y" => 1}}),
       ~s(prop "y" is not declared)},
      {"bad prop", full, page(%Block{id: "a", type: "d.card@1"}), "prop /owner: missing"},
      {"props without lens", full,
       %Page{halyard: "2.0", path: "/p", position: "1", props: %{"n" => 1}}, "without a lens"},
      {"invalid page", full,
       %Page{
         blocks: [
           %Block{id: "a", type: "halyard.entry@1"},
           %Block{id: "a", type: "halyard.entry@1"}
         ]
       }, "invalid page: duplicate_id (a)"},
      {"decoration", full,
       page(decorated([%Decoration{name: "d.glow@1", props: %{"tone" => "b"}}])), ""},
      {"decoration outside caps", no_glow, page(decorated([%Decoration{name: "d.glow@1"}])),
       ~s(decoration "d.glow@1" is not in the caps)},
      {"decoration not in catalog", full, page(decorated([%Decoration{name: "d.nope@1"}])),
       ~s(decoration "d.nope@1" is not in the catalog)},
      {"decoration outside appliesTo", full, page(decorated([%Decoration{name: "d.edge@1"}])),
       ~s(does not apply to block "halyard.entry@1")},
      {"decoration bad props", full,
       page(decorated([%Decoration{name: "d.glow@1", props: %{"tone" => "c"}}])),
       "decor 0: prop /tone: value"},
      {"decoration undeclared prop", full,
       page(decorated([%Decoration{name: "d.glow@1", props: %{"x" => 1}}])),
       ~s(prop "x" is not declared)},
      {"markup decoration", full,
       %Page{
         blocks: [%Block{id: "a", type: "halyard.entry@1"}],
         markup: [
           %Markup{
             id: "s",
             kind: "halyard.section@1",
             start: "a",
             end: "a",
             decor: [%Decoration{name: "d.edge@1"}]
           }
         ]
       }, ""},
      {"lens props", full, %Page{lens: "d.board@1", props: %{"n" => "x"}}, "prop /n: type"},
      {"query form", full, formed(%{to: "/s?view=all"}), ""},
      {"query form reuses a key", full, formed(%{to: "/s?q=all"}),
       ~s(input "q" is already a query key)},
      {"query form with #", full, formed(%{to: "/s#x"}), "with # in to"},
      {"form without a name", full, formed(%{to: "/s"}, [%{"name" => ""}]),
       "a form that offers no form action"},
      {"form duplicate name", full, formed(%{to: "/s"}, [%{"name" => "q"}, %{"name" => "q"}]),
       "a form that offers no form action"},
      {"form input that does not decode", full, formed(%{to: "/s"}, [%{"value" => "x"}]),
       "do not decode"},
      {"form without a label", full, formed(%{to: "/s"}, [%{"name" => "q"}], ""), "(no label)"},
      {"file input without upload", full,
       formed(%{kind: "submit", to: ""}, [%{"name" => "f", "input" => "file"}]),
       "a file input without upload@1"},
      {"query form with a file input", upload,
       formed(%{to: "/s"}, [%{"name" => "f", "input" => "file"}]),
       "a query form with a file input"},
      {"submit form", full, formed(%{kind: "submit", to: ""}), ""},
      {"submit form from the page", full,
       formed(%{kind: "submit", to: "", scope: %Halyard.Scope{level: "page"}}), ""},
      {"submit on a form without form", full, formed(%{kind: "submit", to: "", form: ""}),
       "action s: a submit on form f without form sends no values"},
      {"form action at block level", full,
       formed(%{kind: "submit", to: "", scope: %Halyard.Scope{level: "block"}}),
       "action s: a form action at scope level block"},
      {"form that is not form markup", full, formed(%{kind: "submit", to: "", form: "in0"}),
       "action s: form in0 is not form markup"},
      {"submit may reuse a key", full, formed(%{kind: "submit", to: "", touches: ["q"]}), ""},
      {"no kind", full, acting(%{kind: ""}), "action s: no kind"},
      {"unknown kind", full, acting(%{kind: "permission"}), ~s(unknown kind "permission")},
      {"open without to", full, acting(%{to: ""}), ~s(kind "open" without to)},
      {"to on a submit", full, acting(%{kind: "submit", to: "/x"}),
       ~s(member "to" does not belong to kind "submit")},
      {"until on open", full, acting(%{until: "/u"}),
       ~s(member "until" does not belong to kind "open")},
      {"touches on dismiss", full, acting(%{kind: "dismiss", to: "", touches: ["a"]}),
       ~s(member "touches" does not belong to kind "dismiss")},
      {"dismiss", full, acting(%{kind: "dismiss", to: "/t", until: "/u"}), ""},
      {"gesture of kind dismiss", full,
       acting(%{
         kind: "dismiss",
         to: "",
         scope: %Halyard.Scope{level: "gesture", gesture: "drop"}
       }), ~s(a gesture of kind "dismiss")},
      {"vocabulary kind", full, vocab(%{}), ""},
      {"vocabulary kind outside caps", none, vocab(%{}),
       ~s(action "d.permission@1" is not in the caps)},
      {"vocabulary kind not in catalog", full, vocab(%{kind: "d.share@1"}),
       ~s(action "d.share@1" is not in the catalog)},
      {"vocabulary kind bad props", full, vocab(%{props: %{"permission" => "mic"}}),
       "action s: prop /permission: value"},
      {"vocabulary kind with key", full, vocab(%{key: "k"}),
       ~s(member "key" does not belong to kind "d.permission@1")},
      {"vocabulary kind with to", full, vocab(%{to: "/x"}), ~s(member "to" does not belong)}
    ]

    for {name, caps, p, want} <- cases do
      got = Enum.join(Server.check_page(cat, caps, p), "\n")
      assert want == "" == (got == ""), "#{name}: #{got}"
      assert got =~ want, "#{name}: #{got}"
    end
  end

  defp acting(fields) do
    a =
      struct(
        %Halyard.Action{
          id: "s",
          kind: "open",
          label: "S",
          to: "/t",
          scope: %Halyard.Scope{level: "page"}
        },
        fields
      )

    %Page{halyard: "2.0", path: "/p", position: "1", actions: [a]}
  end

  # A page with form markup "f" over input blocks and one action on it.
  defp formed(fields, inputs \\ [%{"name" => "q"}], label \\ "F") do
    blocks =
      for {props, i} <- Enum.with_index(inputs),
          do: %Block{id: "in#{i}", type: "halyard.input@1", label: "I", props: props}

    form = %Markup{
      id: "f",
      kind: "halyard.form@1",
      label: label,
      start: "in0",
      end: "in#{length(inputs) - 1}"
    }

    p =
      acting(Map.merge(%{form: "f", scope: %Halyard.Scope{level: "markup", target: "f"}}, fields))

    %{p | blocks: blocks, markup: [form]}
  end

  defp vocab(fields),
    do:
      acting(
        Map.merge(
          %{kind: "d.permission@1", to: "", props: %{"permission" => "camera"}},
          fields
        )
      )

  test "check_frame" do
    cat = Catalog.baseline()
    f = %Frame{patch: %Patch{blocks: [%Block{id: "a", type: "d.card@1"}]}}
    assert [_] = Server.check_frame(cat, %Caps{}, f)
    assert Server.check_frame(cat, %Caps{}, %Frame{reload: true}) == []
    assert Server.check_frame(cat, %Caps{}, nil) == []
  end

  defp action(id, scope, opts \\ []),
    do: struct(%Action{id: id, kind: "submit", label: id, scope: scope}, opts)

  @board %Page{
    halyard: "2.0",
    path: "/b",
    position: "1",
    subject: "board",
    blocks: [%Block{id: "t1", type: "halyard.entry@1", class: "card"}],
    markup: [
      %Markup{id: "todo", kind: "halyard.section@1", label: "Todo", start: "t1", end: "t1"},
      %Markup{id: "done", kind: "halyard.section@1", label: "Done"}
    ],
    classes: %{"card" => %Class{actions: ["archive", "drag"], edit: ["title"], drop: ["*"]}}
  }

  test "check re-resolves a submit" do
    p = %{
      @board
      | actions: [
          action("archive", %Scope{level: "block"}),
          action("hidden", %Scope{level: "block"}),
          action("edit", %Scope{level: "field", field: "title"}),
          action("move", %Scope{level: "gesture", gesture: "drop"}),
          action("new", %Scope{level: "page"}),
          action("rename", %Scope{level: "markup", target: %{"kind" => "halyard.section@1"}}),
          action("hint", %Scope{level: "block"}, kind: "open", to: "/h"),
          action("local", %Scope{level: "page"}, kind: "d.permission@1")
        ]
    }

    ok = fn s ->
      assert {:ok, %Action{}} = Server.check(p, struct(%Submit{path: "/b", position: "1"}, s))
    end

    ok.(action: "archive", subject: "t1")
    ok.(action: "edit", subject: "t1", field: "title")
    ok.(action: "move", subject: "t1", target: "done")
    ok.(action: "new")
    ok.(action: "new", subject: "board")
    ok.(action: "rename", subject: "todo")

    for s <- [
          [action: "hidden", subject: "t1"],
          [action: "hint", subject: "t1"],
          [action: "local"],
          [action: "edit", subject: "t1", field: "other"],
          [action: "move", subject: "t1", target: "nowhere"],
          [action: "new", subject: "t1"],
          [action: "nope"]
        ] do
      assert {:error, %{code: "unknown_action", detail: "This action is not available."} = pr} =
               Server.check(p, struct(%Submit{}, s))

      assert pr.subject == (s[:subject] || "")
    end

    bad = %{p | blocks: p.blocks ++ p.blocks}

    assert {:error, %{code: "invalid"}} =
             Server.check(bad, %Submit{action: "archive", subject: "t1"})
  end

  @tokens %Page{
    halyard: "2.0",
    path: "/b",
    position: "1",
    subject: "board",
    blocks: [
      %Block{
        id: "t1",
        type: "halyard.entry@1",
        v: %{"status" => "s1", "priority" => "p1", "a/b" => "x1"}
      },
      %Block{id: "t2", type: "halyard.entry@1"}
    ],
    markup: [%Markup{id: "lane", kind: "halyard.section@1", start: "t1", end: "t2"}]
  }

  defp stale(subject, field),
    do: %Problem{
      code: "stale",
      path: "/fields/" <> field,
      subject: subject,
      detail: "Changed by someone else."
    }

  defp missing(subject, field),
    do: %Problem{
      code: "invalid",
      path: "/fields/" <> field,
      subject: subject,
      detail: "Missing version for this field."
    }

  defp not_block(subject),
    do:
      {:error,
       [
         %Problem{
           code: "invalid",
           subject: subject,
           detail: "Preconditions need a block or form subject."
         }
       ]}

  test "check_preconditions compares tokens" do
    pre = fn subject, pre ->
      Server.check_preconditions(@tokens, %Submit{subject: subject, preconditions: pre})
    end

    assert :ok = pre.("t1", %{})
    assert :ok = pre.("lane", %{})
    assert :ok = pre.("t1", %{"status" => "s1", "priority" => "p1"})
    assert {:error, [stale("t1", "status")]} == pre.("t1", %{"status" => "s0"})

    assert {:error, [stale("t1", "priority"), stale("t1", "status")]} ==
             pre.("t1", %{"status" => "s0", "priority" => "p0"})

    assert {:error, [stale("t1", "owner")]} == pre.("t1", %{"owner" => "o1"})
    assert {:error, [stale("t2", "status")]} == pre.("t2", %{"status" => "s1"})
    assert {:error, [stale("t1", "a~1b")]} == pre.("t1", %{"a/b" => "x0"})
    assert not_block("lane") == pre.("lane", %{"status" => "s1"})
    assert not_block("") == pre.("", %{"status" => "s1"})
    assert not_block("t9") == pre.("t9", %{"status" => "s1"})
  end

  test "require_preconditions refuses missing tokens" do
    a = %Action{
      id: "move",
      kind: "submit",
      label: "Move",
      touches: ["status", "owner", "priority", "status"]
    }

    req = fn subject, pre ->
      Server.require_preconditions(@tokens, a, %Submit{subject: subject, preconditions: pre})
    end

    assert :ok = req.("t1", %{"status" => "s1", "priority" => "p1"})
    assert :ok = req.("t1", %{"status" => "s0", "priority" => "p0"})
    assert {:error, [missing("t1", "priority"), missing("t1", "status")]} == req.("t1", %{})
    assert {:error, [missing("t1", "priority")]} == req.("t1", %{"status" => "s1"})
    assert :ok = req.("t2", %{})
    assert :ok = req.("lane", %{})
    assert :ok = Server.require_preconditions(@tokens, %Action{id: "x"}, %Submit{subject: "t1"})

    bad = %{@tokens | blocks: @tokens.blocks ++ @tokens.blocks}

    assert {:error, [%Problem{code: "invalid"}]} =
             Server.require_preconditions(bad, a, %Submit{subject: "t1"})
  end

  test "bulk preconditions check each subject in subjects order" do
    p = %{
      @tokens
      | blocks: @tokens.blocks ++ [%Block{id: "t3", type: "entry@1", v: %{"status" => "s3"}}],
        markup: [%Markup{id: "lane", kind: "section@1", start: "t1", end: "t3"}]
    }

    s = %Submit{
      action: "close",
      subjects: ["t3", "t1"],
      subject_preconditions: %{"t1" => %{"status" => "old"}, "t3" => %{"status" => "s3"}}
    }

    assert {:error, [stale("t1", "status")]} == Server.check_preconditions(p, s)

    a = %Action{id: "close", kind: "submit", touches: ["status"]}
    s = %{s | subject_preconditions: %{"t1" => %{"status" => "s1", "priority" => "p1"}}}
    assert {:error, [missing("t3", "status")]} == Server.require_preconditions(p, a, s)
  end

  test "a change of an autosave action needs only its own field" do
    input = fn name, ro ->
      %Block{
        id: "in:" <> name,
        type: "halyard.input@1",
        label: name,
        props: %{"name" => name, "readonly" => ro}
      }
    end

    p = %Page{
      halyard: "2.0",
      path: "/t/1",
      position: "1",
      blocks: [input.("title", false), input.("status", false), input.("id", true)],
      markup: [
        %Markup{
          id: "f",
          kind: "halyard.form@1",
          label: "Task",
          start: "in:title",
          end: "in:id",
          v: %{"title" => "t1", "status" => "s1"}
        }
      ],
      actions: [
        %Action{
          id: "save",
          kind: "submit",
          label: "Save",
          commit: "change",
          touches: ["title", "status"],
          form: "f",
          scope: %Scope{level: "markup", target: "f"}
        }
      ]
    }

    s = %Submit{
      path: "/t/1",
      action: "save",
      subject: "f",
      values: %{"status" => "done"},
      preconditions: %{"status" => "s0"}
    }

    assert {:error, [stale("f", "status")]} == Server.check_preconditions(p, s)
    s = %{s | preconditions: %{"status" => "s1"}}
    assert :ok = Server.check_preconditions(p, s)
    assert {:ok, a} = Server.check(p, s)
    assert :ok = Server.require_preconditions(p, a, s)

    assert {:error, [missing("f", "status")]} ==
             Server.require_preconditions(p, a, %{s | preconditions: %{}})
  end
end
