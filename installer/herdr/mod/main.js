import { View, div } from "gpui-kit";
import { h_flex, v_flex, Textarea, TextareaState } from "gpui-base";
import { appHome, checking, exec, props, readTextFile, setShared, shared, spaces, theme, writeTextFile } from "herdr";
import config from "./connection.js";

const reviewPath = "/discussions/review-v1";

function visibleNodes(nodes, path) {
  return (nodes ?? []).filter(node =>
    node.path !== path && node.path !== reviewPath && !node.path.startsWith(reviewPath + "/"));
}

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
    this.path = "/";
    this.nodes = [];
    this.cursor = "";
    this.document = null;
    this.review = null;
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
    this.path = "/";
    this.nodes = visibleNodes(page.nodes, "/");
    this.cursor = page.cursor ?? "";
    setShared(this.key, space);
  }

  openBranch(cx, path, append = false) {
    this.run(cx, async () => {
      const args = ["--space", this.space, "--path", path];
      if (append) args.push("--cursor", this.cursor);
      const page = await this.camp("map", args);
      this.path = path;
      const children = visibleNodes(page.nodes, path);
      this.nodes = append ? [...this.nodes, ...children] : children;
      this.cursor = page.cursor ?? "";
    });
  }

  openDocument(cx, node, append = false) {
    this.run(cx, async () => {
      const args = ["--space", this.space, "--document", node.id];
      const prior = this.document;
      if (node.revision && !append) args.push("--revision", node.revision);
      if (append) args.push("--revision", prior.revision, "--line", String(prior.next_line),
        "--offset", String(prior.next_offset ?? 0));
      const page = await this.camp("read", args);
      this.document = {
        ...page, node,
        content: append ? prior.content + (prior.next_separator ?? "") + page.content : page.content,
      };
      if (!append) await this.loadReview();
    });
  }

  reviewArgs() {
    return ["--space", this.space, "--document", this.document.node.id];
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
    this.draft = { anchor, input: TextareaState.new({ placeholder: "Leave a comment", rows: 4 }) };
    this.draft.input.focus();
    cx.notify();
  }

  closeDraft(cx) {
    this.draft.input.release();
    this.draft = null;
    cx.notify();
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
      this.closeDraft(cx);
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
    const button = (id, label, action) => div().id(id).px(8).py(5).rounded(5)
      .cursor_pointer().hover(style => style.bg(t.raised))
      .on_click((_event, cx) => { if (!this.busy) action(cx); }).child(label);
    const header = h_flex().gap(6).items_center()
      .child(div().flex_1().font_semibold().child(this.space || "Camp"))
      .child(button("camp-refresh", "Refresh", cx => {
        if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
        if (this.document) this.openDocument(cx, { id: this.document.node.id, path: this.document.node.path });
        else if (this.space) this.openBranch(cx, this.path);
        else this.discover(cx);
      }));
    const body = v_flex().id("camp-scroll").flex_1().min_h(0).overflow_y_scrollbar().gap(4);
    if (this.document) {
      const { record, node, content, truncated, next_line } = this.document;
      body.child(button("camp-back", "Back to tree", cx => {
        if (this.draft) { this.error = "Finish or cancel the open comment first."; cx.notify(); return; }
        this.document = null;
        this.review = null;
        cx.notify();
      })).child(div().text_color(t.muted).child(record?.path ?? node.path));
      const revision = this.document.revision;
      body.child(button("comment-document", "Comment on document", cx => this.startDraft(cx, { revision, start: 0, end: 0 })));
      const threads = new Map();
      for (const message of this.review?.items ?? []) {
        const entries = threads.get(message.thread_root) ?? [];
        entries.push(message);
        threads.set(message.thread_root, entries);
      }
      const composer = () => v_flex().p(8).gap(4).bg(t.raised).child(Textarea.new(this.draft.input))
        .child(h_flex().gap(6).child(button("comment-post", "Post comment", cx => this.sendDraft(cx)))
          .child(button("comment-cancel", "Cancel", cx => this.closeDraft(cx))));
      const showThreads = (atLine) => {
        for (const [thread, entries] of threads) {
          const first = entries.find(message => message.id === thread) ?? entries[0];
          const fragments = first.revision === revision && first.start_line;
          const destination = fragments ? first.start_line : 0;
          if (destination !== atLine) continue;
          const anchor = first.start_line ? "Lines " + first.start_line + "–" + first.end_line : "Document";
          const historical = first.revision !== revision;
          body.child(v_flex().p(8).gap(4).bg(t.raised)
            .child(div().text_color(t.muted).child(anchor))
            .children(entries.map(message => v_flex().gap(3)
              .child(div().text_color(t.muted).child(message.author))
              .child(div().child(message.text + (message.truncated ? "…" : "")))))
            .when(historical, card => card.child(button("revision-" + thread, "Open reviewed revision",
              cx => this.openDocument(cx, { ...node, revision: first.revision }))))
            .child(button("reply-" + thread, "Reply", cx => this.startDraft(cx, { thread }))));
          if (this.draft?.anchor.thread === thread) body.child(composer());
        }
      };
      showThreads(0);
      if (this.draft?.anchor.start === 0) body.child(composer());
      const lines = content.split("\n");
      let start = 0;
      for (let index = 0; index <= lines.length; index++) {
        if (index < lines.length && lines[index].trim()) continue;
        if (index > start) {
          const range = { revision, start: start + 1, end: index };
          body.child(div().child(lines.slice(start, index).join("\n")))
            .child(button("comment-" + range.start, "Comment", cx => this.startDraft(cx, range)));
          for (let line = range.start; line <= range.end; line++) showThreads(line);
          if (this.draft?.anchor.start === range.start) body.child(composer());
        }
        start = index + 1;
      }
      if (truncated && next_line) body.child(button("camp-more-text", "Read more", cx => this.openDocument(cx, node, true)));
      if (this.review?.cursor) body.child(button("camp-more-review", "Load more comments", cx => this.run(cx, () => this.loadReview(true))));
    } else if (this.space) {
      const parent = this.path.slice(0, this.path.lastIndexOf("/")) || "/";
      const serving = shared(this.bindingKey);
      body.child(h_flex().gap(8)
        .child(button("camp-spaces", "Choose space", cx => this.discoverSpaces(cx)))
        .when(Boolean(this.context) && !this.context.includes("/"), row => row.child(button(
          "camp-set-agent-space",
          serving?.space === this.space && serving?.profile === config.profile && serving?.server === config.server
            ? "Clear space for new agents" : "Use for new agents",
          cx => {
            const same = serving?.space === this.space && serving?.profile === config.profile && serving?.server === config.server;
            setShared(this.bindingKey, same ? null : { profile: config.profile, server: config.server, space: this.space });
            cx.notify();
          },
        )))).child(div().text_color(t.muted).child(this.path));
      if (this.path !== "/") body.child(button("camp-parent", "Parent branch", cx => this.openBranch(cx, parent)));
      for (const node of this.nodes) {
        const row = h_flex().gap(4);
        if (node.entry_type !== "document") row.child(button("branch-" + node.path,
          node.id ? "Expand" : node.path, cx => this.openBranch(cx, node.path)));
        if (node.id) row.child(button("doc-" + node.id, node.title || node.path, cx => this.openDocument(cx, { id: node.id, path: node.path })));
        body.child(row);
      }
      if (!this.nodes.length && !this.cursor && !this.busy) body.child(div().child("No documents in this branch."));
      if (this.cursor) body.child(button("camp-more-tree", "Load more", cx => this.openBranch(cx, this.path, true)));
    } else {
      for (const space of this.available) {
        body.child(button("space-" + space.id, space.id, cx => this.run(cx, () => this.openSpace(space.id))));
      }
      if (!this.available.length && !this.cursor && !this.busy && !this.error) body.child(div().child("No accessible spaces."));
      if (this.cursor) body.child(button("camp-more-spaces", "Load more", cx => this.moreSpaces(cx)));
    }
    return v_flex().size_full().p(12).gap(8).bg(t.surface).text_color(t.foreground)
      .child(header)
      .when(this.busy, el => el.child(div().text_color(t.muted).child("Loading…")))
      .when(Boolean(this.error), el => el.child(div().child(this.error)))
      .child(body);
  }

  discoverSpaces(cx) {
    setShared(this.key, null);
    this.discover(cx);
  }
}
