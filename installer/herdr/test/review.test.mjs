import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const source = readFileSync(new URL("../mod/main.js", import.meta.url), "utf8");
const reasons = { denied: "Access denied.", unavailable: "Camp is unavailable." };
const ok = value => ({ code: 0, stdout: JSON.stringify(value) });
const failure = error_code => ({
  code: { denied: 3, unavailable: 4, review_rejected: 2 }[error_code],
  stdout: JSON.stringify({ error_code }),
});
const message = (id, revision) => ({ id, revision, text: "note " + id, author: "test", thread_root: id });

// Exercise the shipped module through its rendered controls without a desktop or profile.
async function fixture() {
  const ui = { files: new Map(), calls: [], buttons: new Map(), labels: [], roles: [] };
  function widget() {
    let id;
    const element = new Proxy({}, {
      get: (_, method) => (...args) => {
        const [value] = args;
        if (method === "id") id = value;
        if (method === "child" && typeof value === "string") ui.labels.push(value);
        if (method === "role") ui.roles.push(value);
        if (method === "on_click") ui.buttons.set(id, value);
        if (method === "on_key_down") ui.buttons.set(id + ":key", value);
        if (method === "on_selection_change") ui.select = value;
        if (method === "when" && value) args[1](element);
        return element;
      },
    });
    return element;
  }

  let serial = 0;
  async function exec(_, args) {
    const cmd = args[1] === "review" ? args[2] : args[1];
    const get = key => args.includes("--" + key) ? args[args.indexOf("--" + key) + 1] : "";
    const space = get("space"), doc = get("document");
    const call = { cmd, space, doc, cursor: get("cursor"), session: get("session") };
    ui.calls.push(call);
    const override = await ui.intercept?.(call, args);
    if (override) return override;
    switch (cmd) {
      case "map": return ok(space ? {
        nodes: ["a", "b", "c"].map(id => ({ id, path: "/" + id, entry_type: "document" })),
      } : { spaces: [{ id: "one" }, { id: "two" }] });
      case "activity": return ok({ items: ["a", "b"].map(id => ({
        document_id: id, path: "/" + id, revision: id, actor: "test", action: "updated", time: "2026-01-01",
      })) });
      case "read": return ok({ revision: get("revision") || "current", content: space + "\n" + doc });
      case "start": return ok({ session_id: "00000000-0000-4000-8000-" + String(++serial).padStart(12, "0") });
      case "list": return ok({
        items: doc === "c" ? [] : [message(space + doc + call.cursor, "prior")],
        cursor: ui.paged && !call.cursor ? "next" : "",
      });
      default: throw new Error("Unexpected command " + cmd);
    }
  }

  const imports = {
    "gpui-kit": { View: class {}, div: widget, svg: widget },
    "gpui-base": { h_flex: widget, v_flex: widget, Popover: null, TextView: { markdown: widget },
      Textarea: { new: widget }, TextareaState: { new: () => ({ focus() {}, release() {}, value: () => ui.text }) } },
    herdr: { checking: () => false, exec, props: () => ({}), spaces: () => [], theme: () => ({}),
      shared: () => null, setShared() {}, appHome: () => "/test", readTextFile: async path => ui.files.get(path) ?? null,
      writeTextFile: async (path, text, prior) => {
        assert.equal(ui.files.get(path) ?? null, prior);
        ui.files.set(path, text);
      } },
    "./connection.js": { default: { profile: "test", server: "mock", launcher: "mock" } },
  };
  const mod = new vm.SourceTextModule(source);
  await mod.link(name => new vm.SyntheticModule(Object.keys(imports[name]), function () {
    for (const [key, value] of Object.entries(imports[name])) this.setExport(key, value);
  }));
  await mod.evaluate();
  const view = ui.view = new mod.namespace.default();
  const cx = { notify() {}, stop_propagation() {}, spawn(fn) { ui.work = fn(cx); } };
  view.width = 980;
  view.init({}, cx);
  await ui.work;
  ui.draw = () => {
    ui.labels = [];
    ui.roles = [];
    ui.buttons.clear();
    view.render();
  };
  ui.press = (id, key) => {
    ui.draw();
    assert.ok(ui.buttons.has(id), id);
    ui.buttons.get(key ? id + ":key" : id)({ key }, cx);
  };
  ui.click = async id => {
    ui.calls = [];
    ui.press(id);
    await ui.work;
    ui.draw();
    assert.equal(view.busy, false);
  };
  ui.commands = () => ui.calls.map(c => c.cmd);
  ui.shown = text => ui.labels.includes(text);
  await ui.click("space-one");
  return ui;
}

