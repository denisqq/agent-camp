import { View, div, svg } from "gpui-kit";
import { h_flex, v_flex, Popover, TextView, Textarea, TextareaState } from "gpui-base";
import { appHome, checking, exec, props, readTextFile, setShared, shared, spaces, theme, writeTextFile } from "herdr";
import config from "./connection.js";

const reviewPath = "/discussions/review-v1";

function branchChildren(nodes, parent, previous = []) {
  const prefix = parent === "/" ? "/" : parent + "/";
  const children = new Map(previous.map(node => [node.path, node]));
  for (const node of nodes ?? []) {
    if (!node.path.startsWith(prefix) || node.path === parent ||
        node.path === reviewPath || node.path.startsWith(reviewPath + "/")) continue;
    const relative = node.path.slice(prefix.length);
    const childPath = prefix + relative.split("/")[0];
    if (node.path === childPath) children.set(childPath, node);
    else if (!children.has(childPath)) children.set(childPath, { path: childPath, entry_type: "branch" });
  }
  return [...children.values()];
}

function lineLabel(start, end) {
  return start === end ? "Line " + start : "Lines " + start + "–" + end;
}

function actorLabel(actor) {
  return actor.replace(/^agent-([a-f0-9]{8})-[a-f0-9-]{27}$/, "Agent $1");
}

class CampError extends Error {}
class ReviewRejected extends CampError {}

export default class Workspace extends View {
  init(_props, cx) {
    this.context = props()?.space ?? spaces().find(space => space.active)?.id ?? "";
    this.bindingKey = "camp.agent-space." + this.context;
    this.key = JSON.stringify(["camp-workspace", config.profile, config.server, this.context]);
    this.reset();
    if (!checking()) this.discover(cx);
  }

  reset() {
    this.space = "";
    this.available = [];
    this.trees = new Map();
    this.fullscreen = false;
    this.cursor = "";
    this.document = null;
    this.clearReview();
    this.workspaceMenu = null;
    this.activity = null;
    this.activityError = "";
  }

  async camp(command, args) {
    const result = await exec(config.launcher, ["workspace", ...command.split(" "), "--profile", config.profile,
      "--json", "--expect-server", config.server, ...args], { timeout: 15000 });
    let outcome;
    try {
      outcome = JSON.parse(result.stdout);
    } catch {
      throw new CampError("Camp returned an unreadable response.");
    }
    if (result.code !== 0) {
      switch (outcome.error_code) {
        case "review_rejected": throw new ReviewRejected("Comment was not posted. Check the text and try again.");
        case "denied": throw new CampError("Access denied.");
        case "unavailable": throw new CampError("Camp is unavailable.");
        case "conflict": throw new CampError("The connection or workspace changed. Refresh and retry.");
        default: throw new CampError("Camp could not complete the request.");
      }
    }
    return outcome;
  }

  run(cx, work) {
    if (checking() || this.busy) return;
    this.error = "";
    this.notice = "";
    this.busy = true;
    cx.notify();
    cx.spawn(async cx => {
      try {
        await work();
      } catch (error) {
        this.error = error instanceof Error ? error.message : "Could not reach Camp.";
      } finally {
        this.busy = false;
        cx.notify();
      }
    });
  }

  discover(cx) {
    this.run(cx, async () => {
      const result = await this.camp("map", []);
      this.reset();
      this.available = result.spaces ?? [];
      this.cursor = result.cursor ?? "";
      const saved = shared(this.key);
      if (this.available.some(space => space.id === saved)) await this.openSpace(saved);
      else if (this.available.length === 1 && !this.cursor) await this.openSpace(this.available[0].id);
    });
  }

  async openSpace(space) {
    const page = await this.camp("map", ["--space", space, "--path", "/"]);
    this.space = space;
    this.trees.set(space, {
      branches: new Map([["/", { nodes: branchChildren(page.nodes, "/"), cursor: page.cursor }]]),
      expanded: new Set(["/"]),
    });
    setShared(this.key, space);
    await this.loadActivity();
  }

