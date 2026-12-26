/** The words that the three filter bars share. Each bundle registers them in its own i18next. */
import type { i18n as I18n } from 'i18next';

const ptBR = {
  all: 'Todos',
  yes: 'Sim',
  no: 'Não',
  perCard: 'Definido por gráfico',
  asSaved: 'Como foi salvo',
  unit_day: 'Dia',
  unit_week: 'Semana',
  unit_month: 'Mês',
  unit_quarter: 'Trimestre',
  unit_year: 'Ano',
  loading: 'Carregando opções…',
  failed: 'As opções não carregaram.',
  retry: 'Tentar de novo',
  more: 'Há mais opções. Procure pelo nome.',
  none: 'Nenhuma opção',
  search: 'Procurar em {{label}}',
  apply: 'Aplicar filtros',
  waiting_one: '{{count}} filtro ainda não aplicado',
  waiting_other: '{{count}} filtros ainda não aplicados',
  undo: 'Desfazer',
  checking: 'Conferindo os outros filtros…',
  boardFailed: 'Tente de novo. Se continuar, avise quem publicou o dashboard.',
  tooMany: 'Muitos pedidos seguidos. Espere um instante e tente de novo.',
  badValue: 'Falta o valor de um filtro, ou ele não serve para esta análise.',
  nothingLeft: 'Nenhum cartão tem resultado com estes filtros.',
  linkClosed: 'Este link abre um painel que você não pode ver.',
  newTab: '(abre em outra aba)',
  pictureLoading: 'Carregando a imagem…',
  pictureFailed: 'A imagem não carregou.',
  pictureLink: 'Imagem com link',
};

const en: typeof ptBR = {
  all: 'All',
  yes: 'Yes',
  no: 'No',
  perCard: 'Defined per chart',
  asSaved: 'As saved',
  unit_day: 'Day',
  unit_week: 'Week',
  unit_month: 'Month',
  unit_quarter: 'Quarter',
  unit_year: 'Year',
  loading: 'Loading the options…',
  failed: 'The options did not load.',
  retry: 'Try again',
  more: 'There are more options. Search by name.',
  none: 'No options',
  search: 'Search in {{label}}',
  apply: 'Apply filters',
  waiting_one: '{{count}} filter not applied yet',
  waiting_other: '{{count}} filters not applied yet',
  undo: 'Undo',
  checking: 'Checking the other filters…',
  boardFailed: 'Try again. If it goes on, tell whoever published the dashboard.',
  tooMany: 'Too many requests in a row. Wait a moment and try again.',
  badValue: 'The value of a filter is missing, or it does not suit this analysis.',
  nothingLeft: 'No card has results with these filters.',
  linkClosed: 'This link opens a dashboard that you may not see.',
  newTab: '(opens in another tab)',
  pictureLoading: 'Loading the picture…',
  pictureFailed: 'The picture did not load.',
  pictureLink: 'Picture with a link',
};

const es: typeof ptBR = {
  all: 'Todos',
  yes: 'Sí',
  no: 'No',
  perCard: 'Definido por gráfico',
  asSaved: 'Como se guardó',
  unit_day: 'Día',
  unit_week: 'Semana',
  unit_month: 'Mes',
  unit_quarter: 'Trimestre',
  unit_year: 'Año',
  loading: 'Cargando opciones…',
  failed: 'Las opciones no cargaron.',
  retry: 'Intentar de nuevo',
  more: 'Hay más opciones. Busque por el nombre.',
  none: 'Ninguna opción',
  search: 'Buscar en {{label}}',
  apply: 'Aplicar filtros',
  waiting_one: '{{count}} filtro aún sin aplicar',
  waiting_other: '{{count}} filtros aún sin aplicar',
  undo: 'Deshacer',
  checking: 'Comprobando los otros filtros…',
  boardFailed: 'Inténtalo de nuevo. Si continúa, avisa a quien publicó el dashboard.',
  tooMany: 'Demasiadas solicitudes seguidas. Espera un momento e inténtalo de nuevo.',
  badValue: 'Falta el valor de un filtro, o no sirve para este análisis.',
  nothingLeft: 'Ninguna tarjeta tiene resultados con estos filtros.',
  linkClosed: 'Este enlace abre un tablero que usted no puede ver.',
  newTab: '(se abre en otra pestaña)',
  pictureLoading: 'Cargando la imagen…',
  pictureFailed: 'La imagen no cargó.',
  pictureLink: 'Imagen con enlace',
};

export function addFilterTexts(i18n: I18n): void {
  for (const [language, texts] of Object.entries({ 'pt-BR': ptBR, en, es })) {
    i18n.addResourceBundle(language, 'filters', texts);
  }
}

/** Why a card has no result. The message of the server is for who writes programs. */
export function cardFailure(code: string | undefined): string | undefined {
  if (code === 'rate_limit.exceeded') return 'filters:tooMany';
  return code === 'params.invalid' ? 'filters:badValue' : undefined;
}
