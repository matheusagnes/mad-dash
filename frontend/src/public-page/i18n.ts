/**
 * Public-page i18n — its OWN i18next instance with inline resources, fully
 * detached from the studio bundles, mirroring the embed entry's approach
 * (src/embed/i18n.ts). Inline rather than src/app/i18n on purpose: a
 * standalone entry must not pull the studio's namespace bundles just to say
 * "Carregando…".
 *
 * WHOSE LANGUAGE. A published link is an ARTIFACT with an author, not a
 * conversation with a reader: the dashboard's own title, its widget names,
 * its axis labels and every string a human typed into it are in the
 * workspace's language, so relabelling the chrome around them in the
 * visitor's browser language produces "Export PDF" over `Receita mensal`.
 * The precedence is therefore
 *
 *   ?lang= on the URL   an explicit, deliberate override — whoever shared the
 *                       link (or the visitor) asked for this language;
 *   the workspace       the language the dashboard was authored and published
 *                       in (`locale` on the bootstrap document), which is
 *                       what the content around the chrome is already in;
 *   the browser         only when the workspace never chose one.
 *
 * The instance boots on `?lang=` / browser because the snapshot has not
 * arrived yet; `applyPublishedLocale` adopts the workspace's choice as soon
 * as it does — the same late-binding EmbedApp already does for host:init.
 */
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import { addPdfTexts } from '@/shared/export/pdf-texts';
import { addFilterTexts } from '@/shared/filters/texts';
import { addOwnTexts } from '@/shared/own/texts';
import { addPeriodTexts } from '@/shared/period/texts';
import { addPointTexts } from '@/shared/points/texts';
import { addTableTexts } from '@/shared/table/texts';
import { setEventMarkerStrings } from '@/shared/blocks/annotations';
import { setBlockLocale } from '@/shared/blocks/format';
import { interpolation, textNumbers } from '@/shared/text-numbers';