  toggleBranch(cx, space, path) {
    const tree = this.trees.get(space);
    if (!tree) { this.run(cx, () => this.openSpace(space)); return; }
    if (tree.branches.has(path)) {
      if (!tree.expanded.delete(path)) tree.expanded.add(path);
      if (path === "/" && this.space !== space) {
        tree.expanded.add(path);
        this.run(cx, async () => {
          this.space = space;
          setShared(this.key, space);
          await this.loadActivity();
        });
      } else cx.notify();
      return;
    }
    this.fetchBranch(cx, space, path);
  }

  fetchBranch(cx, space, path, append = false) {
    const tree = this.trees.get(space);
    this.run(cx, async () => {
      const prior = tree.branches.get(path);
      const args = ["--space", space, "--path", path];
      if (append) args.push("--cursor", prior.cursor);
      const page = await this.camp("map", args);
      const nodes = branchChildren(page.nodes, path, append ? prior.nodes : []);
      tree.branches.set(path, { nodes, cursor: page.cursor });
      tree.expanded.add(path);
    });
  }

  openDocument(cx, node, append = false, space = this.document?.space ?? this.space) {
    this.run(cx, async () => {
      const args = ["--space", space, "--document", node.id];
      const prior = this.document;
      if (node.revision && !append) args.push("--revision", node.revision);
      if (append) args.push("--revision", prior.revision, "--line", String(prior.next_line),
        "--offset", String(prior.next_offset ?? 0));
      const page = await this.camp("read", args);
      const previousKey = this.reviewKey();
      this.document = {
        ...page, node, space,
        content: append ? prior.content + (prior.next_separator ?? "") + page.content : page.content,
      };
      if (!append) {
        if (previousKey !== this.reviewKey()) this.clearReview();
        await this.loadReview();
      }
    });
  }

  async loadActivity() {
    this.activity = null;
    this.activityError = "";
    try {
      this.activity = await this.camp("activity", ["--space", this.space]);
    } catch (error) {
      this.activityError = error instanceof Error ? error.message : "Could not load Camp activity.";
    }
  }

  reviewArgs() {
    return ["--space", this.document.space, "--document", this.document.node.id];
  }

  reviewKey() {
    const doc = this.document;
    return doc ? JSON.stringify([this.key, doc.space, doc.node.id, doc.revision]) : null;
  }

  clearReview() {
    this.review = null;
    this.reviewIssue = null;
    this.reviewPost = null;
    this.notice = "";
  }

  retryReview(cx) {
    if (this.draft) {
      this.error = "Finish or cancel the open comment first.";
      cx.notify();
      return;
    }
    this.run(cx, () => this.loadReview());
  }

  async loadReview(append = false) {
    const document = this.document;
    const key = this.reviewKey();
    const current = () => document === this.document && key === this.reviewKey();
    const args = this.reviewArgs();
    try {
      // Keep the previous page intact until its replacement has loaded.
      const prior = append ? this.review : null;
      const session = prior ? prior.session : (await this.camp("review start", args)).session_id;
      if (!current()) return false;
      const page = await this.camp("review list", [...args, "--session", session, "--cursor", prior?.cursor ?? ""]);
      if (!current()) return false;
      if (!Array.isArray(page.items)) throw new CampError("Camp returned an unreadable response.");
      this.review = { session, items: prior ? prior.items.concat(page.items) : page.items, cursor: page.cursor };
      this.reviewIssue = null;
      // The confirmed comment can be on a later page.
      if (this.reviewPost && page.items.some(item => item.id === this.reviewPost.id)) {
        this.reviewPost = null;
      }
      return true;
    } catch (error) {
      if (current()) {
        const reason = error instanceof CampError ? error.message : "Could not reach Camp.";
        this.reviewIssue = { key, append, reason };
      }
      return false;
    }
  }

  startDraft(cx, anchor) {
    if (this.draft) {
      this.error = "Finish or cancel the open comment first.";
      cx.notify();
      return;
    }
    this.draft = { anchor, input: TextareaState.new({ placeholder: anchor.thread ? "Write a reply…" : "Write a comment…", rows: 4 }) };
    this.draft.input.focus();
    cx.notify();
  }