test("empty discussion", async () => {
  const ui = await fixture();
  await ui.click("node-one/c");
  assert.deepEqual(ui.commands(), ["read", "start", "list"]);
  assert.equal(ui.view.review.items.length, 0);
  assert.ok(!ui.buttons.has("retry-review") && !ui.view.error);
});

test("first page and feed", async () => {
  for (const doc of ["a", "b"]) for (const via of ["node-one/", "event-"]) {
    for (const phase of ["start", "list"]) for (const [code, reason] of Object.entries(reasons)) {
      const ui = await fixture();
      await ui.click("node-one/" + (doc === "a" ? "b" : "a"));
      ui.intercept = c => c.cmd === phase && failure(code);
      await ui.click(via + doc);
      const before = ui.view.document;
      assert.deepEqual([before.space, before.node.id, before.revision, before.content],
        ["one", doc, "current", "one\n" + doc]);
      await ui.click("refresh-activity");
      assert.deepEqual(ui.commands(), ["activity"]);
      assert.ok(ui.shown("Could not load comments. " + reason));
      assert.ok(ui.roles.includes("alert") && ui.shown("Retry loading comments"));
      assert.ok(!ui.labels.some(label => label.startsWith("note ")));
      ui.intercept = null;
      await ui.click("retry-review");
      assert.deepEqual(ui.commands(), ["start", "list"]);
      assert.ok(ui.calls.every(c => c.space === "one" && c.doc === doc));
      assert.equal(ui.view.document, before);
      assert.equal(ui.view.reviewIssue, null);
      assert.deepEqual(ui.labels.filter(label => label.startsWith("note ")), ["note one" + doc]);
    }
  }
});

test("pinned revision", async () => {
  for (const phase of ["start", "list"]) for (const code of Object.keys(reasons)) for (const draft of [true, false]) {
    const ui = await fixture();
    await ui.click("node-one/a");
    ui.intercept = c => c.cmd === phase && failure(code);
    await ui.click("revision-onea");
    const doc = ui.view.document;
    assert.equal(doc.revision, "prior");
    ui.select({ range: { start: 0, end: 2 } }, { notify() {} });
    const selection = doc.selection;
    assert.ok(selection);
    if (draft) {
      ui.text = "draft";
      await ui.click("comment-selection");
      const open = ui.view.draft;
      await ui.click("retry-review");
      assert.deepEqual(ui.calls, []);
      assert.equal(ui.view.draft, open);
      assert.equal(open.input.value(), ui.text);
      assert.equal(open.anchor, selection);
      await ui.click("comment-cancel");
    }
    await ui.click("retry-review");
    assert.ok(ui.shown("Could not load comments. " + reasons[code]));
    ui.intercept = null;
    await ui.click("retry-review");
    assert.deepEqual(ui.commands(), ["start", "list"]);
    assert.equal(ui.view.document, doc);
    assert.equal(doc.selection, selection);
    assert.ok(ui.shown("note onea"));
  }
});

test("discussion belongs to the displayed space, even if the feed changes", async () => {
  const ui = await fixture();
  ui.intercept = c => c.cmd === "list" && failure("denied");
  await ui.click("node-one/a");
  const original = ui.view.document;
  await ui.click("space-two");
  ui.intercept = c => c.cmd === "read" && failure("unavailable");
  await ui.click("event-a");
  assert.equal(ui.view.document, original);
  assert.ok(ui.shown("Camp is unavailable.") && ui.shown("Could not load comments. Access denied."));
  ui.intercept = null;
  await ui.click("retry-review");
  assert.deepEqual(ui.calls.map(c => c.space), ["one", "one"]);
  assert.ok(ui.shown("note onea"));
  ui.intercept = c => c.cmd === "list" && failure("denied");
  await ui.click("event-a");
  assert.equal(ui.view.document.space, "two");
  assert.ok(!ui.shown("note onea"));
  await ui.click("node-two/c");
  ui.intercept = null;
  await ui.click("node-two/c");
  assert.ok(!ui.buttons.has("retry-review"));
});

