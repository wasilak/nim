// @ts-check
const fs = require('fs');
const {themes} = require('prism-react-renderer');

// Released versions, newest first. `npm run docusaurus docs:version 0.25`
// adds one (`make docs-version V=X.Y` in the release flow).
const released = fs.existsSync('./versions.json') ? require('./versions.json') : [];

/** @type {import('@docusaurus/types').Config} */
const config = {
  title: 'nim',
  tagline: 'Terraform-style plan & apply for your dotfiles. With removals. And a unicorn.',
  favicon: 'img/favicon.svg',
  url: 'https://wasilak.github.io',
  baseUrl: '/nim/',
  organizationName: 'wasilak',
  projectName: 'nim',
  trailingSlash: false,
  onBrokenLinks: 'throw',
  markdown: {
    format: 'detect',
    hooks: {onBrokenMarkdownLinks: 'throw'},
  },
  i18n: {defaultLocale: 'en', locales: ['en']},

  presets: [
    [
      'classic',
      /** @type {import('@docusaurus/preset-classic').Options} */
      ({
        docs: {
          sidebarPath: require.resolve('./sidebars.js'),
          editUrl: 'https://github.com/wasilak/nim/tree/main/site/',
          // The newest release is the default; main is "next".
          lastVersion: released[0] ?? 'current',
          versions: {
            current: released.length
              ? {label: 'next (unstable)', path: 'next', banner: 'unreleased'}
              : {label: 'next (unstable)', banner: 'none'},
          },
        },
        blog: false,
        theme: {customCss: require.resolve('./src/css/custom.css')},
      }),
    ],
  ],

  themeConfig:
    /** @type {import('@docusaurus/preset-classic').ThemeConfig} */
    ({
      colorMode: {defaultMode: 'dark', respectPrefersColorScheme: false},
      navbar: {
        title: 'nim',
        logo: {alt: 'nim unicorn', src: 'img/favicon.svg'},
        items: [
          {type: 'docSidebar', sidebarId: 'docs', position: 'left', label: 'Docs'},
          {to: '/docs/reference/kinds', label: 'Manifests', position: 'left'},
          {to: '/docs/reference/cli', label: 'CLI', position: 'left'},
          {type: 'docsVersionDropdown', position: 'right'},
          {href: 'https://github.com/wasilak/nim', label: 'GitHub', position: 'right'},
        ],
      },
      footer: {
        style: 'dark',
        copyright: `nim · GPL-3.0 · no dotfiles were harmed in the making of this site 🦄`,
      },
      prism: {
        theme: themes.github,
        darkTheme: themes.dracula,
        additionalLanguages: ['bash', 'yaml', 'json', 'go'],
      },
    }),
};

module.exports = config;
