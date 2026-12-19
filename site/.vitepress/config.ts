import { defineConfig, type DefaultTheme } from 'vitepress'

// The site is served under this path: change it for a custom domain or
// another host.
const base = '/tenon/'
const repo = 'https://github.com/smxgit/tenon'

// The tutorial's steps, in order: tutorial/NN-<name>.md.
const steps = ['create', 'first-page', 'routes', 'form', 'database', 'htmx', 'accounts', 'covers', 'realtime', 'ship']

// The Essentials guides, in order: guide/<name>.md.
const essentials = ['app', 'configuration', 'routing', 'pages', 'json-api', 'errors', 'middleware', 'html-template']

// The Go for Tenon pages, in order: go/<name>.md.
// The Security and Data guide pages, in order.
const securityPages = ['security', 'authentication', 'access']
const dataPages: string[] = ['database', 'cache']
const featurePages = ['files', 'mail', 'jobs', 'realtime', 'http-cache']
const toolingPages: string[] = ['cli', 'modules', 'dev-ui', 'testing', 'audit']
const productionPages: string[] = ['build', 'containers', 'tls', 'production-config', 'observability', 'supply-chain']

const goPages = ['modules', 'errors', 'context', 'interfaces', 'generics', 'struct-tags', 'tests']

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
      text: t.tutorial,
      items: [
        { text: t.tutorialIntro, link: `${prefix}/tutorial/` },
        ...steps.map((s, i) => ({ text: `${i + 1}. ${t[s]}`, link: `${prefix}/tutorial/${String(i + 1).padStart(2, '0')}-${s}` })),
      ],
    },
    {
      text: t.essentials,
      items: essentials.map((s) => ({ text: t[`g-${s}`], link: `${prefix}/guide/${s}` })),
    },
    {
      text: t.securityGroup,
      items: securityPages.map((s) => ({ text: t[`g-${s}`], link: `${prefix}/guide/${s}` })),
    },
    ...(dataPages.length ? [{
      text: t.dataGroup,
      items: dataPages.map((s) => ({ text: t[`g-${s}`], link: `${prefix}/guide/${s}` })),
    }] : []),
    {
      text: t.featuresGroup,
      items: featurePages.map((s) => ({ text: t[`g-${s}`], link: `${prefix}/guide/${s}` })),
    },
    ...(toolingPages.length ? [{
      text: t.toolingGroup,
      items: toolingPages.map((s) => ({ text: t[`g-${s}`], link: `${prefix}/guide/${s}` })),
    }] : []),
    ...(productionPages.length ? [{
      text: t.productionGroup,
      items: productionPages.map((s) => ({ text: t[`g-${s}`], link: `${prefix}/guide/${s}` })),
    }] : []),
    {
      text: t.goForTenon,
      items: goPages.map((s) => ({ text: t[`go-${s}`], link: `${prefix}/go/${s}` })),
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
  tutorial: 'Tutorial', tutorialIntro: 'A shared bookshelf',
  create: 'Create the project', 'first-page': 'A first page and a layout',
  routes: 'Routes and typed handlers', form: 'A form and validation',
  database: 'A database', htmx: 'htmx: part of a page',
  accounts: 'Accounts', covers: 'Uploads: a cover',
  realtime: 'Realtime', ship: 'Tests, build, container',
  essentials: 'Essentials', 'g-app': 'The application', 'g-configuration': 'Configuration',
  'g-routing': 'Routing and handlers', 'g-pages': 'Pages, layouts and htmx',
  'g-json-api': 'JSON APIs and OpenAPI', 'g-errors': 'Errors',
  'g-middleware': 'Middleware', 'g-html-template': 'Pages with html/template',
  securityGroup: 'Security', 'g-security': 'Security defaults', 'g-authentication': 'Login',
  'g-access': 'Access rules and rate limits', dataGroup: 'Data', 'g-database': 'The database',
  'g-cache': 'The in-memory cache',
  featuresGroup: 'Features', 'g-files': 'Uploads and files', 'g-mail': 'Mail',
  'g-jobs': 'Background jobs', 'g-realtime': 'Realtime', 'g-http-cache': 'Compression and HTTP cache',
  toolingGroup: 'Tooling', 'g-cli': 'The tenon command', 'g-modules': 'Modules', 'g-dev-ui': 'The Dev UI',
  'g-testing': 'Tests', 'g-audit': 'Audit',
  productionGroup: 'Production', 'g-build': 'Build and release', 'g-containers': 'Containers',
  'g-tls': 'TLS and certificates', 'g-production-config': 'Configuration and secrets',
  'g-observability': 'Logs and health', 'g-supply-chain': 'Supply chain',
  goForTenon: 'Go for Tenon', 'go-modules': 'Modules and packages', 'go-errors': 'Errors',
  'go-context': 'context.Context', 'go-interfaces': 'Interfaces', 'go-generics': 'Generics',
  'go-struct-tags': 'Struct tags', 'go-tests': 'Tests',
}

