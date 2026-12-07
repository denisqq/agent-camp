---
slug: /releasing
---

# Release channels and installation recovery

Prerelease tags publish npm's `next` channel; stable versions use `latest`.
The container has an exact version tag and stable releases also update `latest`.
The binary reports the injected tag with `camp --version` or
`camp-server --version`. No Windows artifacts are published yet.

## Installed files and recovery

The npm launcher installs both executables atomically into
`~/.camp/bin/<version>/` (`CAMP_INSTALL_DIR` overrides the parent). MCP client
settings contain an absolute path into that permanent directory. Previous
versions remain available for clients already configured to use them.
If one executable is missing from an installed version, rerunning the npm
launcher restores it from the verified package without removing the other one.

Client profiles and credentials use the OS configuration directory under Camp;
`CAMP_CLIENT_CONFIG_DIR` overrides that Camp directory for isolated installs.
Verified runtimes are installed under its `runtimes/` directory, outside
OS/npm caches. Tokens stay in private credential files, never in MCP settings.
Configuration stores resolved Python/adapter/Monty paths.
For an S3 deployment, `CAMP_STORE=s3`, `CAMP_S3_ENDPOINT`, and `CAMP_S3_BUCKET`
configure storage before setup validation, including on an empty config volume.

Setup state is per server URL, including scheme, host, port and path. Returning
to an endpoint reuses its saved identity after checking the credential. Local
administrator fallback applies only to local setup. Missing/revoked credentials
produce an actionable error; setup does not silently create another identity.
Use `camp register` to establish a replacement credential explicitly, then rerun
setup. External human identity providers are future work.

## Update Camp

Run `camp update` from an npm installation to fetch the latest stable Camp
release. Use `camp update --channel next` to follow prereleases. Camp verifies
the release artifacts, prepares the runner for a configured local server,
applies pending workspace migrations, and restarts the server if it was
running as a managed service. Rerun the same command after an interruption.
The npm launcher selects the new version after the update succeeds. Direct
paths to versioned binaries still select those exact versions.

For a container or externally managed server, stop all Camp processes using
its storage and deploy the new version. Run `camp server migrate --offline`
with the same configuration, then start the server. Repeat the migration
command as needed. Completed workspace migrations are skipped.
