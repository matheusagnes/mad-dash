/**
 * Public-page i18n — its OWN i18next instance with inline resources, fully
 * detached from the studio bundles, mirroring the embed entry's approach
 * (src/embed/i18n.ts). Inline rather than src/app/i18n on purpose: a
 * standalone entry must not pull the studio's namespace bundles just to say
 * "Carregando…".
 *
 * WHOSE LANGUAGE. The page that asks for the password and the dashboard after
 * it follow one rule:
 *
 *   ?lang= on the URL   the language that whoever shares the link chose for it;
 *   the browser         when it is in a language that the page speaks;
 *   the organization    for everybody else, in place of an English that neither
 *                       the visitor nor the author asked for.
 *
 * The organization is only known with the first answer of the server, so
 * `applyPublishedLocale` adopts its language then.
 */
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import { addPdfTexts } from '@/shared/export/pdf-texts';
import { addFilterTexts } from '@/shared/filters/texts';
import { addPeriodTexts } from '@/shared/period/texts';
import { addTableTexts } from '@/shared/table/texts';
import { setEventMarkerStrings } from '@/shared/blocks/annotations';
import { setBlockLocale } from '@/shared/blocks/format';
import { interpolation, textNumbers } from '@/shared/text-numbers';

const resources = {
  'pt-BR': {
    pub: {
      loading: 'Carregando dashboard…',
      error: 'Não foi possível carregar o dashboard.',
      retry: 'Tentar novamente',
      canvas: { empty: 'Este dashboard ainda não tem widgets.' },
      widget: {
        error: 'Não foi possível renderizar o widget.',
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
          'Este link público não existe mais ou foi revogado. Peça um novo a quem compartilhou o dashboard.',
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
      loading: 'Loading dashboard…',
      error: 'Could not load the dashboard.',
      retry: 'Try again',
      canvas: { empty: 'This dashboard has no widgets yet.' },
      widget: {
        error: 'Could not render the widget.',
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
          'This public link no longer exists or has been revoked. Ask whoever shared the dashboard for a new one.',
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
      foot: {
        version: 'published version {{version}}',
        readonly: 'Read-only public view',
      },
      marker: { more: '+{{count}} events' },
    },
  },
  es: {
    pub: {
      loading: 'Cargando dashboard…',
      error: 'No se pudo cargar el dashboard.',
      retry: 'Intentar de nuevo',
      canvas: { empty: 'Este dashboard todavía no tiene widgets.' },
      widget: {
        error: 'No se pudo renderizar el widget.',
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
          'Este enlace público ya no existe o fue revocado. Pídele uno nuevo a quien compartió el dashboard.',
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
      foot: {
        version: 'versión publicada {{version}}',
        readonly: 'Vista pública de solo lectura',
      },
      marker: { more: '+{{count}} eventos' },
    },
  },
} as const;

/** The `?lang=` override, or null when the URL asks for nothing. */
export function requestedLocale(search = ''): string | null {
  const raw = (new URLSearchParams(search).get('lang') ?? '').trim();
  return raw === '' ? null : raw;
}

const spoken = (tag: string) => /^(pt|es|en)\b/i.test(tag);

/** The tag of the rule above, before it is collapsed onto a bundle. */
function preferredTag(
  search: string,
  navigatorLanguage: string,
  orgLocale?: string | null,
): string {
  const requested = requestedLocale(search);
  if (requested !== null) return requested;

  const visitor = navigatorLanguage.trim();
  return spoken(visitor) ? visitor : (orgLocale ?? '').trim() || visitor;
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

void publicI18n.use(textNumbers).use(initReactI18next).init({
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
addFilterTexts(publicI18n);
addPdfTexts(publicI18n);

/**
 * Adopt the language of the organization once the server said it, for a visitor
 * whose own the page does not speak. Moves the copy bundle AND the two side
 * channels the block renderers read their locale from, so numbers and the
 * "+N eventos" marker follow the words.
 */
export function applyPublishedLocale(
  orgLocale: string | null | undefined,
  search = typeof window === 'undefined' ? '' : window.location.search,
  navigatorLanguage = typeof navigator === 'undefined' ? '' : (navigator.language ?? ''),
): void {
  void publicI18n.changeLanguage(detectLocale(search, navigatorLanguage, orgLocale));
  setBlockLocale(formattingLocale(search, navigatorLanguage, orgLocale));
  setEventMarkerStrings({ more: publicI18n.t('marker.more') });
}
