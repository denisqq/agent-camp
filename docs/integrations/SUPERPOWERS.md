---
slug: /integrations/superpowers
sidebar_label: Superpowers
---

# Superpowers integration

Connect Superpowers to Camp to read workspace decisions during brainstorming
and save designs, implementation plans, and execution checkpoints for the next
session. The setup wizard offers this integration for Codex and Claude Code.

## Set up Superpowers

1. Run `camp setup` or `camp client setup` and choose your Camp connection.
2. Select **Superpowers** for Codex or Claude Code. Review the pinned
   Superpowers version and client changes in the preview, then apply them.
3. Open a new session in the client.

The wizard registers a managed Superpowers source. If you also enabled
Superpowers through an app or project, check that scope for a competing
installation. See the [integration notes](https://github.com/denisqq/agent-camp/tree/main/integrations/superpowers)
for source management, automation flags, and compatibility checks.

## Choose where work is saved

The agent discovers available spaces through Camp and reads the guidance for
the task. On the first save, it proposes a destination for the design or plan.
That choice follows the workflow from design to implementation, so two plans
in the same folder can use different destinations. You can optionally set a
default workspace for the current folder during setup.

See [Work with a Camp space](../AGENT-WORKFLOW.md) for browsing decisions and
leaving a handoff.