const resources = {
  'pt-BR': {
    pub: {
      loading: 'Carregando…',
      error: 'Não foi possível carregar esta página.',
      retry: 'Tentar novamente',
      canvas: { empty: 'Este dashboard ainda não tem análises.' },
      widget: {
        error: 'Não foi possível desenhar a análise.',
        refresh: 'Atualizar',
        expand: 'Expandir',
        truncated: 'parcial',
      },
      filter: {
        all: 'Todos',
        yes: 'Sim',
        no: 'Não',
        from: 'de',
        to: 'até',
        apply: 'Aplicar',
        clear: 'Limpar filtros',
        title: 'Filtros',
        active_one: '{{count}} filtro ativo',
        active_other: '{{count}} filtros ativos',
      },
      fs: {
        viz: 'Visualização',
        data: 'Dados',
        close: 'Fechar',
        downloads: 'Downloads',
        refreshing: 'Atualizando resultado…',
        dataFor: 'Dados de {{name}}',
        column: 'Coluna {{index}}',
      },
      state: {
        goneTitle: 'Link indisponível',
        goneDesc:
          'Este link público não existe mais ou foi revogado. Peça um novo a quem compartilhou.',
      },
      password: {
        title: 'Este link tem senha',
        desc: 'Digite a senha que você recebeu de quem compartilhou.',
        label: 'Senha',
        open: 'Abrir',
        opening: 'Abrindo…',
        wrong: 'A senha não é esta. Confira e tente de novo.',
        tooMany: 'Muitas tentativas. Espere um pouco e tente de novo.',
        failed: 'Não foi possível abrir. Tente de novo.',
      },
      assistant: {
        title: 'Assistente',
        launch: 'Abrir o assistente do dashboard',
        close: 'Fechar o assistente',
        transcript: 'Perguntas e respostas do assistente',
        placeholder: 'Pergunte algo sobre estes dados…',
        send: 'Perguntar',
        thinking: 'Pensando…',
        retry: 'Tentar novamente',
        emptyTitle: 'Pergunte o que quiser sobre os números deste dashboard.',
        suggestionsLabel: 'Sugestões de perguntas',
        suggestion1: 'Qual foi o destaque do período?',
        suggestion2: 'O que mais chama atenção nestes números?',
        suggestion3: 'Como está a evolução em relação ao período anterior?',
        scope: 'O assistente lê apenas este dashboard, com os filtros que você aplicou.',
        usageLeft_one: 'Resta {{count}} pergunta neste mês.',
        usageLeft_other: 'Restam {{count}} perguntas neste mês.',
        errorGeneric: 'Não foi possível responder agora.',
        errorUnavailable: 'O assistente está indisponível no momento.',
        errorRate: 'Muitas perguntas seguidas. Tente de novo em instantes.',
        errorRateIn: 'Muitas perguntas seguidas. Tente de novo em {{seconds}} segundos.',
        limitTitle: 'Limite de perguntas atingido',
        limitBody:
          'As perguntas deste período acabaram. A cota é renovada automaticamente no próximo período.',
        limitBodyCount:
          'Você já usou as {{limit}} perguntas deste {{period}}. A cota é renovada automaticamente no próximo período.',
        period: { month: 'mês', day: 'dia', hour: 'hora' },
      },
      timeline: {
        empty: 'Nada aconteceu nesta linha do tempo ainda.',
        more: 'Há eventos mais antigos, que não aparecem aqui.',
      },
      foot: {
        version: 'versão publicada {{version}}',
        readonly: 'Visualização pública somente leitura',
      },
      // The one string a CHART draws by itself: the collapsed event marker.
      marker: { more: '+{{count}} eventos' },
    },
  },
  en: {
    pub: {
      loading: 'Loading…',
      error: 'Could not load this page.',
      retry: 'Try again',
      canvas: { empty: 'This dashboard has no analyses yet.' },
      widget: {
        error: 'Could not draw the analysis.',
        refresh: 'Refresh',
        expand: 'Expand',
        truncated: 'partial',
      },
      filter: {
        all: 'All',
        yes: 'Yes',
        no: 'No',
        from: 'from',
        to: 'to',
        apply: 'Apply',
        clear: 'Clear filters',
        title: 'Filters',
        active_one: '{{count}} active filter',
        active_other: '{{count}} active filters',
      },
      fs: {
        viz: 'Visualization',
        data: 'Data',
        close: 'Close',
        downloads: 'Downloads',
        refreshing: 'Refreshing result…',
        dataFor: 'Data for {{name}}',
        column: 'Column {{index}}',
      },
      state: {
        goneTitle: 'Link unavailable',
        goneDesc:
          'This public link no longer exists or has been revoked. Ask whoever shared it for a new one.',
      },
      password: {
        title: 'This link has a password',
        desc: 'Type the password that you got from whoever shared it.',
        label: 'Password',
        open: 'Open',
        opening: 'Opening…',
        wrong: 'This is not the password. Check it and try again.',
        tooMany: 'Too many attempts. Wait a little and try again.',
        failed: 'It could not be opened. Try again.',
      },
      assistant: {
        title: 'Assistant',
        launch: 'Open the dashboard assistant',
        close: 'Close the assistant',
        transcript: 'Assistant questions and answers',
        placeholder: 'Ask anything about this data…',
        send: 'Ask',
        thinking: 'Thinking…',
        retry: 'Try again',
        emptyTitle: 'Ask anything about the numbers on this dashboard.',
        suggestionsLabel: 'Suggested questions',
        suggestion1: 'What stood out this period?',
        suggestion2: 'What is most notable in these numbers?',
        suggestion3: 'How does this compare with the previous period?',
        scope: 'The assistant reads only this dashboard, under the filters you applied.',
        usageLeft_one: '{{count}} question left this month.',
        usageLeft_other: '{{count}} questions left this month.',
        errorGeneric: 'Could not answer right now.',
        errorUnavailable: 'The assistant is unavailable at the moment.',
        errorRate: 'Too many questions in a row. Try again in a moment.',
        errorRateIn: 'Too many questions in a row. Try again in {{seconds}} seconds.',
        limitTitle: 'Question limit reached',
        limitBody:
          'This period’s questions are used up. The allowance renews automatically next period.',
        limitBodyCount:
          'You have used all {{limit}} questions for this {{period}}. The allowance renews automatically next period.',
        period: { month: 'month', day: 'day', hour: 'hour' },
      },
      timeline: {
        empty: 'Nothing has happened in this timeline yet.',
        more: 'There are older events, which are not shown here.',
      },
      foot: {
        version: 'published version {{version}}',
        readonly: 'Read-only public view',
      },
      marker: { more: '+{{count}} events' },
    },
  },
  es: {
    pub: {
      loading: 'Cargando…',
      error: 'No se pudo cargar esta página.',
      retry: 'Intentar de nuevo',
      canvas: { empty: 'Este dashboard todavía no tiene análisis.' },
      widget: {
        error: 'No se pudo dibujar el análisis.',
        refresh: 'Actualizar',
        expand: 'Expandir',
        truncated: 'parcial',
      },
      filter: {
        all: 'Todos',
        yes: 'Sí',
        no: 'No',
        from: 'de',
        to: 'hasta',
        apply: 'Aplicar',
        clear: 'Limpiar filtros',
        title: 'Filtros',
        active_one: '{{count}} filtro activo',
        active_other: '{{count}} filtros activos',
      },
      fs: {
        viz: 'Visualización',
        data: 'Datos',
        close: 'Cerrar',
        downloads: 'Descargas',
        refreshing: 'Actualizando resultado…',
        dataFor: 'Datos de {{name}}',
        column: 'Columna {{index}}',
      },
      state: {
        goneTitle: 'Enlace no disponible',
        goneDesc:
          'Este enlace público ya no existe o fue revocado. Pídele uno nuevo a quien lo compartió.',
      },
      password: {
        title: 'Este enlace tiene contraseña',
        desc: 'Escribe la contraseña que te dio quien lo compartió.',
        label: 'Contraseña',
        open: 'Abrir',
        opening: 'Abriendo…',
        wrong: 'Esa no es la contraseña. Revísala e inténtalo de nuevo.',
        tooMany: 'Demasiados intentos. Espera un poco e inténtalo de nuevo.',
        failed: 'No se pudo abrir. Inténtalo de nuevo.',
      },
      assistant: {
        title: 'Asistente',
        launch: 'Abrir el asistente del dashboard',
        close: 'Cerrar el asistente',
        transcript: 'Preguntas y respuestas del asistente',
        placeholder: 'Pregunta lo que quieras sobre estos datos…',
        send: 'Preguntar',
        thinking: 'Pensando…',
        retry: 'Intentar de nuevo',
        emptyTitle: 'Pregunta lo que quieras sobre los números de este dashboard.',
        suggestionsLabel: 'Preguntas sugeridas',
        suggestion1: '¿Qué se destacó en el período?',
        suggestion2: '¿Qué llama más la atención en estos números?',
        suggestion3: '¿Cómo va la evolución frente al período anterior?',
        scope: 'El asistente lee solo este dashboard, con los filtros que aplicaste.',
        usageLeft_one: 'Queda {{count}} pregunta este mes.',
        usageLeft_other: 'Quedan {{count}} preguntas este mes.',
        errorGeneric: 'No se pudo responder ahora.',
        errorUnavailable: 'El asistente no está disponible en este momento.',
        errorRate: 'Demasiadas preguntas seguidas. Inténtalo de nuevo en un momento.',
        errorRateIn: 'Demasiadas preguntas seguidas. Inténtalo de nuevo en {{seconds}} segundos.',
        limitTitle: 'Límite de preguntas alcanzado',
        limitBody:
          'Se acabaron las preguntas de este período. La cuota se renueva automáticamente en el próximo período.',
        limitBodyCount:
          'Ya usaste las {{limit}} preguntas de este {{period}}. La cuota se renueva automáticamente en el próximo período.',
        period: { month: 'mes', day: 'día', hour: 'hora' },
      },
      timeline: {
        empty: 'Todavía no pasó nada en esta línea de tiempo.',
        more: 'Hay eventos más antiguos, que no aparecen aquí.',
      },
      foot: {
        version: 'versión publicada {{version}}',
        readonly: 'Vista pública de solo lectura',
      },
      marker: { more: '+{{count}} eventos' },
    },
  },
  fr: {
    pub: {
      loading: 'Chargement…',
      error: 'Impossible de charger cette page.',
      retry: 'Réessayer',
      canvas: { empty: 'Ce tableau de bord n’a pas encore d’analyses.' },
      widget: {
        error: 'Impossible de dessiner l’analyse.',
        refresh: 'Actualiser',
        expand: 'Agrandir',
        truncated: 'partiel',
      },
      filter: {
        all: 'Tous',
        yes: 'Oui',
        no: 'Non',
        from: 'de',
        to: 'à',
        apply: 'Appliquer',
        clear: 'Effacer les filtres',
        title: 'Filtres',
        active_one: '{{count}} filtre actif',
        active_other: '{{count}} filtres actifs',
      },
      fs: {
        viz: 'Visualisation',
        data: 'Données',
        close: 'Fermer',
        downloads: 'Téléchargements',
        refreshing: 'Actualisation du résultat…',
        dataFor: 'Données de {{name}}',
        column: 'Colonne {{index}}',
      },
      state: {
        goneTitle: 'Lien indisponible',
        goneDesc:
          'Ce lien public n’existe plus ou a été révoqué. Demandez-en un nouveau à la personne qui l’a partagé.',
      },
      password: {
        title: 'Ce lien a un mot de passe',
        desc: 'Saisissez le mot de passe reçu de la personne qui l’a partagé.',
        label: 'Mot de passe',
        open: 'Ouvrir',
        opening: 'Ouverture…',
        wrong: 'Ce n’est pas le bon mot de passe. Vérifiez et réessayez.',
        tooMany: 'Trop de tentatives. Patientez un peu et réessayez.',
        failed: 'Impossible d’ouvrir. Réessayez.',
      },
      assistant: {
        title: 'Assistant',
        launch: 'Ouvrir l’assistant du tableau de bord',
        close: 'Fermer l’assistant',
        transcript: 'Questions et réponses de l’assistant',
        placeholder: 'Posez une question sur ces données…',
        send: 'Demander',
        thinking: 'Réflexion…',
        retry: 'Réessayer',
        emptyTitle: 'Posez toute question sur les chiffres de ce tableau de bord.',
        suggestionsLabel: 'Suggestions de questions',
        suggestion1: 'Quel a été le fait marquant de la période ?',
        suggestion2: 'Qu’est-ce qui attire le plus l’attention dans ces chiffres ?',
        suggestion3: 'Comment cela évolue-t-il par rapport à la période précédente ?',
        scope:
          'L’assistant ne lit que ce tableau de bord, avec les filtres que vous avez appliqués.',
        usageLeft_one: 'Il reste {{count}} question ce mois-ci.',
        usageLeft_other: 'Il reste {{count}} questions ce mois-ci.',
        errorGeneric: 'Impossible de répondre pour le moment.',
        errorUnavailable: 'L’assistant est indisponible pour le moment.',
        errorRate: 'Trop de questions à la suite. Réessayez dans un instant.',
        errorRateIn: 'Trop de questions à la suite. Réessayez dans {{seconds}} secondes.',
        limitTitle: 'Limite de questions atteinte',
        limitBody:
          'Les questions de cette période sont épuisées. Le quota se renouvelle automatiquement à la période suivante.',
        limitBodyCount:
          'Vous avez utilisé les {{limit}} questions de ce {{period}}. Le quota se renouvelle automatiquement à la période suivante.',
        period: { month: 'mois', day: 'jour', hour: 'créneau horaire' },
      },
      timeline: {
        empty: 'Il ne s’est encore rien passé sur cette chronologie.',
        more: 'Il y a des événements plus anciens, qui ne sont pas affichés ici.',
      },
      foot: {
        version: 'version publiée {{version}}',
        readonly: 'Consultation publique en lecture seule',
      },
      marker: { more: '+{{count}} événements' },
    },
  },
} as const;

