# Documentation site

The Docusaurus site uses the public guides in the repository's `docs/` directory.
The primary documentation URL is <https://agent-camp.readthedocs.io/en/latest/>.
Keep repository-relative Markdown links for source navigation; use the primary
site for external documentation entry points (including the npm README).
Contributor guides, evaluations, and design artifacts remain GitHub links: they
are intentionally excluded from the public site.

## Build and check

From `website/` with Node.js 24:

```sh
npm ci
npm start
# Production HTML, strict Docusaurus links, then generated links/anchors and SEO:
npm run build
npm run check
```

The checker validates internal HTML links and anchors, canonical and Open Graph
URLs, descriptions, preview indexing policy, robots output, and every sitemap
entry. Both the GitHub documentation workflow and `.readthedocs.yaml` run it.

Read the Docs supplies `READTHEDOCS_CANONICAL_URL` for the deployment origin and
version prefix. Without it, local builds use the primary URL. To test the GitHub
Pages mirror, run both commands with the same environment:

```sh
DOCS_DEPLOYMENT_URL=https://denisqq.github.io/agent-camp/ npm run build
DOCS_DEPLOYMENT_URL=https://denisqq.github.io/agent-camp/ npm run check
```

The release workflow still deploys its artifact to GitHub Pages after stable
npm publication. Mirror navigation/assets use `/agent-camp/`, but canonical,
Open Graph, alternate-language links, and sitemap entries point to Read the Docs.
The sitemap plugin maps URLs before serialization; do not rewrite its output in
another `postBuild` hook, because Docusaurus runs those hooks concurrently.

Pull request builds (`GITHUB_EVENT_NAME=pull_request` or
`READTHEDOCS_VERSION_TYPE=external`) emit `noindex, nofollow`; Docusaurus omits
these pages from its sitemap. Test a Read the Docs preview with:

```sh
READTHEDOCS_VERSION_TYPE=external READTHEDOCS_CANONICAL_URL=https://agent-camp.readthedocs.io/en/17/ npm run build
READTHEDOCS_VERSION_TYPE=external READTHEDOCS_CANONICAL_URL=https://agent-camp.readthedocs.io/en/17/ npm run check
```

## Search engines and ownership verification

Crawl access, useful public content, canonical URLs, and a sitemap make the site
eligible for discovery; they do not guarantee indexing or a ranking. No search
engine account or site ownership is configured by this repository.

After deploying, inspect the **live** endpoints, not just the build directory:

- <https://agent-camp.readthedocs.io/en/latest/> — title, description, canonical,
  and absence of `noindex` on public pages.
- <https://agent-camp.readthedocs.io/robots.txt> — domain-root crawl rules.
- <https://agent-camp.readthedocs.io/sitemap.xml> — RTD's root sitemap endpoint.
- <https://agent-camp.readthedocs.io/en/latest/sitemap.xml> — generated page URLs,
  including `/share-context-claude-code-codex/` after this change is deployed.

The build emits `robots.txt` beside its HTML with a sitemap declaration. On RTD
that file is **version-scoped**, not the authoritative domain-root robots file.
RTD manages the root endpoint; do not claim a version-scoped file changes it.
See [RTD robots configuration](https://docs.readthedocs.com/platform/stable/reference/robots.html).

An owner with the appropriate Google Search Console, Yandex Webmaster, or Bing
Webmaster Tools account can add the exact documentation URL prefix, obtain a
real HTML meta verification value, and supply it in the RTD build environment:

| Engine | Optional build variable | Generated meta name |
|---|---|---|
| Google | `GOOGLE_SITE_VERIFICATION` | `google-site-verification` |
| Yandex | `YANDEX_SITE_VERIFICATION` | `yandex-verification` |
| Bing | `BING_SITE_VERIFICATION` | `msvalidate.01` |

Use the exact value issued by the engine. Google uses the project owner's public
verification value from the site configuration by default; its environment variable
can override it. Unset Yandex and Bing variables emit no verification meta tag.
Rebuild, confirm the tag on the live page, then complete verification
in the engine's console and submit the live sitemap. A DNS-based domain property
requires DNS control, which a `readthedocs.io` subdomain generally does not give
the project owner; use a supported URL-prefix/HTML method instead. Do not invent
tokens, add placeholder verification files, or use deprecated anonymous sitemap
ping endpoints. IndexNow likewise requires an actual ownership key and a
supported publicly served key location; it is not enabled here.

For one-time Pages/release setup, see the
[release guide](../docs/internal/RELEASING.md).
