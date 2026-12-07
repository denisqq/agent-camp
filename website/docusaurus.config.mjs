const repository = 'https://github.com/denisqq/agent-camp';

const site = new URL(process.env.READTHEDOCS_CANONICAL_URL || 'https://denisqq.github.io/agent-camp/');

export default {
  title: 'Agent Camp',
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
          'GETTING-STARTED.md', 'CONNECT.md', 'CLIENTS.md', 'AGENT-WORKFLOW.md',
          'integrations/SUPERPOWERS.md', 'integrations/HERDR.md',
          'MODEL.md', 'OPERATIONS.md', 'S3.md', 'LOCAL-STORAGE.md', 'SQLITE.md', 'POSTGRESQL.md', 'SERVER-ACCESS.md', 'CLI.md', 'API.md', 'ARCHITECTURE.md',
          'DEVELOPMENT.md', 'RELEASING.md',
        ],
        sidebarPath: './sidebars.mjs',
        routeBasePath: '/',
        editUrl: ({ docPath }) => `${repository}/edit/main/docs/${docPath}`,
      },
      blog: false,
      theme: { customCss: './src/css/custom.css' },
    }],
  ],
  themeConfig: {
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