/** The `?lang=` override, or null when the URL asks for nothing. */
export function requestedLocale(search = ''): string | null {
  const raw = (new URLSearchParams(search).get('lang') ?? '').trim();
  return raw === '' ? null : raw;
}

/**
 * The winning tag, before it is collapsed onto a bundle: `?lang=`, then the
 * workspace's publishing language, then the browser. See the module docblock
 * for why the workspace outranks the visitor.
 */
function preferredTag(
  search: string,
  navigatorLanguage: string,
  orgLocale?: string | null,
): string {
  const requested = requestedLocale(search);
  if (requested !== null) return requested;

  const workspace = (orgLocale ?? '').trim();

  return workspace !== '' ? workspace : navigatorLanguage.trim();
}

/**
 * Which BUNDLE to speak. Only the primary subtag decides, so 'pt', 'pt-PT',
 * 'es-MX' and 'es-419' all land on the language they speak; anything we do
 * not translate falls back to en.
 */
export function detectLocale(
  search = '',
  navigatorLanguage = '',
  orgLocale?: string | null,
): keyof typeof resources {
  const requested = preferredTag(search, navigatorLanguage, orgLocale).toLowerCase();
  if (requested.startsWith('pt')) return 'pt-BR';
  if (requested.startsWith('es')) return 'es';
  if (requested.startsWith('fr')) return 'fr';
  return 'en';
}

