export default {
  defaultSidebar: [
    'GETTING-STARTED',
    {
      type: 'category',
      collapsed: false,
      label: 'Client guide',
      items: ['CONNECT', 'CLIENTS', 'AGENT-WORKFLOW', 'MODEL'],
    },
    {
      type: 'category',
      collapsed: false,
      label: 'Server guide',
      items: ['OPERATIONS', 'SERVER-ACCESS'],
    },
    {
      type: 'category',
      collapsed: false,
      label: 'Reference',
      items: ['CLI', 'API'],
    },
    {
      type: 'category',
      label: 'Developer guide',
      items: ['ARCHITECTURE', 'DEVELOPMENT', 'INDEXING', 'RELEASING'],
    },
  ],
};
