# Herdr Desktop integration checks

## Linux with Herdr Desktop 0.1.20 and herdr-core 0.1.23

The desktop and core came from the official release artifacts and matched
their published SHA-256 digests. The test used Xvfb, temporary Camp profiles,
and a separate Camp instance with the Monty runner.

- Ran the server-only setup twice, then started the service. Connected from
  a separate client profile and installed the mod from client setup.
- Ran combined setup twice with the Herdr integration selected. The agent ID
  and server process were reused. The write/read check passed.
- Opened the Camp mod from a Herdr tab, selected the workspace, opened a
  document, and posted a comment to the third line. A separate CLI session
  read the comment and its line range. An identical CLI retry returned the
  same comment ID. Changed the app's active theme in the live window.
- Started two probe programs from Herdr in the same folder and in different
  Herdr spaces. The programs initialized separate MCP bridges after the app
  window closed. Each bridge returned its configured Camp space. This
  verified bridge discovery and instruction delivery with probe programs.
- Broker tests cover replies, anchors after a document move, and denial of
  access to review text and replay results after an ACL change. Installer
  tests cover repeat installation, updates, removal, and user edits.

The local mod opens in a native Herdr tab. macOS, agents launched on a remote
Herdr machine, and ordinary Codex and Claude Code sessions with real accounts
remain to be verified. Resume after an MCP bridge restart currently uses
the binding active when the new bridge starts. The pilot and release
publication are separate from these checks.
