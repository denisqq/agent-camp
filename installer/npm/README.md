# Agent Camp

Give your coding agents a shared workspace for plans, decisions, and handoffs.
Agents can pick up work across sessions and machines, browse the workspace tree,
and read the documents they need through MCP.

## Get started

Run the interactive setup wizard in a terminal:

```sh
npx agent-camp setup
```

1. Choose a local workspace or connect to a Camp server you already use.
2. Select your agent clients and review the changes before applying them.
3. Start a new session in a configured client and ask it to open the Camp
   workspace map.

The launcher requires Node.js 18 or newer. Camp ships native binaries for
Linux and macOS on x86-64 and ARM64.

For a persistent CLI installation:

```sh
npm install -g agent-camp
camp setup
```

## Use Camp with Superpowers

Choose **Connect Superpowers to Camp** in the wizard when it is offered, or
select **Superpowers** during client setup for Codex or Claude Code. The
integration is optional. You can install it from any directory and optionally
bind a project folder to a Camp space.

During brainstorming, the agent can browse the space map and read earlier
decisions before drafting. When a design or plan is ready to save, the agent can
save it in Camp and propose a destination if one hasn't been chosen yet.

Try this in a new agent session:

> Open the Camp workspace map and show me the existing plans and decisions for
> this project.

## Connect to a server

```sh
npx agent-camp setup --interactive --server https://camp.example.com
```

Use a server that allows registration, or choose an existing authorized
connection in the wizard. Credentials are stored privately. The MCP launcher
lives outside npm's cache, so clearing the cache leaves the connection usable.

## Automate setup and verify the connection

```sh
npx agent-camp setup --non-interactive --clients codex,claude-code --json
npx agent-camp doctor --write
```

The second command checks the connection by writing and reading a test
document. Start a new session in each configured client after setup.

[Full documentation](https://github.com/denisqq/agent-camp/tree/main/docs) ·
[Superpowers integration](https://github.com/denisqq/agent-camp/tree/main/integrations/superpowers) ·
[Releases](https://github.com/denisqq/agent-camp/releases) ·
[Report an issue](https://github.com/denisqq/agent-camp/issues)
