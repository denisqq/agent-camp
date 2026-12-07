const repository = 'https://github.com/denisqq/agent-camp';

const primaryUrl = 'https://agent-camp.readthedocs.io/en/latest/';
const site = new URL(process.env.DOCS_DEPLOYMENT_URL || process.env.READTHEDOCS_CANONICAL_URL || primaryUrl);
const noIndex = process.env.READTHEDOCS_VERSION_TYPE === 'external' || process.env.GITHUB_EVENT_NAME === 'pull_request';

export default {
  title: 'Agent Camp',
  tagline: 'Self-hosted shared context for Claude Code, Codex, and Cursor through MCP',
  plugins: [['./plugins/discovery.mjs', { primaryUrl, noIndex }]],
  url: site.origin,
  baseUrl: site.pathname,
  organizationName: 'denisqq',
  projectName: 'agent-camp',
  trailingSlash: true,
  onBrokenLinks: 'throw',
  markdown: { format: 'detect', hooks: { onBrokenMarkdownLinks: 'throw' } },
  presets: [
    ['classic', {
      docs: {
        path: '../docs',
        include: [
          'GETTING-STARTED.md', 'SHARE-CONTEXT.md', 'CONNECT.md', 'CLIENTS.md', 'AGENT-WORKFLOW.md',
          'integrations/SUPERPOWERS.md', 'integrations/HERDR.md',
          'MODEL.md', 'OPERATIONS.md', 'S3.md', 'LOCAL-STORAGE.md', 'SQLITE.md', 'POSTGRESQL.md', 'SERVER-ACCESS.md', 'CLI.md', 'API.md', 'ARCHITECTURE.md',
          'DEVELOPMENT.md', 'RELEASING.md',
        ],
        sidebarPath: './sidebars.mjs',
        routeBasePath: '/',
        editUrl: ({ docPath }) => `${repository}/edit/main/docs/${docPath}`,
      },
      blog: false,
      sitemap: {
        changefreq: 'weekly',
        priority: 0.5,
        async createSitemapItems(params) {
          const items = await params.defaultCreateSitemapItems(params);
          return items.map(item => ({
            ...item,
            url: item.url.replace(site.href, primaryUrl),
          }));
        },
      },
      theme: { customCss: './src/css/custom.css' },
    }],
  ],
  themeConfig: {
    metadata: [
      { name: 'description', content: 'Agent Camp is a self-hosted MCP workspace for coding agents. Share plans, decisions, and handoffs between Claude Code, Codex, and Cursor.' },
      ...(noIndex ? [{ name: 'robots', content: 'noindex, nofollow' }] : []),
      ...[
        ['google-site-verification', process.env.GOOGLE_SITE_VERIFICATION || 'ChM4hNSUG15271uGQfFXcysBy3a1HRrEyExNCtjHYZ0'],
        ['yandex-verification', process.env.YANDEX_SITE_VERIFICATION],
        ['msvalidate.01', process.env.BING_SITE_VERIFICATION],
      ].filter(([, value]) => value).map(([name, content]) => ({ name, content })),
    ],
    navbar: {
      title: 'Agent Camp',
      items: [
        { type: 'doc', docId: 'CONNECT', label: 'Client', position: 'left' },
        { type: 'doc', docId: 'OPERATIONS', label: 'Server', position: 'left' },
        { type: 'doc', docId: 'CLI', label: 'CLI', position: 'left' },
        { href: `${repository}/releases`, label: 'Releases', position: 'right' },
        { href: repository, label: 'GitHub', position: 'right' },
      ],
    },
  },
};
