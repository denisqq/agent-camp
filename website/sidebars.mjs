export default {
  defaultSidebar: [
    'GETTING-STARTED',
    {
      type: 'category',
      collapsed: false,
      label: 'Client guide',
      items: [
        'CONNECT', 'CLIENTS', 'SHARE-CONTEXT', 'AGENT-WORKFLOW',
        {
          type: 'category',
          label: 'Integrations',
          collapsed: false,
          items: ['integrations/SUPERPOWERS', 'integrations/HERDR'],
        },
      ],
    },
    {
      type: 'category',
      collapsed: false,
      label: 'Server guide',
      items: [
        'OPERATIONS', 'SERVER-ACCESS',
        {
          type: 'category',
          label: 'Control database',
          link: { type: 'generated-index', slug: '/control-database', description: 'Store identities, sessions, and the search index in SQLite or PostgreSQL.' },
          items: ['SQLITE', 'POSTGRESQL'],
        },
        {
          type: 'category',
          label: 'File storage',
          link: { type: 'generated-index', slug: '/file-storage', description: 'Store workspace documents and revisions on local disk or in an S3 bucket.' },
          items: ['LOCAL-STORAGE', 'S3'],
        },
        'DEVELOPMENT',
      ],
    },
    {
      type: 'category',
      collapsed: false,
      label: 'Reference',
      items: ['CLI', 'API', 'MODEL', 'ARCHITECTURE', 'RELEASING'],
    },
  ],
};
