/**
 * Studio i18n — static bundles (no lazy HTTP loading; each locale is ~25KB).
 * pt-BR is the product default; the others are fallback-complete mirrors
 * enforced by scripts/check-i18n.mjs (the same keys in all of them).
 * The embed entry has its OWN instance in src/embed/i18n.ts and must never
 * import this module.
 */
import i18n from 'i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import { initReactI18next } from 'react-i18next';
import { setBlockLocale } from '@/shared/blocks/format';
import { interpolation, textNumbers } from '@/shared/text-numbers';
import { setEventMarkerStrings } from '@/shared/blocks/annotations';
import { addFilterTexts } from '@/shared/filters/texts';
import { addOwnTexts } from '@/shared/own/texts';
import { addWriteTexts } from '@/shared/writes/texts';
import { addPeriodTexts } from '@/shared/period/texts';
import { addPointTexts } from '@/shared/points/texts';
import { addTableTexts } from '@/shared/table/texts';
import en from './en.json';
import es from './es.json';
import fr from './fr.json';
import ptBR from './pt-BR.json';

export const SUPPORTED_LOCALES = ['pt-BR', 'en', 'es', 'fr'] as const;
export type Locale = (typeof SUPPORTED_LOCALES)[number];

export const resources = {
  'pt-BR': ptBR,
  en,
  es,
  fr,
} as const;

void i18n
  .use(LanguageDetector)
  .use(textNumbers)
  .use(initReactI18next)
  .init({
    resources,
    fallbackLng: 'pt-BR',
    supportedLngs: [...SUPPORTED_LOCALES],
    defaultNS: 'common',
    ns: [
      // The name, logo, colors and themes of the organization.
      'brand',
      'common',
      // Whose the content is: the page of each customer, its team and its people.
      'customers',
      'templates',
      'glossary',
      'goals',
      // Each number on its own, the library, and where whoever looks after the data begins.
      'metrics',
      'data',
      'history',
      'operations',
      'account',
      'apiKeys',
      'webhooks',
      'slack',
      'referrals',
      'auth',
      'demo',
      'connections',
      // Copies of whole tables: /lake and its assistant.
      'lake',
      // The tables of it that are made of a query.
      'transforms',
      // The accounts of other services that are read on a schedule.
      'connectors',
      // What is written for the social networks, and who confirms it.
      'posts',
      // Pausing campaigns, turning them on and changing a creative.
      'ads',
      'models',
      'builder',
      // Ad-hoc exploration ("perguntar sem salvar") — the /explore surface.
      'explore',
      // The one editor of formulas: columns, metrics and summaries.
      'formulas',
      // "Explorar dados": the data browser (/browse) and the deterministic
      // auto-dashboard it generates.
      'browse',
      'xray',
      'kits',
      'solutions',
      'integration',
      'dash',
      // Files with all the rows of a table, made in the background.
      'exports',
      // Code that people write for the cards.
      'owncode',
      'audit',
      'embed',
      // The systems of the organization that say who somebody is.
      'hostLogins',
      'errors',
      'assistant',
      // What the assistant does by itself: researches and presentations.
      'studies',
      'notifications',
      // Notification CHANNELS (settings panel + the pickers inside the
      // subscription/alert dialogs) — separate from `notifications`, which is
      // about the schedules and thresholds themselves.
      'channels',
      'settings',
      // Chrome that only exists below the desktop breakpoint (nav drawer,
      // filter sheet, the editor's device preview).
      'mobile',
      // Shared by the two Monaco surfaces (widget SQL builder + sql-mode
      // model builder): snippets and query history.
      'sql',
      // Soft deletes made visible: the /trash screen and the copy the
      // delete confirmations borrow from it.
      'trash',
      // Timelines & events: the /timelines screen, the "marcar evento
      // aqui" flow on a chart and the per-dashboard toggle.
      'timelines',
      // Links with campaign marks and the calculators of ads, at /tools.
      'tools',
      // Server-side query history: the editors' "Histórico" panel and the
      // admin performance panel in Settings.
      'queryHistory',
      // Lineage & impact analysis: the "Uso e dependências" panels, the
      // impact notices in delete confirmations and the /lineage graph.
      'lineage',
      // Caching policies (org / connection / dashboard), the warm-up button
      // and the cache-health rollup in Settings › Uso.
      'cache',
      // Dataset persistence: the materialization panel on the model builder
      // and the freshness badge it puts on every widget built from one.
      'datasets',
      // Pre-aggregations: the rollup panel on the model builder, its
      // usage-derived suggestions, and the "respondido por pré-agregação"
      // badge the builder and the dashboard cells draw.
      'rollups',
      // The names of the parts of a model, for lists of what changed.
      'semanticCode',
      // The content as files, and its git repository (Settings › Integrations).
      'contentCode',
      // Table metadata admin: display names, hidden columns, semantic types
      // and FK label remapping over a RAW connection (Settings › Metadados).
      'metadata',
      // Navigation & trust: favorites, pinned items, "vistos recentemente"
      // and the verified badge (with its expiry copy).
      'governance',
      // First-run setup: the /getting-started checklist and the one-click
      // sample warehouse.
      'onboarding',
      // Contextual help: the "?" concept popovers and the teaching copy the
      // empty states borrow from them.
      'help',
      // The keyboard layer: the "?" cheat sheet and the hints menus render.
      'shortcuts',
      // The AI assistant OUTSIDE the studio chat: the embed/public-link
      // switches that turn it on and the organization key that funds it.
      'embedAssistant',
      // Scheduled deliveries that carry an AI narrative: the subscription
      // mode selector and its insight options.
      'digest',
      // Writing in the databases of the customers: who sets it, and the card.
      'writing',
    ],
    interpolation,
    detection: {
      order: ['localStorage', 'navigator'],
      lookupLocalStorage: 'md.locale',
      caches: ['localStorage'],
    },
  });
addPeriodTexts(i18n);
addTableTexts(i18n);
addPointTexts(i18n);
addFilterTexts(i18n);
addWriteTexts(i18n);
addOwnTexts(i18n);

/*
 * Block renderers format numbers through their own module-level locale:
 * src/shared/blocks may not import this instance (it is shared with the embed
 * iframe, which runs a detached i18next), so the locale is PUSHED to it
 * instead. Kept in sync here — once at boot and on every language change.
 */
// The document language must follow visible copy for speech pronunciation.
const setDocumentLanguage = (language: string) => {
  if (typeof document !== 'undefined')
    document.documentElement.lang = i18n.resolvedLanguage || language;
};
setDocumentLanguage(i18n.language);
i18n.on('languageChanged', setDocumentLanguage);

setBlockLocale(i18n.language);
i18n.on('languageChanged', setBlockLocale);

/*
 * Same side channel, same reason, for the ONE string a chart draws by itself:
 * the "+N eventos" label of a collapsed timeline-event marker. The template
 * keeps its `{{count}}` placeholder — the renderer fills it per marker.
 */
const pushMarkerStrings = () => setEventMarkerStrings({ more: i18n.t('timelines:marker.more') });
pushMarkerStrings();
i18n.on('languageChanged', pushMarkerStrings);

export default i18n;
