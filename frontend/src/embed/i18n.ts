/**
 * Embed i18n — its OWN i18next instance with inline resources, fully
 * detached from the studio bundles (the iframe must never pull the studio
 * module graph). The host picks the language via host:init.locale; until it
 * arrives we guess from the browser. Inline (not src/app/i18n) on purpose —
 * check-i18n.mjs governs the studio bundles; parity here is by structure.
 */
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import { interpolation, textNumbers } from '@/shared/text-numbers';
import { addPdfTexts } from '@/shared/export/pdf-texts';
import { addFilterTexts } from '@/shared/filters/texts';
import { addOwnTexts } from '@/shared/own/texts';
import { addWriteTexts } from '@/shared/writes/texts';
import { addPeriodTexts } from '@/shared/period/texts';
import { addPointTexts } from '@/shared/points/texts';
import { addTableTexts } from '@/shared/table/texts';

const resources = {
  'pt-BR': {
    embed: {
      connecting: 'Conectando…',
      loading: 'Carregando dashboard…',
      error: 'Não foi possível carregar o dashboard.',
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
        locked: 'Filtro fixado pela incorporação',
      },
      fs: {
        viz: 'Visualização',
        data: 'Dados',
        close: 'Fechar',
        downloads: 'Downloads',
        refreshing: 'Atualizando resultado…',
        dataFor: 'Dados de {{name}}',
        column: 'Coluna {{index}}',
        export: 'Exportar XLSX',
        exportCsv: 'Exportar CSV',
      },
      state: {
        expiredTitle: 'Sessão expirada',
        expiredDesc:
          'O acesso a este dashboard expirou. A página que o incorporou precisa renovar o token.',
        siteTitle: 'Este site não pode mostrar este dashboard',
        siteDesc: 'Quem publicou o dashboard precisa autorizar o endereço deste site.',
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
      dev: { banner: 'Modo de desenvolvimento — sessão via URL (nunca em produção)' },
      // The one string a CHART draws by itself: the collapsed event marker.
      marker: { more: '+{{count}} eventos' },
    },
  },
  en: {
    embed: {
      connecting: 'Connecting…',
      loading: 'Loading dashboard…',
      error: 'Could not load the dashboard.',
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
        locked: 'Filter pinned by the embed',
      },
      fs: {
        viz: 'Visualization',
        data: 'Data',
        close: 'Close',
        downloads: 'Downloads',
        refreshing: 'Refreshing result…',
        dataFor: 'Data for {{name}}',
        column: 'Column {{index}}',
        export: 'Export XLSX',
        exportCsv: 'Export CSV',
      },
      state: {
        expiredTitle: 'Session expired',
        expiredDesc:
          'Access to this dashboard has expired. The embedding page must refresh the token.',
        siteTitle: 'This site may not show this dashboard',
        siteDesc: 'Whoever published the dashboard has to allow the address of this site.',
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
      dev: { banner: 'Development mode — session via URL (never in production)' },
      marker: { more: '+{{count}} events' },
    },
  },
  es: {
    embed: {
      connecting: 'Conectando…',
      loading: 'Cargando dashboard…',
      error: 'No se pudo cargar el dashboard.',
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
        locked: 'Filtro fijado por la incrustación',
      },
      fs: {
        viz: 'Visualización',
        data: 'Datos',
        close: 'Cerrar',
        downloads: 'Descargas',
        refreshing: 'Actualizando resultado…',
        dataFor: 'Datos de {{name}}',
        column: 'Columna {{index}}',
        export: 'Exportar XLSX',
        exportCsv: 'Exportar CSV',
      },
      state: {
        expiredTitle: 'Sesión expirada',
        expiredDesc:
          'El acceso a este dashboard expiró. La página que lo incrustó debe renovar el token.',
        siteTitle: 'Este sitio no puede mostrar este dashboard',
        siteDesc: 'Quien publicó el dashboard debe autorizar la dirección de este sitio.',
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
      dev: { banner: 'Modo de desarrollo — sesión vía URL (nunca en producción)' },
      marker: { more: '+{{count}} eventos' },
    },
  },
  fr: {
    embed: {
      connecting: 'Connexion…',
      loading: 'Chargement du tableau de bord…',
      error: 'Impossible de charger le tableau de bord.',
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
        locked: 'Filtre fixé par l’intégration',
      },
      fs: {
        viz: 'Visualisation',
        data: 'Données',
        close: 'Fermer',
        downloads: 'Téléchargements',
        refreshing: 'Actualisation du résultat…',
        dataFor: 'Données de {{name}}',
        column: 'Colonne {{index}}',
        export: 'Exporter en XLSX',
        exportCsv: 'Exporter en CSV',
      },
      state: {
        expiredTitle: 'Session expirée',
        expiredDesc:
          'L’accès à ce tableau de bord a expiré. La page qui l’intègre doit renouveler le jeton.',
        siteTitle: 'Ce site ne peut pas afficher ce tableau de bord',
        siteDesc:
          'La personne qui a publié le tableau de bord doit autoriser l’adresse de ce site.',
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
      dev: { banner: 'Mode développement — session via l’URL (jamais en production)' },
      marker: { more: '+{{count}} événements' },
    },
  },
} as const;

/**
 * BCP-47 tag → bundle. Only the primary subtag decides, so 'pt', 'pt-PT',
 * 'es-MX' and 'es-419' all land on the language they speak; anything else
 * falls back to en (the host may send a locale we do not translate).
 */
export function resolveLocale(tag: string | null | undefined): keyof typeof resources {
  const primary = (tag ?? '').toLowerCase();
  if (primary.startsWith('pt')) return 'pt-BR';
  if (primary.startsWith('es')) return 'es';
  if (primary.startsWith('fr')) return 'fr';
  return 'en';
}

function detectLocale(): string {
  return resolveLocale(navigator.language);
}

export const embedI18n = createInstance();

void embedI18n.use(textNumbers).use(initReactI18next).init({
  resources,
  lng: detectLocale(),
  fallbackLng: 'pt-BR',
  defaultNS: 'embed',
  interpolation,
});
addPeriodTexts(embedI18n);
addTableTexts(embedI18n);
addPointTexts(embedI18n);
addFilterTexts(embedI18n);
addWriteTexts(embedI18n);
addOwnTexts(embedI18n);
addPdfTexts(embedI18n);
