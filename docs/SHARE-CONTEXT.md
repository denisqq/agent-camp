---
slug: /share-context-claude-code-codex
sidebar_label: Share context across agents
title: Share context between Claude Code and Codex
description: 'Connect Claude Code, Codex, and Cursor to one self-hosted MCP workspace. Save decisions and a handoff, then continue work in another agent session.'
---

# Share context between Claude Code and Codex

Agent Camp gives Claude Code, Codex, and Cursor a shared, versioned workspace
through the Model Context Protocol (MCP). Use it to carry plans, decisions, and
handoffs between tools and sessions without copying an entire conversation.

Camp shares documents, not a model's hidden state or automatic chat history.
Your source code still lives in Git. Each agent must have access to the relevant
repository checkout and Camp space; sharing a space does not synchronize files,
run agents, or grant access to another tool's private data.

## Connect both clients to one workspace

On macOS or Linux with Node.js 18+, run:

```sh
npx agent-camp setup --clients claude-code,codex
```

Choose a local server or your existing team server in setup, review the proposed
changes, and reload both clients afterward. Setup installs the MCP connection
and Camp workflow instructions. For an existing saved connection, use:

```sh
camp connect claude-code codex --profile NAME
```

Replace `NAME` with your saved profile name. Add `cursor` to the client list if
you use Cursor too. To connect from another computer, use the
[device connection guide](CONNECT.md); both devices need authorized access to
the same server and space, not separate local servers.

See [agent clients](CLIENTS.md) for scopes, compatibility, and manual MCP setup.

## Save a useful handoff in Claude Code

Ask Claude Code to discover the right space before writing. For example:

> Open the Camp map and find the space for this project. Read the applicable
> workspace rules and existing decisions. Save a handoff for Codex with the
> current goal, agreed decisions, changed files, branch and commit, commands
> actually run and their results, remaining risks, and the next concrete step.
> Link the existing plan instead of duplicating it. Show me the saved path.

Use the document's existing path when updating a handoff so its identity and
revision history stay together. Do not put credentials, private keys, or
secret-bearing connection strings in workspace documents.

A useful handoff distinguishes verified facts from proposals. For example:

- **Goal:** migrate reads without interrupting existing clients.
- **Decision:** add the index before switching reads; link the decision document.
- **Code:** repository, branch, exact commit, and whether uncommitted changes exist.
- **Checks:** exact commands, outcomes, and checks not yet run.
- **Next step:** review the rollout plan before implementation.

These are example fields, not evidence that a migration or test has happened.

## Continue in Codex

Start a fresh Codex session with the relevant repository available and ask:

> Consult Camp before making changes. Open the project space, read its rules,
> and find the latest handoff and linked plan. Check the branch and commit
> against this checkout. Summarize the remaining work, then continue from the
> next agreed step. Update the same handoff with the actual outcome.

The agent discovers spaces with `map`, starts a consistent session with `start`,
and reads or updates documents through `run`. It should follow continuation
cursors when a map or read is incomplete. See
[Work with a Camp space](AGENT-WORKFLOW.md) for navigation and
[the document model](MODEL.md) for revisions, links, access, and conflicts.

## Verify the handoff is really shared

1. In each client, ask for the server/profile and accessible project space.
   Compare the space identity, not only its display name. Do not print tokens.
2. Ask Codex to read the exact saved handoff path and report its content or revision.
3. If it cannot see a recent write, start a fresh Camp session: sessions read a
   consistent snapshot, so an earlier session may predate the change.
4. Check the repository commit separately. Camp does not transfer a local Git
   worktree, dependencies, terminals, or uncommitted edits between clients.

If Camp is missing from one client, reconnect or reload the client's MCP
configuration. If the document is missing, check server, space, path, and access
permissions before creating a replacement. Workflow instructions guide agents;
they do not guarantee that a model consults Camp on every task.

For structured design and execution checkpoints, see the optional
[Superpowers integration](integrations/SUPERPOWERS.md). For browsing and reviewing
document revisions in a desktop client, see [Herdr integration](integrations/HERDR.md).