  closeDraft() {
    this.draft.input.release();
    this.draft = null;
  }

  sendDraft(cx) {
    this.run(cx, async () => {
      this.reviewPost = null;
      const draft = this.draft;
      const text = draft.input.value();
      if (!text.trim()) throw new Error("Write a comment before posting.");
      if (draft.pending && text !== draft.pending.text) {
        throw new Error("The first send is unconfirmed. Restore the original text to retry.");
      }
      const session = draft.pending?.session ??
        (await this.camp("review start", this.reviewArgs())).session_id;
      if (!/^[a-f0-9-]{36}$/.test(session)) throw new Error("Camp returned an invalid review session.");
      const path = appHome() + "/data/camp-review-drafts/" + session + ".txt";
      const stored = await readTextFile(path);
      if (stored === null) await writeTextFile(path, text, null);
      else if (stored !== text) throw new Error("The private draft changed.");
      const args = [...this.reviewArgs(), "--session", session, "--operation-id", "post-review", "--herdr-draft"];
      const { thread, revision, start, end } = draft.anchor;
      if (thread) args.push("--thread-root", thread);
      else args.push("--revision", revision, "--start-line", String(start), "--end-line", String(end));
      draft.pending = { text, session };
      let receipt;
      try {
        receipt = await this.camp(thread ? "review reply" : "review comment", args);
        if (receipt?.status !== "committed" || !receipt.id) {
          throw new Error("Camp did not confirm the post.");
        }
      } catch (error) {
        if (error instanceof ReviewRejected) {
          draft.pending = null;
          await writeTextFile(path, "", text);
        }
        throw error;
      }
      this.closeDraft();
      const label = thread ? "Reply posted." : "Comment posted.";
      this.reviewPost = { key: this.reviewKey(), session, label, id: receipt.id };
      await writeTextFile(path, "", text);
      if (!await this.loadReview()) return;
      if (!this.reviewPost) this.notice = label;
      if (this.space === this.document.space) await this.loadActivity();
    });
  }

  moreSpaces(cx) {
    this.run(cx, async () => {
      const result = await this.camp("map", ["--cursor", this.cursor]);
      const byID = new Map(this.available.map(space => [space.id, space]));
      for (const space of result.spaces ?? []) byID.set(space.id, space);
      this.available = [...byID.values()];
      this.cursor = result.cursor ?? "";
    });
  }

