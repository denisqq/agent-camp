import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export default function discoveryPlugin(_context, { primaryUrl, noIndex }) {
  return {
    name: 'agent-camp-discovery',
    async postBuild({ outDir }) {
      // On RTD this is version-scoped; the domain-root robots.txt is managed by RTD.
      await writeFile(path.join(outDir, 'robots.txt'), noIndex
        ? 'User-agent: *\nDisallow: /\n'
        : `User-agent: *\nAllow: /\n\nSitemap: ${primaryUrl}sitemap.xml\n`);
    },
  };
}
