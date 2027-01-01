import { defineConfig } from 'vitepress'

const repo = 'https://github.com/lebmatter/invigil'

export default defineConfig({
  title: 'Invigil',
  description: 'Self-hosted online exams, proctoring and live quizzes',
  cleanUrls: true,
  lastUpdated: true,
  // The site is light only, like the Invigil website.
  appearance: false,
  // Working notes that live in docs/ but are not part of the site.
  srcExclude: ['scaling-assessment*.md'],
  ignoreDeadLinks: 'localhostLinks',
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: '/favicon.svg' }]],

  themeConfig: {
    siteTitle: false,
    search: { provider: 'local' },

    nav: [
      { text: 'Docs', link: '/' },
      { text: 'Demo', link: 'https://demo.invigil.app' },
      { text: 'Releases', link: `${repo}/releases` },
    ],

    sidebar: [
      {
        text: 'Get Started',
        items: [
          { text: 'Welcome', link: '/' },
          { text: 'Installation', link: '/installation' },
          { text: 'Configuration', link: '/configuration' },
          { text: 'Deployment', link: '/deployment' },
          { text: 'Deploy on EC2', link: '/deploy-ec2' },
          { text: 'Your first exam', link: '/first-exam' },
        ],
      },
      {
        text: 'Exam Management',
        items: [
          { text: 'Questions', link: '/exams/questions' },
          { text: 'Exams', link: '/exams/exams' },
          { text: 'Schedules & Candidates', link: '/exams/schedules' },
          { text: 'Proctoring', link: '/exams/proctoring' },
          { text: 'Evaluation & Results', link: '/exams/results' },
          { text: 'Taking an Exam', link: '/exams/taking-an-exam' },
        ],
      },
      {
        text: 'Features',
        items: [
          { text: 'Quick & Live Quizzes', link: '/features/quizzes' },
          { text: 'Trainings', link: '/features/trainings' },
          { text: 'AI Generation', link: '/features/ai' },
          { text: 'Certificates', link: '/features/certificates' },
          { text: 'Public & Paid Exams', link: '/features/public-exams' },
          { text: 'Analytics & Leaderboards', link: '/features/analytics' },
          { text: 'Users & Roles', link: '/features/users-roles' },
          { text: 'Teams & Partners', link: '/features/teams-partners' },
          { text: 'Audit Log', link: '/features/audit-log' },
          { text: 'Bulk Imports', link: '/features/bulk-imports' },
          { text: 'AI Agents (MCP)', link: '/features/mcp' },
          { text: 'REST API (ERP & LMS)', link: '/features/api' },
        ],
      },
      {
        text: 'For Developers',
        items: [{ text: 'Building & Testing', link: '/for-developers/building' }],
      },
      {
        text: 'Community',
        items: [
          { text: 'GitHub', link: repo },
          { text: 'Issues', link: `${repo}/issues` },
        ],
      },
    ],

    socialLinks: [{ icon: 'github', link: repo }],

    editLink: {
      pattern: `${repo}/edit/main/docs/:path`,
      text: 'Edit this page on GitHub',
    },
  },
})
