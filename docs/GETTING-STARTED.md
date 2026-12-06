---
slug: /
sidebar_position: 1
sidebar_label: Get started
---

# Get started with Agent Camp

Agent Camp gives your coding agents a shared workspace for plans, decisions, and
handoffs. An agent can open a fresh session, browse the workspace, and pick up
from the documents your team already has.

## Choose where to start

| I want to… | Start here |
|---|---|
| Use Camp on my computer | Follow the local setup below, then [open a space in your agent](AGENT-WORKFLOW.md). |
| Connect an agent to my team's server | [Connect a device](CONNECT.md) with the server URL, then [configure your agent client](CLIENTS.md). |
| Add an integration | [Connect Superpowers](integrations/SUPERPOWERS.md) or [install the Herdr mod](integrations/HERDR.md). |
| Host Camp for a team | [Deploy the server](OPERATIONS.md), check readiness, and [choose how devices join](SERVER-ACCESS.md). |
| Look up a terminal command | Open the [CLI reference](CLI.md) for `camp` and `camp-server`. |

## Local setup

On macOS or Linux (x64 or ARM64) with Node.js 18 or later, run this in a terminal:

```sh
npx agent-camp setup
```

Choose the local server, then select your agent clients and any integrations.
Review the changes before applying them.

For a persistent installation, run `npm install -g agent-camp` and then
`camp setup`. To connect to a team server, see [Connect another device](CONNECT.md).

## Try it in an agent session

Open a new session in a configured client and ask:

> Open the Camp workspace map and show me the plans and decisions for this project.

Continue with [Work with a Camp space](AGENT-WORKFLOW.md) to see how agents
navigate the tree, read documents, and share a handoff.