const fr = {
  start: 'Bien démarrer', introduction: 'Introduction', installation: 'Installation',
  quickStart: 'Démarrage rapide', reference: 'Référence', configuration: 'Configuration',
  modules: 'Modules', cli: 'La commande tenon', guide: 'Guide',
  tutorial: 'Tutoriel', tutorialIntro: 'Une bibliothèque partagée',
  create: 'Créer le projet', 'first-page': 'Une première page et une mise en page',
  routes: 'Les routes et les handlers typés', form: 'Un formulaire et la validation',
  database: 'Une base de données', htmx: 'htmx : une partie de la page',
  accounts: 'Les comptes', covers: 'Envoi de fichiers : une couverture',
  realtime: 'Le temps réel', ship: 'Tests, compilation, conteneur',
  essentials: 'L\'essentiel', 'g-app': 'L\'application', 'g-configuration': 'La configuration',
  'g-routing': 'Les routes et les handlers', 'g-pages': 'Pages, mises en page et htmx',
  'g-json-api': 'Les API JSON et OpenAPI', 'g-errors': 'Les erreurs',
  'g-middleware': 'Les middlewares', 'g-html-template': 'Des pages avec html/template',
  securityGroup: 'Sécurité', 'g-security': 'Les protections par défaut', 'g-authentication': 'La connexion',
  'g-access': 'Les règles d\'accès et les limites', dataGroup: 'Données', 'g-database': 'La base de données',
  'g-cache': 'Le cache en mémoire',
  featuresGroup: 'Fonctionnalités', 'g-files': 'Les envois et les fichiers', 'g-mail': 'Les mails',
  'g-jobs': 'Les tâches de fond', 'g-realtime': 'Le temps réel', 'g-http-cache': 'La compression et le cache HTTP',
  toolingGroup: 'Outillage', 'g-cli': 'La commande tenon', 'g-modules': 'Les modules', 'g-dev-ui': 'La Dev UI',
  'g-testing': 'Les tests', 'g-audit': 'L\'audit',
  productionGroup: 'Production', 'g-build': 'Compiler et publier', 'g-containers': 'Les conteneurs',
  'g-tls': 'TLS et certificats', 'g-production-config': 'La configuration et les secrets',
  'g-observability': 'Les journaux et la santé', 'g-supply-chain': 'La chaîne d\'approvisionnement',
  goForTenon: 'Go pour Tenon', 'go-modules': 'Les modules et les paquets', 'go-errors': 'Les erreurs',
  'go-context': 'context.Context', 'go-interfaces': 'Les interfaces', 'go-generics': 'Les génériques',
  'go-struct-tags': 'Les tags de struct', 'go-tests': 'Les tests',
}

// regionMarker matches the lines that delimit a region of an example
// file (// #region name, # #region name in YAML): pages that show a whole
// file do not show them.
const regionMarker = /^[ \t]*(\/\/|<!--|#)[ \t]*#(end)?region\b.*\n/gm

export default defineConfig({
  base,
  markdown: {
    config(md) {
      // Included files are read when the code is highlighted.
      const highlight = md.options.highlight!
      md.options.highlight = (code, lang, attrs) => highlight(code.replace(regionMarker, ''), lang, attrs)
    },
  },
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
          { text: en.guide, link: '/guide/introduction', activeMatch: '/(guide|go)/' },
          { text: en.tutorial, link: '/tutorial/', activeMatch: '/tutorial/' },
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
          { text: fr.guide, link: '/fr/guide/introduction', activeMatch: '/fr/(guide|go)/' },
          { text: fr.tutorial, link: '/fr/tutorial/', activeMatch: '/fr/tutorial/' },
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
