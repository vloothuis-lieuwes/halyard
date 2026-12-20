import { validPath, type Resolver } from "@sourcehaven/halyard";

export interface SavedView { name: string; path: string }

/** Named query variants of one page. Storage never supplies a different destination. */
export class SavedViews {
  private readonly base: string;
  private readonly key: string;

  static forPage(server: string, resolver: Resolver): SavedViews | null {
    const names = new Set<string>();
    const path = resolver.page.path;
    for (const a of resolver.page.actions ?? []) {
      if (!a.form || !resolver.isQueryForm(a) || !resolver.formActions(a.form).includes(a)) continue;
      if (resolver.fill(a, a.form)?.split("?")[0] !== path.split("?")[0]) continue;
      for (const { props } of resolver.formInputs(a.form) ?? []) {
        if (!props.readonly && props.input !== "password") names.add(props.name);
      }
    }
    return names.size ? new SavedViews(server, path, names) : null;
  }

  constructor(server: string, readonly path: string, private readonly fields: Set<string>) {
    this.base = path.split("?")[0]!;
    this.key = "halyard.views:" + JSON.stringify([server, this.base]);
  }

  // Only store query controls. Keep the current context (such as a workspace)
  // when reopening a view, even if storage has been modified.
  private route(path: string, restore: boolean): string {
    const params = new URLSearchParams(restore ? this.path.slice(this.base.length) : "");
    for (const key of this.fields) params.delete(key);
    for (const [key, value] of new URLSearchParams(path.slice(this.base.length))) {
      if (this.fields.has(key)) params.append(key, value);
    }
    return this.base + (params.size ? "?" + params : "");
  }

  list(): SavedView[] {
    try {
      const entries: unknown = JSON.parse(localStorage.getItem(this.key) ?? "[]");
      if (!Array.isArray(entries)) return [];
      return entries.filter((v): v is SavedView =>
        v && typeof v.name === "string" && v.name.trim() && typeof v.path === "string" &&
        validPath(v.path) && v.path.split("?")[0] === this.base && !v.path.includes("#")).map(v => ({ name: v.name, path: this.route(v.path, true) }));
    } catch { return []; }
  }

  /** A duplicate name replaces that view. No storage access is needed for browsing. */
  update(name: string, remove = false): boolean {
    name = name.trim();
    if (!name || !validPath(this.path) || this.path.includes("#")) return false;
    const entries = this.list().filter(v => v.name !== name);
    if (!remove) entries.unshift({ name, path: this.path });
    try {
      if (entries.length) localStorage.setItem(this.key, JSON.stringify(entries.map(v => ({ name: v.name, path: this.route(v.path, false) }))));
      else localStorage.removeItem(this.key);
      return true;
    } catch { return false; }
  }
}
