import { View, div, svg } from "gpui-kit";
import { h_flex, v_flex, Textarea, TextareaState } from "gpui-base";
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

export default class Workspace extends View {
  init(_props, cx) {
    this.context = props()?.space ?? spaces().find(space => space.active)?.id ?? "";
    this.bindingKey = "camp.agent-space." + this.context;
    this.key = JSON.stringify(["camp-workspace", config.profile, config.server, this.context]);
    this.feedKey = this.key + ".activity";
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
    this.review = null;
    this.discussionOpen = false;
  }

  async camp(command, args) {
    const result = await exec(config.launcher, ["workspace", ...command.split(" "), "--profile", config.profile,
      "--json", "--expect-server", config.server, ...args], { timeout: 15000 });
    let outcome;
    try {
      outcome = JSON.parse(result.stdout);
    } catch {
      throw new Error("Camp returned an unreadable response.");
    }
    if (result.code !== 0) {
      switch (outcome.error_code) {
        case "denied": throw new Error("Access denied.");
        case "unavailable": throw new Error("Camp is unavailable.");
        case "conflict": throw new Error("The connection or workspace changed. Refresh and retry.");
        default: throw new Error("Camp could not complete the request.");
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
  }

  toggleBranch(cx, space, path) {
    const tree = this.trees.get(space);
    if (!tree) { this.run(cx, () => this.openSpace(space)); return; }
    this.space = space;
    if (tree.expanded.delete(path)) { cx.notify(); return; }
    if (tree.branches.has(path)) { tree.expanded.add(path); cx.notify(); return; }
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
      this.document = {
        ...page, node, space,
        content: append ? prior.content + (prior.next_separator ?? "") + page.content : page.content,
      };
      if (!append) {
        if (prior?.node.id !== node.id || prior?.revision !== page.revision) this.discussionOpen = true;
        this.review = null;
        await this.loadReview();
        this.recordActivity("Opened", space, node);
      }
    });
  }

  recordActivity(action, space, node) {
    const history = shared(this.feedKey) ?? [];
    const item = { action, space, id: node.id, path: node.path, time: Date.now() };
    if (action === "Opened" && history[0]?.id === node.id && history[0]?.space === space && history[0]?.action === action) return;
    setShared(this.feedKey, [item, ...history].slice(0, 40));
  }

  reviewArgs() {
    return ["--space", this.document.space, "--document", this.document.node.id];
  }

