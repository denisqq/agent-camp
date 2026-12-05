# Documentation site

The Docusaurus site uses the public guides in the repository's `docs/` directory.
From `website/`, run:

```sh
npm ci
npm start
```

Run `npm run build` for the static output in `build/`. The documentation workflow
builds pull requests and attaches that output as an artifact. The release
workflow builds the site from the release tag and deploys to GitHub Pages after
the stable npm publication. See the [release guide](../docs/internal/RELEASING.md) for
one-time Pages setup.

Read the Docs Community uses the root `.readthedocs.yaml` to build this same
site. Docusaurus reads the deployment origin and version prefix from
`READTHEDOCS_CANONICAL_URL`, including for pull request previews.
