defmodule Halyard.Core21Test do
  use ExUnit.Case, async: true

  import Plug.Test
  import Plug.Conn

  alias Halyard.{
    Action,
    Block,
    Class,
    Markup,
    Outcome,
    Page,
    Region,
    Scope,
    Server,
    Shell,
    Submit
  }

  defmodule Provider do
    @behaviour Halyard.Provider

    @impl true
    def shell(_conn),
      do:
        {:ok,
         %Shell{
           halyard: "2.1",
           title: "T",
           regions: [%Region{id: "nav", type: "ui.sidebar@1", path: "/_side"}]
         }}

    @impl true
    def page(_conn, path, _caps), do: {:ok, %{Halyard.Core21Test.list() | path: path}}

    @impl true
    def submit(_conn, %Submit{subject: "N"}, _caps),
      do: {:ok, %Outcome{outcome: "stored", notice: "Closed\nN." <> String.duplicate("x", 300)}}

    def submit(_conn, %Submit{subject: "R"}, _caps),
      do:
        {:ok,
         %Outcome{outcome: "refused", refused: [%Halyard.Problem{code: "stale"}], notice: "x"}}

    def submit(_conn, _s, _caps), do: {:ok, %Outcome{outcome: "stored"}}

    @impl true
    def topics(_conn, _path), do: {:ok, []}
  end

  def list do
    block = %Scope{level: "block"}
    file = %{"name" => "f", "input" => "file"}

    %Page{
      halyard: "2.1",
      path: "/list",
      title: "List",
      position: "1",
      regions: [%Region{id: "info", type: "ui.flyout@1", path: "/s/x/_side"}],
      blocks: [
        %Block{id: "A", type: "halyard.entry@1", class: "c"},
        %Block{id: "F", type: "halyard.input@1", label: "File", props: file}
      ],
      markup: [%Markup{id: "f", kind: "halyard.form@1", label: "Attach", start: "F", end: "F"}],
      classes: %{"c" => %Class{actions: ["close"]}},
      actions: [
        %Action{id: "close", label: "Close", scope: block, kind: "submit", many: true},
        %Action{
          id: "attach",
          label: "Attach",
          form: "f",
          scope: %Scope{level: "markup", target: "f"},
          kind: "submit"
        }
      ]
    }
  end

  defp get(path), do: conn(:get, path) |> Halyard.Plug.call(Halyard.Plug.init(provider: Provider))

  defp decode(conn) do
    assert conn.status == 200
    JSON.decode!(conn.resp_body)
  end

  test "the shell carries only the region types in the caps" do
    refute Map.has_key?(get("/shell") |> decode(), "regions")

    assert [%{"id" => "nav", "type" => "ui.sidebar@1", "path" => "/_side"}] =
             get("/shell?caps=ui.sidebar@1") |> decode() |> Map.get("regions")

    assert get("/shell?caps=Bad!").status == 400
  end

  test "pages leave out what the caps do not allow" do
    p = get("/page?path=/list") |> decode()
    assert p["regions"] == []
    assert [%{"id" => "close"} = a] = p["actions"]
    refute Map.has_key?(a, "many")

    p = get("/page?path=/list&caps=ui.flyout@1,many@1,upload@1") |> decode()
    assert [%{"id" => "info", "path" => "/s/x/_side"}] = p["regions"]
    assert Enum.map(p["actions"], & &1["id"]) == ["close", "attach"]

    p = get("/page?path=/list&caps=many@1") |> decode()
    assert [%{"id" => "close", "many" => true}] = p["actions"]
  end

  test "a stored bulk submit gets a frame for the caps" do
    out =
      conn(:post, "/submit", ~s({"path":"/list","action":"close","subjects":["A"]}))
      |> put_req_header("content-type", "application/json")
      |> Halyard.Plug.call(Halyard.Plug.init(provider: Provider))
      |> decode()

    assert out["frame"]["page"]["regions"] == []
  end

  defp submit_for(subject) do
    conn(:post, "/submit", ~s({"path":"/list","action":"close","subject":"#{subject}"}))
    |> put_req_header("content-type", "application/json")
    |> Halyard.Plug.call(Halyard.Plug.init(provider: Provider))
    |> decode()
  end

  test "a stored notice is cleaned and cut; a refused one is dropped" do
    assert submit_for("N")["notice"] == "Closed N." <> String.duplicate("x", 247)
    refute Map.has_key?(submit_for("R"), "notice")
    refute Map.has_key?(submit_for("A"), "notice")
  end

  test "Notice.clean replaces control and bidi characters" do
    assert Halyard.Notice.clean("a\nb\e[31m") == "a b [31m"
    assert Halyard.Notice.clean("\u2067x\u2069\u200f") == " x  "
    assert Halyard.Notice.clean("a\u0085b\u2028c") == "a b c"
    assert Halyard.Notice.clean(String.duplicate("\u202e\0", 500)) == String.duplicate(" ", 256)
    assert Halyard.Notice.of(%Outcome{outcome: "refused", notice: "x"}) == nil
  end

  test "check names the subject a bulk action does not apply to" do
    assert {:ok, %Action{id: "close"}} =
             Server.check(list(), %Submit{action: "close", subjects: ["A"]})

    assert {:error, %{code: "unknown_action", subject: "A"}} =
             Server.check(list(), %Submit{action: "attach", subjects: ["A"]})
  end

  test "a page with no regions keeps an empty list apart from an absent one" do
    assert Page.to_map(%{list() | regions: []})["regions"] == []
    refute Map.has_key?(Page.to_map(%{list() | regions: nil}), "regions")
    assert {:ok, %Page{regions: nil}} = Page.from_map(%{"path" => "/x"})
    assert {:ok, %Page{regions: []}} = Page.from_map(%{"path" => "/x", "regions" => []})
  end

  test "check_page reports bad regions and a region outside kind open" do
    p = %{
      list()
      | regions: [%Region{id: "Bad", type: "", path: "//x"}],
        actions: [
          %Action{
            id: "o",
            label: "O",
            scope: %Scope{level: "page"},
            kind: "submit",
            region: "info"
          }
        ]
    }

    got = Enum.join(Server.check_page(Halyard.Catalog.baseline(), %Halyard.Caps{}, p), "\n")
    assert got =~ "an id breaks the grammar"
    assert got =~ "an entry has no type"
    assert got =~ "a path breaks the path rules"
    assert got =~ ~s(member "region" does not belong to kind "submit")
  end

  test "check_page reports a bad many and a bad relation source" do
    scope = %Scope{level: "page"}

    p = %{
      list()
      | actions: [
          %Action{id: "x", label: "X", scope: scope, kind: "submit", many: true},
          %Action{id: "r", label: "R", scope: scope, kind: "submit"}
        ],
        blocks: [
          %Block{
            id: "P",
            type: "halyard.input@1",
            props: %{"name" => "p", "input" => "relation", "source" => "/p?q=1"}
          }
        ],
        markup: []
    }

    got = Enum.join(Server.check_page(Halyard.Catalog.baseline(), %Halyard.Caps{}, p), "\n")
    assert got =~ "not a block-level submit"
    assert got =~ "query key q"
  end
end