test("scope and close", async () => {
  for (const phase of ["start", "list", "more"]) for (const code of ["", ...Object.keys(reasons)]) {
    for (const key of ["", "enter", "space"]) {
      const ui = await fixture();
      if (phase === "more") {
        ui.paged = true;
        await ui.click("node-one/a");
      }
      const gate = Promise.withResolvers(), reached = Promise.withResolvers();
      ui.intercept = async c => {
        if (c.cmd !== (phase === "start" ? "start" : "list")) return;
        reached.resolve();
        await gate.promise;
        if (code) return failure(code);
      };
      ui.press(phase === "more" ? "camp-more-review" : "node-one/a");
      await reached.promise;
      const active = ui.view.document, count = ui.calls.length;
      ui.press("camp-back", key);
      ui.press("event-b", key);
      assert.equal(ui.calls.length, count);
      assert.equal(ui.view.document, active);
      gate.resolve();
      await ui.work;
      ui.press("camp-back", key);
      ui.draw();
      assert.equal(ui.view.document, null);
      assert.equal(ui.view.review, null);
      assert.ok(!ui.roles.includes("alert") && !ui.shown("note onea"));
      ui.intercept = null;
      await ui.click("event-b");
      assert.ok(ui.shown("note oneb") && !ui.shown("note onea"));
    }
  }
});

test("ignore late success or failure after reset", async () => {
  for (const result of [ok({ items: [message("old", "current")] }), failure("denied")]) {
    const ui = await fixture();
    const gate = Promise.withResolvers(), reached = Promise.withResolvers();
    ui.intercept = c => {
      if (c.cmd === "list") {
        reached.resolve();
        return gate.promise;
      }
    };
    ui.press("node-one/a");
    await reached.promise;
    ui.view.reset();
    gate.resolve(result);
    await ui.work;
    ui.draw();
    assert.equal(ui.view.review, null);
    assert.ok(!ui.view.error && !ui.view.reviewIssue);
  }
});

test("more text preserves the discussion warning", async () => {
  const ui = await fixture();
  ui.intercept = c => c.cmd === "read" ? ok({ content: "a", truncated: true, next_line: 2, revision: "r" })
    : c.cmd === "list" && failure("denied");
  await ui.click("node-one/a");
  ui.intercept = c => c.cmd === "read" && ok({ content: "b", revision: "r" });
  await ui.click("camp-more-text");
  assert.equal(ui.view.document.content, "ab");
  assert.ok(ui.shown("Could not load comments. Access denied."));
});

test("cursor and restart", async () => {
  for (const restart of [true, false]) for (const code of Object.keys(reasons)) {
    const ui = await fixture();
    ui.paged = true;
    await ui.click("node-one/a");
    const original = ui.view.review;
    ui.intercept = c => c.cursor && c.session === original.session && failure(code);
    await ui.click("camp-more-review");
    assert.ok(ui.shown("Could not load more comments. " + reasons[code]));
    assert.equal(ui.view.review.cursor, "next");
    assert.equal(ui.view.review.items.length, 1);
    if (restart) {
      await ui.click("camp-more-review");
      assert.deepEqual(ui.commands(), ["list"]);
      await ui.click("retry-review");
      assert.deepEqual(ui.commands(), ["start", "list"]);
      assert.notEqual(ui.view.review.session, original.session);
    }
    ui.intercept = null;
    ui.calls = [];
    ui.press("camp-more-review");
    ui.press("camp-more-review");
    await ui.work;
    assert.deepEqual(ui.commands(), ["list"]);
    assert.equal(ui.calls[0].cursor, "next");
    assert.deepEqual(Array.from(ui.view.review.items, m => m.id), ["onea", "oneanext"]);
    assert.equal(ui.view.reviewIssue, null);
  }
});