  async loadReview(append = false) {
    const args = this.reviewArgs();
    if (!append) {
      const session = await this.camp("review start", args);
      this.review = { session: session.session_id, items: [], cursor: "" };
    }
    const page = await this.camp("review list", [...args, "--session", this.review.session, "--cursor", this.review.cursor]);
    this.review.items.push(...page.items);
    this.review.cursor = page.cursor;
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
      const draft = this.draft;
      const text = draft.input.value();
      if (!text.trim()) throw new Error("Write a comment before posting.");
      if (draft.pending && text !== draft.pending.text) {
        throw new Error("The first send is unconfirmed. Restore the original text to retry.");
      }
      if (!draft.pending) {
        const session = await this.camp("review start", this.reviewArgs());
        draft.pending = { text, session: session.session_id };
      }
      const { session } = draft.pending;
      if (!/^[a-f0-9-]{36}$/.test(session)) throw new Error("Camp returned an invalid review session.");
      const path = appHome() + "/data/camp-review-drafts/" + session + ".txt";
      const stored = await readTextFile(path);
      if (stored === null) await writeTextFile(path, text, null);
      else if (stored !== text) throw new Error("The private draft changed.");
      const args = [...this.reviewArgs(), "--session", session, "--operation-id", "post-review", "--herdr-draft"];
      const { thread, revision, start, end } = draft.anchor;
      if (thread) args.push("--thread-root", thread);
      else args.push("--revision", revision, "--start-line", String(start), "--end-line", String(end));
      await this.camp(thread ? "review reply" : "review comment", args);
      this.recordActivity(thread ? "Replied" : "Commented", this.document.space, this.document.node);
      this.closeDraft();
      this.notice = thread ? "Reply posted." : "Comment posted.";
      await writeTextFile(path, "", text);
      await this.loadReview();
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
      outline.child(button("space-" + space, named(open ? "chevron-down" : "chevron-right", space),
        cx => this.toggleBranch(cx, space, "/"), "quiet").font_semibold());
      renderBranch("/", 1);
    }
    if (this.cursor) outline.child(button("more-spaces", "More workspaces", cx => this.moreSpaces(cx)));
    if (!this.available.length && !this.busy && !this.error) outline.child(meta("No accessible workspaces."));
    home.child(outline);
    const feed = v_flex().gap(6)
      .child(div().text_size(dashboard ? 30 : 16).font_semibold().child("Recent activity"))
      .child(meta("On this device").pb(8));
    const history = (shared(this.feedKey) ?? []).filter(item => this.available.some(space => space.id === item.space));
    for (const [index, item] of history.entries()) {
      feed.child(button("event-" + index, h_flex().gap(10).items_center()
        .child(div().p(5).rounded(6).bg(t.surface).text_color(t.accent)
          .child(icon(item.action === "Opened" ? "file-text" : "discussion", 15)))
        .child(v_flex().min_w(0).gap(2)
          .child(div().font_semibold().text_ellipsis().child(item.path.split("/").pop()))
          .child(meta(item.action + " · " + item.space + " · " + new Date(item.time).toISOString().slice(11, 16) + " UTC"))),
        cx => {
          if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
          this.openDocument(cx, { id: item.id, path: item.path }, false, item.space);
        }, "quiet"));
    }
    if (!history.length) feed.child(meta("Documents you open and comments you post appear here."));
    const activity = feed;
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
        this.review = null;
        cx.notify();
      }, "quiet")));
      page.child(v_flex().gap(7).child(title(heading)).child(meta("Revision " + revision.slice(0, 8)).font_family("monospace")));

      const grouped = new Map();
      for (const message of this.review?.items ?? []) {
        const entries = grouped.get(message.thread_root) ?? [];
        entries.push(message);
        grouped.set(message.thread_root, entries);
      }
      const documentThreads = [];
      const earlierThreads = [];
      const inlineThreads = new Map();
      for (const [id, messages] of grouped) {
        const root = messages.find(message => message.id === id) ?? messages[0];
        const thread = { id, root, messages: [root, ...messages.filter(message => message !== root)] };
        if (root.revision !== revision) earlierThreads.push(thread);
        else if (!root.start_line) documentThreads.push(thread);
        else {
          const atLine = inlineThreads.get(root.start_line) ?? [];
          atLine.push(thread);
          inlineThreads.set(root.start_line, atLine);
        }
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
      const renderThread = ({ id, root, messages }, historical = false) => {
        const scope = root.start_line ? lineLabel(root.start_line, root.end_line) : "Whole document";
        const card = v_flex().gap(10).p(14).rounded(9).bg(t.raised)
          .when(Boolean(root.start_line) || historical, el =>
            el.child(meta(historical ? scope + "  ·  " + root.revision.slice(0, 8) : scope)))
          .children(messages.map(message => v_flex().gap(3)
            .when(message.id !== id, el => el.ml(12).pl(10).border_l(1).border_color(t.border))
            .child(h_flex().id("author-" + message.id).tooltip(message.author).gap(7).items_center()
              .child(div().size(24).rounded(12).flex().items_center().justify_center()
                .bg(t.foreground).text_color(t.surface).child(icon("terminal", 14)))
              .child(div().text_size(13).font_semibold().child(message.author.replace(/^agent-([a-f0-9]{8})-[a-f0-9-]{27}$/, "Agent $1"))))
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

      const documentDraft = this.draft?.anchor.start === 0;
      const documentReply = documentThreads.some(thread => thread.id === this.draft?.anchor.thread);
      const showDiscussion = this.discussionOpen || documentReply;
      const discussion = v_flex().gap(8).py(12).border_t(1).border_b(1).border_color(t.border)
        .child(h_flex().gap(8).items_center().flex_wrap()
          .child(div().flex_1().text_size(15).font_semibold().child("Document discussion"))
          .when(documentThreads.length > 0, row => row.child(button("toggle-discussion",
            showDiscussion ? "Hide threads" : "Show " + documentThreads.length + (documentThreads.length === 1 ? " thread" : " threads"),
            cx => {
              if (documentReply) { this.error = "Finish or cancel the open reply first."; cx.notify(); return; }
              this.discussionOpen = !this.discussionOpen;
              cx.notify();
            }, "quiet")))
          .child(button("comment-document", "Comment on document", cx => {
            this.discussionOpen = true;
            this.startDraft(cx, { revision, start: 0, end: 0 });
          }, "primary")))
        .when(documentDraft, el => el.child(composer()))
        .when(showDiscussion, el => el.children(documentThreads.map(thread => renderThread(thread))));
      page.child(discussion);
      const lines = content.split("\n");
      let start = 0;
      for (let index = 0; index <= lines.length; index++) {
        if (index < lines.length && lines[index].trim()) continue;
        if (index > start) {
          const range = { revision, start: start + 1, end: index };
          const paragraph = lines.slice(start, index).join("\n");
          page.child(h_flex().gap(10).items_start().py(4)
            .child(meta(String(range.start)).font_family("monospace").w(20).flex_none())
            .child(div().flex_1().min_w(0).text_size(16).child(paragraph))
            .child(button("comment-" + range.start, icon("discussion"), cx => this.startDraft(cx, range), "quiet")
              .tooltip("Comment on " + lineLabel(range.start, range.end).toLowerCase()).accessibility_label("Comment on " + lineLabel(range.start, range.end).toLowerCase())));
        }
        for (let line = start + 1; line <= Math.min(index + 1, lines.length); line++) {
          for (const thread of inlineThreads.get(line) ?? []) page.child(renderThread(thread).ml(34));
        }
        if (this.draft?.anchor.start && this.draft.anchor.start === start + 1) {
          page.child(composer().ml(34));
        }
        start = index + 1;
      }
      if (truncated && next_line) page.child(button("camp-more-text", "Read more", cx => this.openDocument(cx, node, true)));
      if (earlierThreads.length) page.child(v_flex().gap(8).pt(12).border_t(1).border_color(t.border)
        .child(div().text_size(15).font_semibold().child("Earlier revisions"))
        .children(earlierThreads.map(thread => renderThread(thread, true))));
      if (this.review?.cursor) page.child(button("camp-more-review", "Load more comments", cx => this.run(cx, () => this.loadReview(true))));
    }
    if (this.space) {
      const serving = shared(this.bindingKey);
      home.child(h_flex().flex_wrap().gap(8)
        .when(Boolean(this.context) && !this.context.includes("/"), row => row.child(button(
          "camp-set-agent-space",
          serving?.space === this.space && serving?.profile === config.profile && serving?.server === config.server
            ? "Clear space for new agents" : "Use " + this.space + " for new agents",
          cx => {
            const same = serving?.space === this.space && serving?.profile === config.profile && serving?.server === config.server;
            setShared(this.bindingKey, same ? null : { profile: config.profile, server: config.server, space: this.space });
            cx.notify();
          },
        ))));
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