  render() {
    const t = theme();
    const meta = text => div().text_size(12).text_color(t.muted).child(text);
    const title = text => div().text_size(34).font_semibold().child(text);
    const icon = (name, size = 16) => svg(name === "discussion" ? "frame/welcome/messages.svg" :
      "mods/workspace-chrome/" + name + ".svg").size(size).flex_none();
    const named = (symbol, text) => h_flex().gap(8).items_center().min_w(0)
      .child(icon(symbol)).child(div().min_w(0).text_ellipsis().child(text));
    const button = (id, label, action, variant = "secondary") => {
      const primary = variant === "primary";
      const activate = cx => { if (!this.busy) action(cx); };
      return div().id(id).opacity(this.busy ? 0.75 : 1).transition("opacity", 110).role("button").tab_index(0).px(9).py(5).rounded(5).text_size(13)
        .when(variant !== "quiet", el => el.bg(primary ? t.accent : t.surface)).text_color(primary ? t.accent_foreground : t.foreground)
        .border_1().border_color(variant === "quiet" ? "#00000000" : primary ? t.accent : t.border)
        .cursor_pointer().hover(style => style.bg(primary ? t.accent : t.hover))
        .focus(style => style.border_color(t.foreground))
        .on_key_down((e, cx) => {
          if (e.key === "enter" || e.key === "space") { cx.stop_propagation(); activate(cx); }
        }).on_click((_event, cx) => activate(cx)).child(label);
    };
    const header = h_flex().flex_none().px(18).py(10).gap(12).items_center().bg(t.foreground).text_color(t.surface)
      .border_b(1).border_color(t.border)
      .child(div().font_semibold().text_size(17).child(named("layers", "Workspace")))
      .child(div().w(1).h(14).bg(t.border))
      .child(div().text_size(13).child(config.profile).flex_1().min_w(0).text_ellipsis());
    const body = v_flex().id("camp-scroll").flex_1().min_h(0).overflow_y_scrollbar();
    const page = v_flex().w_full().max_w(800).px(this.width < 620 ? 16 : 28).py(26).gap(14);
    const compact = this.width < 620;
    const showReader = Boolean(this.document);
    const dashboard = !showReader && !compact;
    const home = v_flex().min_w(0).id("workspace-home").overflow_y_scrollbar().bg(t.raised).px(12).py(18).gap(10);
    const reader = v_flex().flex_1().min_w(0).min_h(0).bg(t.surface);

    const outline = v_flex().gap(2);
    home.child(meta("WORKSPACES").font_semibold().px(8));
    const canBind = Boolean(this.context) && !this.context.includes("/");
    const binding = canBind ? shared(this.bindingKey) : null;
    for (const entry of this.available) {
      const space = entry.id;
      const tree = this.trees.get(space);
      const renderBranch = (path, depth) => {
        if (!tree?.expanded.has(path)) return;
        const branch = tree.branches.get(path);
        if (!branch) return;
        for (const node of branch.nodes) {
          const name = node.title || node.path.split("/").pop();
          const folder = node.entry_type !== "document";
          const open = tree.expanded.has(node.path);
          const selected = this.document?.space === space && this.document.node.id === node.id && Boolean(node.id);
          const row = h_flex().gap(2).items_center().ml(Math.min(depth, 8) * 10);
          if (folder) row.child(button("branch-" + space + node.path, icon(open ? "chevron-down" : "chevron-right", 12),
            cx => this.toggleBranch(cx, space, node.path), "quiet")
            .accessibility_label((open ? "Collapse " : "Expand ") + node.path));
          const select = cx => {
            if (!node.id) { this.toggleBranch(cx, space, node.path); return; }
            if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
            this.openDocument(cx, { id: node.id, path: node.path, title: node.title }, false, space);
          };
          row.child(button("node-" + space + node.path, named(folder ? "folder" : "file-text", name), select, selected ? "primary" : "quiet").min_w(0).flex_1()
            .when(!folder, el => el.ml(28)).accessibility_label((node.id ? "Open document " : "Toggle branch ") + node.path));
          outline.child(row);
          if (folder) renderBranch(node.path, depth + 1);
        }
        if (branch.cursor) outline.child(button("more-" + space + path, "Load more in " + path,
          cx => this.fetchBranch(cx, space, path, true), "quiet"));
        else if (!branch.nodes.length) outline.child(meta("Empty branch").pl(28 + depth * 14));
      };
      const open = tree?.expanded.has("/");
      const workspaceRow = h_flex().gap(2).items_center()
        .child(button("space-" + space, named(open ? "chevron-down" : "chevron-right", space),
          cx => this.toggleBranch(cx, space, "/"), "quiet").font_semibold().flex_1().min_w(0));
      if (canBind) {
        const bound = binding?.space === space && binding?.profile === config.profile && binding?.server === config.server;
        const menuOpen = this.workspaceMenu === space;
        const label = space + (bound ? " is the default for new agents. Workspace options" : " workspace options");
        workspaceRow.child(Popover.new("options-" + space).open(menuOpen).anchor("top_right")
          .on_open_change((visible, cx) => {
            if (visible || this.workspaceMenu === space) this.workspaceMenu = visible ? space : null;
            cx.notify();
          })
          .trigger(div().id("options-trigger-" + space).role("button").tab_index(0)
            .accessibility_label(label).tooltip(label).size(28).rounded(5)
            .flex().items_center().justify_center().text_color(bound ? t.accent : t.muted)
            .cursor_pointer().hover(style => style.bg(t.hover)).focus(style => style.bg(t.hover))
            .on_key_down((e, cx) => {
              if (e.key !== "enter" && e.key !== "space") return;
              cx.stop_propagation();
              this.workspaceMenu = menuOpen ? null : space;
              cx.notify();
            })
            .child(bound ? icon("pin", 14) : "⋯"))
          .content(v_flex().gap(4).p(5).rounded(7).border_1().border_color(t.border).bg(t.surface)
            .child(meta("New agents in this Herdr space").px(9).py(4))
            .child(button("camp-set-agent-space-" + space, bound ? "Clear agent default" : "Set as agent default", cx => {
              setShared(this.bindingKey, bound ? null : { profile: config.profile, server: config.server, space });
              this.workspaceMenu = null;
              cx.notify();
            }, "quiet"))));
      }
      outline.child(workspaceRow);
      renderBranch("/", 1);
    }
    if (this.cursor) outline.child(button("more-spaces", "More workspaces", cx => this.moreSpaces(cx)));
    if (!this.available.length && !this.busy && !this.error) outline.child(meta("No accessible workspaces."));
    home.child(outline);
    const activity = v_flex().gap(6)
      .child(h_flex().gap(8).items_center()
        .child(div().flex_1().text_size(dashboard ? 30 : 16).font_semibold().child("Recent activity"))
        .when(Boolean(this.space), row => row.child(button(
          "refresh-activity", svg("frame/settings/refresh.svg").size(14),
          cx => this.run(cx, () => this.loadActivity()), "quiet")
          .tooltip("Refresh Camp activity").accessibility_label("Refresh Camp activity"))))
      .when(Boolean(this.space), el => el.child(meta(this.space).pb(8)));
    const activityLabels = {
      created: "created", updated: "updated", moved: "moved", deleted: "deleted",
      restored: "restored", commented: "left a comment", replied: "replied",
    };
    for (const item of this.activity?.items ?? []) {
      const comment = item.action === "commented" || item.action === "replied";
      const stamp = new Date(item.time).toISOString();
      const entry = h_flex().gap(10).items_start()
        .child(div().p(5).rounded(6).bg(t.surface).text_color(t.accent)
          .child(icon(comment ? "discussion" : "file-text", 15)))
        .child(v_flex().flex_1().min_w(0).gap(2)
          .child(div().font_semibold().text_ellipsis().child(item.path))
          .child(meta(actorLabel(item.actor) + " " + (activityLabels[item.action] ?? "changed") + " · " +
            stamp.slice(0, 10) + " " + stamp.slice(11, 16) + " UTC")));
      activity.child(item.document_id ? button("event-" + item.revision, entry, cx => {
        if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
        this.openDocument(cx, { id: item.document_id, path: item.path }, false, this.space);
      }, "quiet") : div().px(10).py(6).child(entry));
    }
    if (!this.space) activity.child(meta("Select a workspace to see its activity."));
    else if (this.activityError) activity.child(meta(this.activityError).role("status"));
    else if (!this.activity) activity.child(meta("Loading Camp activity…"));
    else if (!this.activity.items.length) activity.child(meta(this.activity.truncated
      ? "No visible activity in recent commits." : "No activity yet."));
    if (this.document) {
      const { record, node, content, truncated, next_line } = this.document;
      const revision = this.document.revision;
      const path = record?.path ?? node.path;
      const segments = path.split("/").filter(Boolean);
      const heading = record?.title || node.title || segments.at(-1) || path;
      const location = [this.document.space, ...segments.slice(0, -1)].join("  /  ");
      reader.child(h_flex().flex_none().px(14).py(7).gap(6).items_center().border_b(1).border_color(t.border).child(meta(location).flex_1().min_w(0).text_ellipsis())
        .child(button("camp-refresh", svg("frame/settings/refresh.svg").size(14), cx => {
          if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
          this.openDocument(cx, { ...this.document.node, revision: "" });
        }, "quiet").tooltip("Load latest revision and comments").accessibility_label("Load latest revision and comments"))
        .when(!compact, row => row.child(button("expand-reader", this.fullscreen ? "Restore" : "Expand", cx => { this.fullscreen = !this.fullscreen; cx.notify(); }, "quiet")))
        .child(button("camp-back", "Close", cx => {
        if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
        this.fullscreen = false;
        this.document = null;
        this.clearReview();
        cx.notify();
      }, "quiet")));
      page.child(v_flex().gap(7).child(title(heading)).child(meta("Revision " + revision.slice(0, 8)).font_family("monospace")));

      const grouped = new Map();
      for (const message of this.review?.items ?? []) {
        const entries = grouped.get(message.thread_root) ?? [];
        entries.push(message);
        grouped.set(message.thread_root, entries);
      }
      const lines = content.split("\n");
      const currentThreads = [];
      const earlierThreads = [];
      for (const [id, messages] of grouped) {
        const root = messages.find(message => message.id === id);
        const replies = messages.filter(message => message.id !== id).sort((a, b) =>
          (a.created_at ?? "").localeCompare(b.created_at ?? "") || a.id.localeCompare(b.id));
        const thread = { id, anchor: root ?? replies[0], missingRoot: !root, messages: root ? [root, ...replies] : replies };
        if (thread.anchor.revision !== revision) earlierThreads.push(thread);
        else currentThreads.push(thread);
      }

      const composer = () => {
        const { anchor, pending, input } = this.draft;
        const scope = anchor.thread ? "Reply to thread" : anchor.start ?
          "Comment on " + lineLabel(anchor.start, anchor.end).toLowerCase() : "Comment on this document";
        return v_flex().p(12).gap(8).rounded(8).border_1().border_color(t.accent).bg(t.surface)
          .child(div().text_size(13).font_semibold().child(scope))
          .child(Textarea.new(input).accessibility_label(scope))
          .child(h_flex().gap(6).flex_wrap()
            .child(button("comment-post", pending ? "Retry post" : anchor.thread ? "Post reply" : "Post comment",
              cx => this.sendDraft(cx), "primary"))
            .child(button("comment-cancel", "Cancel", cx => { this.closeDraft(); cx.notify(); }, "quiet")));
      };
      const renderThread = ({ id, anchor: root, messages, missingRoot }, historical = false) => {
        const scope = root.start_line ? lineLabel(root.start_line, root.end_line) : "Whole document";
        const excerpt = !historical && root.start_line ? lines[root.start_line - 1]?.trim() : "";
        const card = v_flex().gap(8).px(14).py(12).border_t(1).border_color(t.border)
          .child(meta(historical ? scope + "  ·  " + root.revision.slice(0, 8) : scope))
          .when(Boolean(excerpt), el => el.child(meta(excerpt).pl(8).border_l(2).border_color(t.border).text_ellipsis()))
          .when(missingRoot, el => el.child(meta("Original comment is outside this page.")))
          .children(messages.map(message => v_flex().gap(3)
            .when(message.id !== id, el => el.ml(12).pl(10).border_l(1).border_color(t.border))
            .child(h_flex().id("author-" + message.id).tooltip(message.author).gap(7).items_center()
              .child(div().size(24).rounded(12).flex().items_center().justify_center()
                .bg(t.foreground).text_color(t.surface).child(icon("terminal", 14)))
              .child(div().text_size(13).font_semibold().child(actorLabel(message.author))))
            .child(div().child(message.text + (message.truncated ? "…" : "")))))
          .child(h_flex().gap(6).flex_wrap()
            .child(button("reply-" + id, "Reply", cx => this.startDraft(cx, { thread: id }), "quiet"))
            .when(historical, row => row.child(button("revision-" + id, "Open reviewed revision", cx => {
              if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
              this.openDocument(cx, { ...node, revision: root.revision });
            }))));
        return v_flex().gap(8).child(card)
          .when(this.draft?.anchor.thread === id, el => el.child(composer()));
      };

      const doc = this.document;
      const markdown = TextView.markdown("camp-markdown-" + node.id + "-" + revision, content)
        .raw_html(false).selectable(true).scrollable(false)
        .on_selection_change((selection, cx) => {
          if (this.document !== doc) return;
          const range = selection?.range;
          const anchor = range && range.end > range.start ? {
            revision,
            start: content.slice(0, range.start).split("\n").length,
            end: content.slice(0, range.end - 1).split("\n").length,
          } : null;
          if (anchor?.start === doc.selection?.start && anchor?.end === doc.selection?.end) return;
          doc.selection = anchor;
          cx.notify();
        });
      page.child(markdown);
      if (truncated && next_line) page.child(button("camp-more-text", "Read more", cx => this.openDocument(cx, node, true)));
      page.child(div().w_full().h(1).flex_none().bg(t.border));
      if (doc.selection && !this.draft) {
        const anchor = doc.selection;
        const label = "Comment on " + lineLabel(anchor.start, anchor.end).toLowerCase();
        page.child(button("comment-selection", named("discussion", label), cx => this.startDraft(cx, anchor))
          .self_start());
      }
      const discussion = v_flex().rounded(9).border_1().border_color(t.border).bg(t.surface)
        .when(grouped.size > 0, el => el.child(
          div().px(14).py(10).font_semibold().child(named("discussion", "Document discussion"))));
      const key = this.reviewKey();
      const issue = this.reviewIssue?.key === key ? this.reviewIssue : null;
      const posted = !this.draft && this.reviewPost?.key === key;
      if (posted) discussion.child(meta(this.reviewPost.label).role("status").px(12).py(8));
      if (issue) {
        const message = issue.append ? "Could not load more comments." :
          posted ? "Could not refresh comments." : "Could not load comments.";
        discussion.child(div().role("alert").px(12).py(8).child(message + " " + issue.reason));
        if (!issue.append && this.review?.items.length) {
          discussion.child(meta("Comments may be outdated.").px(12));
        }
        discussion.child(button("retry-review", "Retry loading comments", cx => this.retryReview(cx), "quiet")
          .self_start().ml(4));
      }
      if (this.draft && !this.draft.anchor.thread) {
        discussion.child(composer());
      }
      discussion.children(currentThreads.map(thread => renderThread(thread)));
      if (earlierThreads.length) discussion.child(v_flex()
        .child(meta("Earlier revisions").font_semibold().px(14).py(8).bg(t.raised))
        .children(earlierThreads.map(thread => renderThread(thread, true))));
      if (this.review?.cursor && (!issue || issue.append)) discussion.child(button("camp-more-review", "Load more comments",
        cx => this.run(cx, () => this.loadReview(true)), "quiet").self_start().ml(4));
      if (!this.draft || this.draft.anchor.thread) {
        discussion.child(button("comment-document", named("discussion", "Add a comment…"), cx =>
          this.startDraft(cx, { revision, start: 0, end: 0 }), "quiet")
          .px(12).py(7).text_color(t.muted).accessibility_label("Add a document comment")
          .tooltip("Comment on this document"));
      }
      page.child(discussion);
    }
    if (!dashboard) home.child(activity.pt(12).border_t(1).border_color(t.border));
    const layout = h_flex().flex_1().min_h(0).items_stretch()
      .when(!showReader || (!this.fullscreen && !compact), el => el.child(home
        .when(!compact, pane => pane.w(272).flex_none().border_r(1).border_color(t.border))
        .when(compact, pane => pane.flex_1())))
      .when(dashboard, el => el.child(v_flex().id("activity-scroll").flex_1().min_w(0)
        .overflow_y_scrollbar().p(28).child(activity.max_w(580))))
      .when(showReader, el => el.child(reader.child(body.items_center().child(page))));
    return v_flex().size_full().on_size_change((size, cx) => {
      if (this.width !== size.width) { this.width = size.width; cx.notify(); }
    }).bg(t.background).text_color(t.foreground)
      .child(header)
      .when(Boolean(this.notice), el => el.child(meta(this.notice).role("status").px(18).py(4)))
      .when(this.busy, el => el.child(meta("Loading…").px(18).py(4)))
      .when(Boolean(this.error), el => el.child(h_flex().gap(8).items_center().px(18).py(8).bg(t.raised)
        .child(div().role("alert").child(this.error))
        .when(!this.document && !this.available.length, row => row.child(button("retry-discovery", "Retry", cx => this.discover(cx))))))
      .child(layout);
  }

}
