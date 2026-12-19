import { defineConfig, type DefaultTheme } from 'vitepress'

// The site is served under this path: change it for a custom domain or
// another host.
const base = '/tenon/'
const repo = 'https://github.com/smxgit/tenon'

function sidebar(prefix: string, t: Record<string, string>): DefaultTheme.Sidebar {
  return [
    {
      text: t.start,
      items: [
        { text: t.introduction, link: `${prefix}/guide/introduction` },
        { text: t.installation, link: `${prefix}/guide/installation` },
        { text: t.quickStart, link: `${prefix}/guide/quick-start` },
      ],
    },
    {
      text: t.reference,
      items: [
        { text: t.configuration, link: `${prefix}/reference/configuration` },
        { text: t.modules, link: `${prefix}/reference/modules` },
        { text: t.cli, link: `${prefix}/reference/cli` },
      ],
    },
  ]
}

const en = {
  start: 'Getting started', introduction: 'Introduction', installation: 'Installation',
  quickStart: 'Quick start', reference: 'Reference', configuration: 'Configuration',
  modules: 'Modules', cli: 'The tenon command', guide: 'Guide',
}

const fr = {
  start: 'Bien démarrer', introduction: 'Introduction', installation: 'Installation',
  quickStart: 'Démarrage rapide', reference: 'Référence', configuration: 'Configuration',
  modules: 'Modules', cli: 'La commande tenon', guide: 'Guide',
}

export default defineConfig({
  base,
  title: 'Tenon',
  cleanUrls: true,
  // The guide links to the application the reader runs locally.
  ignoreDeadLinks: 'localhostLinks',
  srcExclude: ['code/**', 'README.md'],
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: `${base}favicon.svg` }]],
  themeConfig: {
    logo: '/favicon.svg',
    socialLinks: [{ icon: 'github', link: repo }],
    search: {
      provider: 'local',
      options: {
        locales: {
          fr: {
            translations: {
              button: { buttonText: 'Rechercher', buttonAriaLabel: 'Rechercher' },
              modal: {
                noResultsText: 'Aucun résultat pour',
                resetButtonTitle: 'Effacer la recherche',
                footer: { selectText: 'choisir', navigateText: 'naviguer', closeText: 'fermer' },
              },
            },
          },
        },
      },
    },
  },
  locales: {
    root: {
      label: 'English',
      lang: 'en',
      description: 'A Go web framework for HTML apps and JSON APIs: secure by default, no magic.',
      themeConfig: {
        nav: [
          { text: en.guide, link: '/guide/introduction', activeMatch: '/guide/' },
          { text: en.reference, link: '/reference/configuration', activeMatch: '/reference/' },
        ],
        sidebar: sidebar('', en),
        footer: { message: 'Released under the Apache License 2.0.' },
      },
    },
    fr: {
      label: 'Français',
      lang: 'fr',
      link: '/fr/',
      description: 'Un framework web Go pour applications HTML et API JSON : sûr par défaut, sans magie.',
      themeConfig: {
        nav: [
          { text: fr.guide, link: '/fr/guide/introduction', activeMatch: '/fr/guide/' },
          { text: fr.reference, link: '/fr/reference/configuration', activeMatch: '/fr/reference/' },
        ],
        sidebar: sidebar('/fr', fr),
        outline: { label: 'Sur cette page' },
        docFooter: { prev: 'Page précédente', next: 'Page suivante' },
        darkModeSwitchLabel: 'Apparence',
        lightModeSwitchTitle: 'Passer au thème clair',
        darkModeSwitchTitle: 'Passer au thème sombre',
        sidebarMenuLabel: 'Menu',
        returnToTopLabel: 'Retour en haut',
        langMenuLabel: 'Changer de langue',
        footer: { message: 'Publié sous licence Apache 2.0.' },
      },
    },
  },
})
