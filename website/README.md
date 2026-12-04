# Documentation site

The Docusaurus site uses the public guides in the repository's `docs/` directory.
From `website/`, run:

```sh
npm ci
npm start
```

Run `npm run build` for the static output in `build/`. The documentation workflow
builds pull requests and attaches that output as an artifact. To publish from
`main`, set GitHub Actions as the Pages source in the repository settings and run
the **documentation** workflow manually.
