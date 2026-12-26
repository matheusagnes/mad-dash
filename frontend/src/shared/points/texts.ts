/** The words of the menu of a point, for the three bundles that show it. */
import type { i18n as I18n } from 'i18next';

const ptBR = {
  open: 'Explorar os números deste cartão',
  menu: 'O que fazer com {{point}}',
  whole: 'O cartão inteiro',
  filter: 'Filtrar o painel por este valor',
  records: 'Ver os registros',
  recordsOf: 'Ver os registros de {{metric}}',
  zoom: 'Ver por {{period}}',
  down: 'Descer para {{group}}',
  by: 'Quebrar por…',
  rest: 'Comparar com o resto por…',
  xray: 'Raio-x deste ponto',
  explore: 'Abrir na exploração',
  choose: 'Escolher um ponto…',
  back: 'Voltar',
  search: 'Buscar',
  none: 'Nada encontrado',
  path: 'Caminho até aqui',
  start: 'Início',
  didRecords: 'registros',
  didBy: 'por {{group}}',
  didRest: 'comparado por {{group}}',
  thisPoint: 'Este ponto',
  theRest: 'O restante',
  thisPart: 'Este ponto (% do seu total)',
  theRestPart: 'O restante (% do seu total)',
  groupBy: '{{group}} por {{period}}',
  'period.hour': 'hora',
  'period.day': 'dia',
  'period.week': 'semana',
  'period.month': 'mês',
  'period.quarter': 'trimestre',
  'period.year': 'ano',
};

type Texts = Record<keyof typeof ptBR, string>;

const en: Texts = {
  open: 'Explore the numbers of this card',
  menu: 'What to do with {{point}}',
  whole: 'The whole card',
  filter: 'Filter the dashboard by this value',
  records: 'See the records',
  recordsOf: 'See the records of {{metric}}',
  zoom: 'See by {{period}}',
  down: 'Go down to {{group}}',
  by: 'Break down by…',
  rest: 'Compare with the rest by…',
  xray: 'X-ray of this point',
  explore: 'Open in Explore',
  choose: 'Choose a point…',
  back: 'Back',
  search: 'Search',
  none: 'Nothing found',
  path: 'The way here',
  start: 'Start',
  didRecords: 'records',
  didBy: 'by {{group}}',
  didRest: 'compared by {{group}}',
  thisPoint: 'This point',
  theRest: 'The rest',
  thisPart: 'This point (% of its total)',
  theRestPart: 'The rest (% of its total)',
  groupBy: '{{group}} by {{period}}',
  'period.hour': 'hour',
  'period.day': 'day',
  'period.week': 'week',
  'period.month': 'month',
  'period.quarter': 'quarter',
  'period.year': 'year',
};

const es: Texts = {
  open: 'Explorar los números de esta tarjeta',
  menu: 'Qué hacer con {{point}}',
  whole: 'Toda la tarjeta',
  filter: 'Filtrar el panel por este valor',
  records: 'Ver los registros',
  recordsOf: 'Ver los registros de {{metric}}',
  zoom: 'Ver por {{period}}',
  down: 'Bajar a {{group}}',
  by: 'Desglosar por…',
  rest: 'Comparar con el resto por…',
  xray: 'Radiografía de este punto',
  explore: 'Abrir en la exploración',
  choose: 'Elegir un punto…',
  back: 'Volver',
  search: 'Buscar',
  none: 'No se encontró nada',
  path: 'Camino hasta aquí',
  start: 'Inicio',
  didRecords: 'registros',
  didBy: 'por {{group}}',
  didRest: 'comparado por {{group}}',
  thisPoint: 'Este punto',
  theRest: 'El resto',
  thisPart: 'Este punto (% de su total)',
  theRestPart: 'El resto (% de su total)',
  groupBy: '{{group}} por {{period}}',
  'period.hour': 'hora',
  'period.day': 'día',
  'period.week': 'semana',
  'period.month': 'mes',
  'period.quarter': 'trimestre',
  'period.year': 'año',
};

const pointTexts = { 'pt-BR': ptBR, en, es };

/** Each bundle calls this on its own instance, right after `init`. */
export function addPointTexts(i18n: I18n): void {
  for (const [language, texts] of Object.entries(pointTexts)) {
    // The names with a dot are flat, as in the texts of a table.
    i18n.addResourceBundle(language, 'points', texts);
  }
}
