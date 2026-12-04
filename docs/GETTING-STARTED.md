---
slug: /
sidebar_position: 1
sidebar_label: Get started
---

# Get started with Agent Camp

Agent Camp gives your coding agents a shared workspace for plans, decisions, and
handoffs. An agent can open a fresh session, browse the workspace, and pick up
from the documents your team already has.

## Install

On macOS or Linux (x64 or ARM64) with Node.js 18 or later, run this in a terminal:

```sh
npx agent-camp setup
```

Choose a local workspace or an existing server, then select the clients to
configure. For Codex and Claude Code, the wizard can also set up Superpowers.
Review the changes before applying them.

For a persistent installation, run `npm install -g agent-camp` and then
`camp setup`. To connect to a team server, see [Connect another device](CONNECT.md).

## Try it in an agent session

Open a new session in a configured client and ask:

> Open the Camp workspace map and show me the plans and decisions for this project.

Continue with [Work with a Camp space](AGENT-WORKFLOW.md) to see how agents
navigate the tree, read documents, and share a handoff.

See [Agent clients and integrations](CLIENTS.md) for supported clients, or
[Operate a Camp server](OPERATIONS.md) for a self-hosted team deployment.
