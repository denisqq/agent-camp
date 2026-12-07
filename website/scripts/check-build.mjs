import assert from 'node:assert/strict';
import { readFile, readdir, stat } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import config from '../docusaurus.config.mjs';

const root = fileURLToPath(new URL('../build/', import.meta.url));
const primary = 'https://agent-camp.readthedocs.io/en/latest/';
const deployment = new URL(config.baseUrl, config.url);
const preview = process.env.READTHEDOCS_VERSION_TYPE === 'external' || process.env.GITHUB_EVENT_NAME === 'pull_request';
const pages = new Map();
async function collect(directory) {
  for (const entry of await readdir(directory, { withFileTypes: true })) {
    const filename = path.join(directory, entry.name);
    if (entry.isDirectory()) await collect(filename);
    else if (entry.name.endsWith('.html')) pages.set(filename, await readFile(filename, 'utf8'));
  }
}
await collect(root);
let links = 0;
for (const [filename, html] of pages) {
  if (filename.endsWith('/404.html')) continue;
  const relative = path.relative(root, filename).replace(/index\.html$/, '');
  const expected = new URL(relative, primary).href;
  assert.ok(html.includes(`rel="canonical" href="${expected}"`), `canonical: ${relative}`);
  assert.ok(html.includes(`property="og:url" content="${expected}"`), `og:url: ${relative}`);
  assert.match(html, /name="description" content="[^"]+"/, `description: ${relative}`);
  assert.equal(/name="robots" content="noindex, nofollow"/.test(html), preview, `robots: ${relative}`);
  for (const [, href] of html.matchAll(/<a\b[^>]*\bhref="([^"]+)"/g)) {
    const url = new URL(href.replaceAll('&amp;', '&'), new URL(relative, deployment));
    if (url.origin !== deployment.origin || !url.pathname.startsWith(deployment.pathname)) continue;
    const route = decodeURIComponent(url.pathname.slice(deployment.pathname.length));
    const target = path.join(root, route, route.endsWith('/') || route === '' ? 'index.html' : '');
    assert.ok((await stat(target).catch(() => null))?.isFile(), `broken link in ${relative}: ${href}`);
    if (url.hash && pages.has(target)) {
      const id = decodeURIComponent(url.hash.slice(1));
      assert.ok(pages.get(target).includes(`id="${id}"`), `broken anchor in ${relative}: ${href}`);
    }
    links++;
  }
}
const sitemap = await readFile(path.join(root, 'sitemap.xml'), 'utf8').catch(error => {
  if (preview && error.code === 'ENOENT') return '';
  throw error;
});
const locations = [...sitemap.matchAll(/<loc>(.*?)<\/loc>/g)].map(match => match[1]);
if (preview) assert.equal(locations.length, 0, 'preview must not advertise indexable pages');
else {
  assert.ok(locations.includes(primary));
  assert.ok(locations.includes(`${primary}share-context-claude-code-codex/`));
}
for (const url of locations) {
  assert.ok(url.startsWith(primary), `non-primary sitemap URL: ${url}`);
  assert.ok(pages.has(path.join(root, url.slice(primary.length), 'index.html')), `missing sitemap page: ${url}`);
}
assert.ok(!locations.some(url => /404|evaluations|superpowers\/plans|internal\//.test(url)));
const robots = await readFile(path.join(root, 'robots.txt'), 'utf8');
assert.equal(robots, preview ? 'User-agent: *\nDisallow: /\n' : `User-agent: *\nAllow: /\n\nSitemap: ${primary}sitemap.xml\n`);
console.log(`Checked ${pages.size} HTML files, ${links} internal links/anchors, ${locations.length} sitemap URLs, canonical/metadata and robots (${preview ? 'preview' : 'public'}).`);