/**
 * The tag Intl should format numbers with — the RAW request ('es-MX', 'en-GB'),
 * not the collapsed bundle tag: a Mexican visitor reads the Spanish copy but
 * still expects "1,234.56". An unparseable tag is harmless, `formatNumber`
 * already falls back on a bad locale.
 */
export function formattingLocale(
  search = '',
  navigatorLanguage = '',
  orgLocale?: string | null,
): string {
  const requested = preferredTag(search, navigatorLanguage, orgLocale);
  return requested !== '' ? requested : detectLocale(search, navigatorLanguage, orgLocale);
}

export const publicI18n = createInstance();

void publicI18n
  .use(textNumbers)
  .use(initReactI18next)
  .init({
    resources,
    lng:
      typeof window === 'undefined'
        ? 'pt-BR'
        : detectLocale(window.location.search, navigator.language ?? ''),
    fallbackLng: 'pt-BR',
    defaultNS: 'pub',
    interpolation,
  });
addPeriodTexts(publicI18n);
addTableTexts(publicI18n);
addPointTexts(publicI18n);
addFilterTexts(publicI18n);
addOwnTexts(publicI18n);
addPdfTexts(publicI18n);

/**
 * Adopt the workspace's publishing language once the snapshot names one, or the
 * answer that asks for the password: both pages speak the same.
 *
 * A no-op when the URL carried `?lang=` (an explicit override outranks
 * everything) or when the workspace never chose a language. Moves the copy
 * bundle AND the two side channels the block renderers read their locale
 * from, so numbers and the "+N eventos" marker follow the words.
 */
export function applyPublishedLocale(
  orgLocale: string | null | undefined,
  search = typeof window === 'undefined' ? '' : window.location.search,
): void {
  const tag = (orgLocale ?? '').trim();
  if (tag === '' || requestedLocale(search) !== null) return;

  void publicI18n.changeLanguage(detectLocale('', '', tag));
  setBlockLocale(tag);
  setEventMarkerStrings({ more: publicI18n.t('marker.more') });
}
