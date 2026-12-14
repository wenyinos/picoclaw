// @ts-check
const { themes: prismThemes } = require('prism-react-renderer');

/** @type {import('@docusaurus/types').Config} */
const config = {
  title: 'PicoClaw',
  tagline: 'Personal AI assistant in Go with governed long-term memory',
  favicon: 'favicon.ico',

  url: 'https://wenyinos.github.io',
  baseUrl: '/picoclaw/',
  // Emit canonical URLs and a sitemap that match what GitHub Pages actually
  // serves (path/index.html). Without this, GitHub Pages 301-redirects
  // /docs/foo to /docs/foo/, which Google Search Console flags as
  // "Page with redirect".
  trailingSlash: true,

  organizationName: 'wenyinos',
  projectName: 'picoclaw',
  onBrokenLinks: 'throw',
  markdown: {
    hooks: {
      onBrokenMarkdownLinks: 'throw',
    },
  },

  i18n: {
    defaultLocale: 'en',
    locales: ['en', 'zh-Hans'],
    localeConfigs: {
      en: {
        label: 'English',
        direction: 'ltr',
        htmlLang: 'en-US',
      },
      'zh-Hans': {
        label: '中文',
        direction: 'ltr',
        htmlLang: 'zh-CN',
        // Pin the i18n folder path to "zh-Hans". Docusaurus 3.10 derives
        // the default path from htmlLang ?? locale, which would otherwise
        // make it "zh-CN" and silently ignore i18n/zh-Hans/.
        path: 'zh-Hans',
      },
    },
  },

  clientModules: [
    require.resolve('./src/clientModules/localeRedirect.js'),
    require.resolve('./src/clientModules/brandColor.js'),
  ],

  presets: [
    [
      'classic',
      /** @type {import('@docusaurus/preset-classic').Options} */
      ({
        docs: {
          sidebarPath: './sidebars.js',
          editUrl: 'https://github.com/wenyinos/picoclaw/tree/main/site/',
        },
        blog: false,
        theme: {
          customCss: './src/css/custom.css',
        },
      }),
    ],
  ],

  themeConfig:
    /** @type {import('@docusaurus/preset-classic').ThemeConfig} */
    ({
      colorMode: {
        respectPrefersColorScheme: true,
      },
      image: 'img/logo.webp',
      navbar: {
        title: 'PicoClaw',
        logo: {
          alt: 'PicoClaw Logo',
          src: 'img/logo.png',
        },
        items: [
          {
            type: 'docSidebar',
            sidebarId: 'mainSidebar',
            position: 'left',
            label: 'Docs',
          },
          {
            href: 'https://github.com/wenyinos/picoclaw',
            label: 'GitHub',
            position: 'right',
          },
          {
            type: 'localeDropdown',
            position: 'right',
          },
        ],
      },
      footer: {
        style: 'dark',
        links: [
          {
            title: 'Docs',
            items: [
              { label: 'Getting Started', to: '/docs/getting-started' },
              { label: 'Configuration', to: '/docs/configuration' },
              { label: 'Long-term Memory', to: '/docs/memory' },
              { label: 'Chat Channels', to: '/docs/channels' },
            ],
          },
          {
            title: 'Community',
            items: [
              { label: 'GitHub Issues', href: 'https://github.com/wenyinos/picoclaw/issues' },
              { label: 'GitHub Discussions', href: 'https://github.com/wenyinos/picoclaw/discussions' },
            ],
          },
          {
            title: 'More',
            items: [
              { label: 'Roadmap', to: '/docs/roadmap' },
              { label: 'Contributing', to: '/docs/contributing' },
              { label: 'Releases', href: 'https://github.com/wenyinos/picoclaw/releases' },
              { label: 'Upstream project', href: 'https://github.com/sipeed/picoclaw' },
              { label: 'picoclaw.io', href: 'https://picoclaw.io' },
            ],
          },
        ],
        copyright: `Copyright © ${new Date().getFullYear()} PicoClaw contributors. Documentation derived from the MIT-licensed PicoClaw project. Built with Docusaurus.`,
      },
      prism: {
        theme: prismThemes.github,
        darkTheme: prismThemes.dracula,
        additionalLanguages: ['go', 'json', 'bash'],
      },
    }),
};

config.themes = [
  [
    require.resolve('@easyops-cn/docusaurus-search-local'),
    /** @type {import("@easyops-cn/docusaurus-search-local").PluginOptions} */
    ({
      hashed: true,
      language: ['en', 'zh'],
      indexBlog: false,
      docsRouteBasePath: '/docs',
    }),
  ],
];

module.exports = config;