const anchors = ["document", "selection", "reply"];
async function posting(anchor = "document") {
  const ui = await fixture();
  await ui.click("node-one/a");
  ui.posts = [];
  ui.text = "draft contents";
  ui.compose = async () => {
    if (anchor === "selection") ui.select({ range: { start: 4, end: 5 } }, { notify() {} });
    await ui.click(anchor === "reply" ? "reply-onea" : "comment-" + anchor);
  };
  ui.intercept = (call, args) => {
    const { cmd, session, cursor } = call;
    if (cmd === "activity") {
      if (ui.feed === "broken") return { code: 0, stdout: "{" };
      return ok({ items: ui.feed === "event" ? [{
        action: "commented", actor: "test", path: "/a", document_id: "a", revision: "sent", time: "2026-01-01",
      }] : [] });
    }
    if (cmd === "comment" || cmd === "reply") {
      const file = "/test/data/camp-review-drafts/" + session + ".txt";
      ui.posts.push({ args: Array.from(args), session, text: ui.files.get(file) });
      if (ui.refuse) return failure(ui.refuse);
      ui.sent = { ...message("sent" + ui.posts.length, "current"), text: ui.files.get(file) };
      if (cmd === "reply") ui.sent.thread_root = "onea";
      return ok({ status: "committed", id: ui.sent.id });
    }
    if (ui.sent && !ui.view.draft && cmd === ui.phase) return failure(ui.code);
    if (ui.sent && cmd === "list") {
      const items = cursor ? [] : [message("onea", "prior")];
      if (!ui.later || cursor) items.push(ui.sent);
      return ok({ items, cursor: ui.later && !cursor ? "next" : "" });
    }
  };
  await ui.compose();
  return ui;
}

test("receipt and feed", async () => {
  for (const anchor of anchors) for (const phase of ["start", "list"]) {
    for (const [code, reason] of Object.entries(reasons)) for (const feed of ["empty", "event", "broken"]) {
      const ui = await posting(anchor);
      Object.assign(ui, { code, phase, feed });
      const label = anchor === "reply" ? "Reply posted." : "Comment posted.";
      function check() {
        assert.equal(ui.labels.filter(text => text === label).length, 1);
        assert.ok(ui.shown("Could not refresh comments. " + reason));
        assert.ok(ui.shown("Comments may be outdated.") && ui.shown("note onea"));
        assert.equal(ui.view.draft, null);
        assert.deepEqual([...ui.files.values()], [""]);
      }
      await ui.click("comment-post");
      check();
      await ui.click("refresh-activity");
      assert.deepEqual(ui.commands(), ["activity"]);
      check();
      if (feed === "broken") {
        assert.ok(ui.shown("Camp returned an unreadable response."));
        ui.feed = "empty";
        await ui.click("refresh-activity");
        assert.ok(!ui.view.activityError);
        check();
      }
      await ui.click("retry-review");
      check();
      ui.phase = "";
      await ui.click("retry-review");
      assert.deepEqual(ui.commands(), ["start", "list"]);
      assert.equal(ui.posts.length, 1);
      assert.equal(ui.posts[0].text, ui.text);
      assert.equal(ui.labels.filter(text => text === ui.text).length, 1);
      assert.ok(!ui.shown(label) && !ui.view.reviewIssue);
    }
  }
});

test("next post owns its result", async () => {
  for (const phase of ["start", "list"]) for (const code of Object.keys(reasons)) {
    for (const refused of [true, false]) {
      const ui = await posting();
      Object.assign(ui, { phase, code });
      await ui.click("comment-post");
      assert.ok(ui.shown("Comment posted."));
      await ui.compose();
      if (refused) ui.refuse = code;
      await ui.click("comment-post");
      assert.notEqual(ui.posts[0].session, ui.posts[1].session);
      await ui.click("refresh-activity");
      assert.ok(ui.view.reviewIssue);
      if (refused) {
        assert.ok(!ui.shown("Comment posted.") && !ui.shown("Reply posted."));
        assert.ok(ui.shown("Retry post"));
        assert.equal(ui.view.draft.pending.text, ui.text);
        assert.equal(ui.view.reviewPost, null);
      } else {
        assert.equal(ui.view.reviewPost.session, ui.posts[1].session);
        assert.equal(ui.labels.filter(text => text === "Comment posted.").length, 1);
      }
    }
  }
});

