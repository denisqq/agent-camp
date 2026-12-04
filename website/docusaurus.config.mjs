const repository = 'https://github.com/denisqq/agent-camp';

export default {
  title: 'Agent Camp',
  url: 'https://denisqq.github.io',
  baseUrl: '/agent-camp/',
  organizationName: 'denisqq',
  projectName: 'agent-camp',
  trailingSlash: true,
  onBrokenLinks: 'throw',
  presets: [
    ['classic', {
      docs: {
        path: '../docs',
        include: ['GETTING-STARTED.md', 'CONNECT.md', 'AGENT-WORKFLOW.md'],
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
        { type: 'docSidebar', sidebarId: 'defaultSidebar', label: 'Guides', position: 'left' },
        { href: `${repository}/releases`, label: 'Releases', position: 'right' },
        { href: repository, label: 'GitHub', position: 'right' },
      ],
    },
  },
};