test("empty new attempt cannot revive the previous receipt", async () => {
  const ui = await posting();
  ui.phase = "list";
  ui.code = "denied";
  await ui.click("comment-post");
  await ui.compose();
  ui.text = "";
  await ui.click("comment-post");
  assert.deepEqual(ui.calls, []);
  await ui.click("comment-cancel");
  assert.ok(!ui.shown("Comment posted.") && ui.view.reviewIssue);
});

test("a confirmed comment on a later page stays acknowledged until visible", async () => {
  const ui = await posting();
  ui.later = true;
  await ui.click("comment-post");
  await ui.click("refresh-activity");
  assert.ok(ui.shown("Comment posted.") && !ui.shown(ui.text));
  await ui.click("camp-more-review");
  assert.ok(ui.shown(ui.text) && !ui.shown("Comment posted."));
  assert.equal(ui.posts.length, 1);
});

test("normal, unconfirmed and rejected posts", async () => {
  for (const anchor of anchors) for (const code of ["", "denied", "unavailable", "review_rejected"]) {
    const ui = await posting(anchor);
    ui.refuse = code;
    await ui.click("comment-post");
    const first = ui.posts[0];
    assert.equal(first.text, ui.text);
    assert.ok(first.args.includes("post-review") && !first.args.includes(ui.text));
    if (code) {
      const pending = code !== "review_rejected";
      await ui.click("refresh-activity");
      assert.equal(ui.shown("Retry post"), pending);
      assert.equal(Boolean(ui.view.draft.pending), pending);
      assert.ok(!ui.shown("Comment posted.") && !ui.shown("Reply posted."));
      ui.refuse = "";
      ui.text = "edited";
      if (pending) {
        await ui.click("comment-post");
        assert.deepEqual(ui.calls, []);
        ui.text = first.text;
      }
      await ui.click("comment-post");
      if (pending) assert.deepEqual(ui.posts[1], first);
      else assert.notEqual(ui.posts[1].session, first.session);
    }
    assert.ok(ui.shown(anchor === "reply" ? "Reply posted." : "Comment posted."));
    assert.equal(ui.view.draft, null);
    assert.ok(ui.shown(ui.text));
  }
});

test("an incomplete receipt must not confirm a post", async () => {
  const ui = await posting();
  const respond = ui.intercept;
  ui.intercept = (call, args) => call.cmd === "comment" ? ok({}) : respond(call, args);
  await ui.click("comment-post");
  assert.ok(!ui.shown("Comment posted."));
  assert.ok(ui.shown("Retry post"));
  assert.equal(ui.view.draft.pending.text, ui.text);
});

test("do not display private transport details", async () => {
  const ui = await fixture();
  ui.intercept = c => {
    if (c.cmd === "list") throw new Error("private diagnostic");
  };
  await ui.click("node-one/a");
  assert.ok(ui.shown("Could not load comments. Could not reach Camp."));
  assert.ok(!ui.labels.join(" ").includes("private diagnostic"));
});

test("cancel dismisses only the draft warning", async () => {
  const ui = await fixture();
  ui.intercept = c => c.cmd === "list" && failure("denied");
  await ui.click("node-one/a");
  await ui.click("comment-document");
  await ui.click("retry-review");
  const guard = "Finish or cancel the open comment first.";
  assert.ok(ui.shown(guard));
  await ui.click("comment-cancel");
  assert.ok(!ui.shown(guard));
  assert.ok(ui.shown("Could not load comments. Access denied."));
  await ui.click("camp-back");
  assert.ok(!ui.roles.includes("alert"));
});

test("post failures never expose transport or file details", async () => {
  for (const phase of ["comment", "file", "activity"]) {
    const ui = await posting();
    const respond = ui.intercept;
    const secret = "private diagnostic";
    ui.intercept = (call, args) => {
      if (call.cmd === phase) throw new Error(secret + call.session);
      return respond(call, args);
    };
    if (phase === "file") ui.files.get = () => { throw new Error(secret); };
    await ui.click("comment-post");
    assert.ok(!ui.labels.join(" ").includes(secret));
    assert.ok(ui.shown(phase === "activity" ? "Could not load Camp activity." : "Could not complete the action."));
    assert.equal(ui.shown("Retry post"), phase === "comment");
    assert.equal(ui.shown("Comment posted."), phase === "activity");
  }
});
