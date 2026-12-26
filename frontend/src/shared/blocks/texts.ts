import { formatNumber, getBlockLocale } from './format';
import type { GoalKind, GoalState, Notice, Tone } from './types';

// The words that the blocks themselves say. They cannot use the translations of the studio:
// the embed and the public page draw the same blocks.

const pt = {
  goal: 'Meta',
  reached: 'da meta',
  goalPeriod: (from: string, to: string) => `Período da meta: ${from} a ${to}`,
  goalProgress: (value: string, target: string, percent: string, kind: GoalKind) =>
    `${value} de ${target} · ${percent} ${{ reach: 'da meta', limit: 'do limite', minimum: 'do mínimo' }[kind]}`,
  goalExpected: (value: string) => `esperado até hoje: ${value}`,
  goalProjection: (value: string) => `neste ritmo: ${value} no fim`,
  goalStates: {
    not_started: 'Ainda não começou',
    reached: 'Meta atingida',
    on_pace: 'No ritmo',
    behind: 'Abaixo do ritmo',
    missed: 'Meta não atingida',
    within: 'Dentro do limite',
    at_risk: 'Vai passar do limite',
    exceeded: 'Passou do limite',
    above: 'No mínimo ou acima',
    below: 'Abaixo do mínimo',
  } as Record<GoalState, string>,
  trend: 'Tendência',
  trendOf: (name: string) => `Tendência de ${name}`,
  total: 'Total',
  noData: 'Sem dados',
  mapLoading: 'Carregando o mapa…',
  mapFailed: 'Não foi possível carregar o mapa.',
  retry: 'Tentar novamente',
  zoom: 'Aproximar o mapa',
  closer: 'Aproximar',
  farther: 'Afastar',
  wholeMap: 'Mapa inteiro',
  points: (n: number) => (n === 1 ? '1 ponto' : `${formatNumber(n)} pontos`),
  offMap: 'Ainda sem lugar no desenho:',
  largest: 'Maiores:',
  moreRows: (n: number | null) =>
    n === null
      ? 'Há mais linhas, que não couberam aqui'
      : n === 1
        ? 'Há mais 1 linha, que não coube aqui'
        : `Há mais ${formatNumber(n)} linhas, que não couberam aqui`,
  partial: 'Mostra só uma parte dos dados',
  tooWide: (n: number) =>
    `A tabela tem ${n} colunas e não cabe na página: exporte em Excel para ver todas`,
  others: 'Demais valores',
  openEnd: 'em andamento',
  from: 'de',
  to: 'até',
  rows: 'Linhas',
  high: 'Maior sem os extremos',
  q3: '75% ficam até',
  median: 'Metade fica até',
  q1: '25% ficam até',
  low: 'Menor sem os extremos',
  outlier: 'Valor extremo',
  tones: { pos: 'Bom', warn: 'Atenção', neg: 'Ruim', neutral: 'Neutro' } as Record<Tone, string>,
  notices: {
    not_together: (n: number) =>
      n === 1
        ? '1 análise não pôde ser desenhada neste gráfico'
        : `${n} análises não puderam ser desenhadas neste gráfico`,
    unknown_state: (n: number) =>
      n === 1
        ? '1 linha não é um estado do Brasil e ficou fora'
        : `${n} linhas não são estados do Brasil e ficaram fora`,
    repeated_state: (n: number) =>
      n === 1
        ? '1 linha repete um estado e ficou fora'
        : `${n} linhas repetem um estado e ficaram fora`,
    unknown_city: (n: number) =>
      n === 1
        ? '1 linha não é um município deste estado e ficou fora'
        : `${n} linhas não são municípios deste estado e ficaram fora`,
    repeated_city: (n: number) =>
      n === 1
        ? '1 linha repete um município e ficou fora'
        : `${n} linhas repetem um município e ficaram fora`,
    unknown_place: (n: number) =>
      n === 1
        ? '1 linha não é um lugar deste mapa e ficou fora'
        : `${n} linhas não são lugares deste mapa e ficaram fora`,
    repeated_place: (n: number) =>
      n === 1
        ? '1 linha repete um lugar e ficou fora'
        : `${n} linhas repetem um lugar e ficaram fora`,
    no_place: (n: number) =>
      n === 1
        ? '1 linha está sem localização e ficou fora'
        : `${n} linhas estão sem localização e ficaram fora`,
    outside_map: (n: number) =>
      n === 1 ? '1 ponto fica fora deste mapa' : `${n} pontos ficam fora deste mapa`,
    no_postal_codes: (n: number) =>
      n === 1
        ? '1 linha só tem CEP, e esta instalação não tem a tabela de CEPs'
        : `${n} linhas só têm CEP, e esta instalação não tem a tabela de CEPs`,
    many_points: (n: number) =>
      n === 1
        ? '1 ponto não coube: mostramos os maiores'
        : `${n} pontos não couberam: mostramos os maiores`,
    no_number: (n: number) =>
      n === 1
        ? '1 linha está sem número e ficou fora'
        : `${n} linhas estão sem número e ficaram fora`,
    not_positive: (n: number) =>
      n === 1
        ? '1 valor é negativo e não aparece neste gráfico'
        : `${n} valores são negativos e não aparecem neste gráfico`,
    no_dates: (n: number) =>
      n === 1
        ? '1 linha está sem datas válidas e ficou fora'
        : `${n} linhas estão sem datas válidas e ficaram fora`,
    loop: (n: number) =>
      n === 1
        ? '1 ligação volta ao começo e ficou fora'
        : `${n} ligações voltam ao começo e ficaram fora`,
    log_scale: () =>
      'A escala logarítmica não aceita zero nem negativos: o gráfico usa a escala comum',
    many_series: (n: number) =>
      n === 1
        ? '1 série menor ficou fora: o gráfico mostra as 50 maiores'
        : `${n} séries menores ficaram fora: o gráfico mostra as 50 maiores`,
    missing_cards: (n: number) =>
      n === 1
        ? 'O número de 1 outro cartão não pôde ser lido e não entrou na conta'
        : `Os números de ${n} outros cartões não puderam ser lidos e não entraram na conta`,
    currencies: () => 'Há mais de uma moeda na conta: moedas diferentes não se somam',
    no_goal: () =>
      'Uma meta deste cartão não vale para o que está na tela, ou não tem valor neste período',
    other_period: () =>
      'Metas e limites escritos para outro período não valem neste agrupamento e ficaram fora',
    cut_before: () =>
      'As etapas anteriores deixam só parte dos períodos: comparações sem o período anterior ficam vazias, e médias e acumulados começam no primeiro período que restou',
  } as Record<string, (n: number) => string>,
};

type Texts = typeof pt;

const en: Texts = {
  goal: 'Goal',
  reached: 'of the goal',
  goalPeriod: (from, to) => `Goal period: ${from} to ${to}`,
  goalProgress: (value, target, percent, kind) =>
    `${value} of ${target} · ${percent} of ${{ reach: 'goal', limit: 'limit', minimum: 'minimum' }[kind]}`,
  goalExpected: (value) => `expected by now: ${value}`,
  goalProjection: (value) => `at this pace: ${value} in the end`,
  goalStates: {
    not_started: 'Not started yet',
    reached: 'Goal reached',
    on_pace: 'On pace',
    behind: 'Behind the pace',
    missed: 'Goal missed',
    within: 'Within the limit',
    at_risk: 'About to pass the limit',
    exceeded: 'Over the limit',
    above: 'At or above the minimum',
    below: 'Below the minimum',
  },
  trend: 'Trend',
  trendOf: (name) => `Trend of ${name}`,
  total: 'Total',
  noData: 'No data',
  mapLoading: 'Loading the map…',
  mapFailed: 'The map could not be loaded.',
  retry: 'Try again',
  zoom: 'Zoom the map',
  closer: 'Zoom in',
  farther: 'Zoom out',
  wholeMap: 'Whole map',
  points: (n) => (n === 1 ? '1 point' : `${formatNumber(n)} points`),
  offMap: 'Not in the drawing yet:',
  largest: 'Largest:',
  moreRows: (n) =>
    n === null
      ? 'There are more rows, which did not fit here'
      : n === 1
        ? 'There is 1 more row, which did not fit here'
        : `There are ${formatNumber(n)} more rows, which did not fit here`,
  partial: 'It shows only a part of the data',
  tooWide: (n) =>
    `The table has ${n} columns and does not fit in the page: export it to Excel to see them all`,
  others: 'Other values',
  openEnd: 'in progress',
  from: 'from',
  to: 'to',
  rows: 'Rows',
  high: 'Highest without the extremes',
  q3: '75% are up to',
  median: 'Half are up to',
  q1: '25% are up to',
  low: 'Lowest without the extremes',
  outlier: 'Extreme value',
  tones: { pos: 'Good', warn: 'Attention', neg: 'Bad', neutral: 'Neutral' },
  notices: {
    not_together: (n) =>
      n === 1
        ? '1 analysis could not be drawn in this chart'
        : `${n} analyses could not be drawn in this chart`,
    unknown_state: (n) =>
      n === 1
        ? '1 row is not a state of Brazil and was left out'
        : `${n} rows are not states of Brazil and were left out`,
    repeated_state: (n) =>
      n === 1
        ? '1 row repeats a state and was left out'
        : `${n} rows repeat a state and were left out`,
    unknown_city: (n) =>
      n === 1
        ? '1 row is not a municipality of this state and was left out'
        : `${n} rows are not municipalities of this state and were left out`,
    repeated_city: (n) =>
      n === 1
        ? '1 row repeats a municipality and was left out'
        : `${n} rows repeat a municipality and were left out`,
    unknown_place: (n) =>
      n === 1
        ? '1 row is not a place of this map and was left out'
        : `${n} rows are not places of this map and were left out`,
    repeated_place: (n) =>
      n === 1
        ? '1 row repeats a place and was left out'
        : `${n} rows repeat a place and were left out`,
    no_place: (n) =>
      n === 1
        ? '1 row has no location and was left out'
        : `${n} rows have no location and were left out`,
    outside_map: (n) =>
      n === 1 ? '1 point is outside of this map' : `${n} points are outside of this map`,
    no_postal_codes: (n) =>
      n === 1
        ? '1 row has only a postal code, and this installation has no table of them'
        : `${n} rows have only a postal code, and this installation has no table of them`,
    many_points: (n) =>
      n === 1
        ? '1 point did not fit: these are the largest'
        : `${n} points did not fit: these are the largest`,
    no_number: (n) =>
      n === 1
        ? '1 row has no number and was left out'
        : `${n} rows have no number and were left out`,
    not_positive: (n) =>
      n === 1
        ? '1 value is negative and is not in this chart'
        : `${n} values are negative and are not in this chart`,
    no_dates: (n) =>
      n === 1
        ? '1 row has no valid dates and was left out'
        : `${n} rows have no valid dates and were left out`,
    loop: (n) =>
      n === 1
        ? '1 link goes back to the start and was left out'
        : `${n} links go back to the start and were left out`,
    log_scale: () =>
      'A logarithmic scale takes no zero nor negatives: the chart uses the common scale',
    many_series: (n) =>
      n === 1
        ? '1 smaller series was left out: the chart shows the 50 largest'
        : `${n} smaller series were left out: the chart shows the 50 largest`,
    missing_cards: (n) =>
      n === 1
        ? 'The number of 1 other card could not be read, and is not in the calculation'
        : `The numbers of ${n} other cards could not be read, and are not in the calculation`,
    currencies: () => 'There is more than one currency in the calculation: they are not added up',
    no_goal: () =>
      'A goal of this card is not about what is on the screen, or has no value for this period',
    other_period: () =>
      'Goals and limits written for another period do not fit this one and are out',
    cut_before: () =>
      'The earlier steps leave only some of the periods: comparisons without the period before are empty, and averages and accumulated values start at the first period left',
  },
};

const es: Texts = {
  goal: 'Meta',
  reached: 'de la meta',
  goalPeriod: (from, to) => `Período de la meta: ${from} a ${to}`,
  goalProgress: (value, target, percent, kind) =>
    `${value} de ${target} · ${percent} ${{ reach: 'de la meta', limit: 'del límite', minimum: 'del mínimo' }[kind]}`,
  goalExpected: (value) => `esperado hasta hoy: ${value}`,
  goalProjection: (value) => `a este ritmo: ${value} al final`,
  goalStates: {
    not_started: 'Aún no empezó',
    reached: 'Meta alcanzada',
    on_pace: 'Al ritmo',
    behind: 'Por debajo del ritmo',
    missed: 'Meta no alcanzada',
    within: 'Dentro del límite',
    at_risk: 'Va a pasar el límite',
    exceeded: 'Pasó el límite',
    above: 'En el mínimo o por encima',
    below: 'Por debajo del mínimo',
  },
  trend: 'Tendencia',
  trendOf: (name) => `Tendencia de ${name}`,
  total: 'Total',
  noData: 'Sin datos',
  mapLoading: 'Cargando el mapa…',
  mapFailed: 'No se pudo cargar el mapa.',
  retry: 'Reintentar',
  zoom: 'Acercar el mapa',
  closer: 'Acercar',
  farther: 'Alejar',
  wholeMap: 'Mapa completo',
  points: (n) => (n === 1 ? '1 punto' : `${formatNumber(n)} puntos`),
  offMap: 'Aún sin lugar en el dibujo:',
  largest: 'Mayores:',
  moreRows: (n) =>
    n === null
      ? 'Hay más filas, que no cupieron aquí'
      : n === 1
        ? 'Hay 1 fila más, que no cupo aquí'
        : `Hay ${formatNumber(n)} filas más, que no cupieron aquí`,
  partial: 'Muestra solo una parte de los datos',
  tooWide: (n) =>
    `La tabla tiene ${n} columnas y no cabe en la página: expórtela a Excel para verlas todas`,
  others: 'Otros valores',
  openEnd: 'en curso',
  from: 'de',
  to: 'hasta',
  rows: 'Filas',
  high: 'Mayor sin los extremos',
  q3: 'El 75% llega hasta',
  median: 'La mitad llega hasta',
  q1: 'El 25% llega hasta',
  low: 'Menor sin los extremos',
  outlier: 'Valor extremo',
  tones: { pos: 'Bueno', warn: 'Atención', neg: 'Malo', neutral: 'Neutro' },
  notices: {
    not_together: (n) =>
      n === 1
        ? '1 análisis no se pudo dibujar en este gráfico'
        : `${n} análisis no se pudieron dibujar en este gráfico`,
    unknown_state: (n) =>
      n === 1
        ? '1 fila no es un estado de Brasil y quedó fuera'
        : `${n} filas no son estados de Brasil y quedaron fuera`,
    repeated_state: (n) =>
      n === 1
        ? '1 fila repite un estado y quedó fuera'
        : `${n} filas repiten un estado y quedaron fuera`,
    unknown_city: (n) =>
      n === 1
        ? '1 fila no es un municipio de este estado y quedó fuera'
        : `${n} filas no son municipios de este estado y quedaron fuera`,
    repeated_city: (n) =>
      n === 1
        ? '1 fila repite un municipio y quedó fuera'
        : `${n} filas repiten un municipio y quedaron fuera`,
    unknown_place: (n) =>
      n === 1
        ? '1 fila no es un lugar de este mapa y quedó fuera'
        : `${n} filas no son lugares de este mapa y quedaron fuera`,
    repeated_place: (n) =>
      n === 1
        ? '1 fila repite un lugar y quedó fuera'
        : `${n} filas repiten un lugar y quedaron fuera`,
    no_place: (n) =>
      n === 1
        ? '1 fila no tiene ubicación y quedó fuera'
        : `${n} filas no tienen ubicación y quedaron fuera`,
    outside_map: (n) =>
      n === 1 ? '1 punto está fuera de este mapa' : `${n} puntos están fuera de este mapa`,
    no_postal_codes: (n) =>
      n === 1
        ? '1 fila solo tiene código postal, y esta instalación no tiene la tabla'
        : `${n} filas solo tienen código postal, y esta instalación no tiene la tabla`,
    many_points: (n) =>
      n === 1
        ? '1 punto no cupo: mostramos los mayores'
        : `${n} puntos no cupieron: mostramos los mayores`,
    no_number: (n) =>
      n === 1
        ? '1 fila no tiene número y quedó fuera'
        : `${n} filas no tienen número y quedaron fuera`,
    not_positive: (n) =>
      n === 1
        ? '1 valor es negativo y no aparece en este gráfico'
        : `${n} valores son negativos y no aparecen en este gráfico`,
    no_dates: (n) =>
      n === 1
        ? '1 fila no tiene fechas válidas y quedó fuera'
        : `${n} filas no tienen fechas válidas y quedaron fuera`,
    loop: (n) =>
      n === 1
        ? '1 enlace vuelve al inicio y quedó fuera'
        : `${n} enlaces vuelven al inicio y quedaron fuera`,
    log_scale: () =>
      'La escala logarítmica no acepta cero ni negativos: el gráfico usa la escala común',
    many_series: (n) =>
      n === 1
        ? '1 serie menor quedó fuera: el gráfico muestra las 50 mayores'
        : `${n} series menores quedaron fuera: el gráfico muestra las 50 mayores`,
    missing_cards: (n) =>
      n === 1
        ? 'El número de 1 otra tarjeta no se pudo leer y no entró en la cuenta'
        : `Los números de ${n} otras tarjetas no se pudieron leer y no entraron en la cuenta`,
    currencies: () => 'Hay más de una moneda en la cuenta: monedas distintas no se suman',
    no_goal: () =>
      'Una meta de esta tarjeta no vale para lo que está en pantalla, o no tiene valor en este período',
    other_period: () =>
      'Las metas y los límites escritos para otro período no valen en esta agrupación y quedaron fuera',
    cut_before: () =>
      'Las etapas anteriores dejan solo parte de los períodos: las comparaciones sin el período anterior quedan vacías, y los promedios y acumulados empiezan en el primer período que quedó',
  },
};

const fr: Texts = {
  goal: 'Objectif',
  reached: 'de l’objectif',
  goalPeriod: (from, to) => `Période de l’objectif\u00a0: du ${from} au ${to}`,
  goalProgress: (value, target, percent, kind) =>
    `${value} sur ${target} · ${percent} ${{ reach: "de l'objectif", limit: 'de la limite', minimum: 'du minimum' }[kind]}`,
  goalExpected: (value) => `attendu à ce jour\u00a0: ${value}`,
  goalProjection: (value) => `à ce rythme\u00a0: ${value} à la fin`,
  goalStates: {
    not_started: 'Pas encore commencé',
    reached: 'Objectif atteint',
    on_pace: 'Dans le rythme',
    behind: 'En retard sur le rythme',
    missed: 'Objectif manqué',
    within: 'Sous la limite',
    at_risk: 'Va dépasser la limite',
    exceeded: 'Limite dépassée',
    above: 'Au minimum ou au-dessus',
    below: 'Sous le minimum',
  },
  trend: 'Tendance',
  trendOf: (name) => `Tendance de ${name}`,
  total: 'Total',
  noData: 'Aucune donnée',
  mapLoading: 'Chargement de la carte…',
  mapFailed: 'Impossible de charger la carte.',
  retry: 'Réessayer',
  offMap: 'Pas encore placés sur le dessin :',
  largest: 'Les plus grands :',
  zoom: 'Zoomer sur la carte',
  closer: 'Zoomer',
  farther: 'Dézoomer',
  wholeMap: 'Carte entière',
  points: (n) => (n === 1 ? '1 point' : `${formatNumber(n)} points`),
  moreRows: (n) =>
    n === null
      ? 'Il y a d’autres lignes, qui ne tiennent pas ici'
      : n === 1
        ? 'Il y a 1 ligne de plus, qui ne tient pas ici'
        : `Il y a ${formatNumber(n)} lignes de plus, qui ne tiennent pas ici`,
  partial: 'N’affiche qu’une partie des données',
  tooWide: (n) =>
    `Le tableau a ${n} colonnes et ne tient pas dans la page\u00a0: exportez-le vers Excel pour tout voir`,
  others: 'Autres valeurs',
  openEnd: 'en cours',
  from: 'de',
  to: 'à',
  rows: 'Lignes',
  high: 'Maximum hors extrêmes',
  q3: '75 % vont jusqu’à',
  median: 'La moitié va jusqu’à',
  q1: '25 % vont jusqu’à',
  low: 'Minimum hors extrêmes',
  outlier: 'Valeur extrême',
  tones: { pos: 'Bon', warn: 'Attention', neg: 'Mauvais', neutral: 'Neutre' },
  notices: {
    not_together: (n) =>
      n === 1
        ? '1 analyse n’a pas pu être dessinée dans ce graphique'
        : `${n} analyses n’ont pas pu être dessinées dans ce graphique`,
    unknown_state: (n) =>
      n === 1
        ? '1 ligne n’est pas un État du Brésil et a été écartée'
        : `${n} lignes ne sont pas des États du Brésil et ont été écartées`,
    repeated_state: (n) =>
      n === 1
        ? '1 ligne répète un État et a été écartée'
        : `${n} lignes répètent un État et ont été écartées`,
    unknown_city: (n) =>
      n === 1
        ? '1 ligne n’est pas une commune de cet État et a été écartée'
        : `${n} lignes ne sont pas des communes de cet État et ont été écartées`,
    repeated_city: (n) =>
      n === 1
        ? '1 ligne répète une commune et a été écartée'
        : `${n} lignes répètent une commune et ont été écartées`,
    unknown_place: (n) =>
      n === 1
        ? '1 ligne n’est pas un lieu de cette carte et a été écartée'
        : `${n} lignes ne sont pas des lieux de cette carte et ont été écartées`,
    repeated_place: (n) =>
      n === 1
        ? '1 ligne répète un lieu et a été écartée'
        : `${n} lignes répètent un lieu et ont été écartées`,
    no_place: (n) =>
      n === 1
        ? '1 ligne n’a pas de position et a été écartée'
        : `${n} lignes n’ont pas de position et ont été écartées`,
    outside_map: (n) =>
      n === 1 ? '1 point est hors de cette carte' : `${n} points sont hors de cette carte`,
    no_postal_codes: (n) =>
      n === 1
        ? '1 ligne n’a qu’un code postal, et cette installation n’en a pas la table'
        : `${n} lignes n’ont qu’un code postal, et cette installation n’en a pas la table`,
    many_points: (n) =>
      n === 1
        ? '1 point ne tenait pas\u00a0: voici les plus grands'
        : `${n} points ne tenaient pas\u00a0: voici les plus grands`,
    no_number: (n) =>
      n === 1
        ? '1 ligne n’a pas de nombre et a été écartée'
        : `${n} lignes n’ont pas de nombre et ont été écartées`,
    not_positive: (n) =>
      n === 1
        ? '1 valeur est négative et n’apparaît pas dans ce graphique'
        : `${n} valeurs sont négatives et n’apparaissent pas dans ce graphique`,
    no_dates: (n) =>
      n === 1
        ? '1 ligne n’a pas de dates valides et a été écartée'
        : `${n} lignes n’ont pas de dates valides et ont été écartées`,
    loop: (n) =>
      n === 1
        ? '1 lien revient au début et a été écarté'
        : `${n} liens reviennent au début et ont été écartés`,
    log_scale: () =>
      'Une échelle logarithmique n’accepte ni zéro ni négatifs : le graphique utilise l’échelle normale',
    many_series: (n) =>
      n === 1
        ? '1 série plus petite a été écartée : le graphique montre les 50 plus grandes'
        : `${n} séries plus petites ont été écartées\u00a0: le graphique montre les 50 plus grandes`,
    no_goal: () =>
      'Un objectif de cette carte ne concerne pas ce qui est à l’écran, ou n’a pas de valeur pour cette période',
    other_period: () =>
      'Les objectifs et limites écrits pour une autre période ne valent pas pour ce regroupement et ont été écartés',
    missing_cards: (n) =>
      n === 1
        ? 'Le nombre d’une autre carte n’a pas pu être lu et n’entre pas dans le calcul'
        : `Les nombres de ${n} autres cartes n’ont pas pu être lus et n’entrent pas dans le calcul`,
    currencies: () =>
      'Il y a plusieurs devises dans le calcul\u00a0: des devises différentes ne s’additionnent pas',
    cut_before: () =>
      'Les étapes précédentes ne laissent qu’une partie des périodes : les comparaisons sans la période précédente sont vides, et les moyennes et cumuls commencent à la première période restante',
  },
};

export function blockTexts(): Texts {
  const locale = getBlockLocale();
  return locale.startsWith('en')
    ? en
    : locale.startsWith('es')
      ? es
      : locale.startsWith('fr')
        ? fr
        : pt;
}

export function noticeText(notice: Notice): string | null {
  const write = blockTexts().notices[notice.reason];
  if (!write) return null;
  const examples = notice.examples?.length ? `: ${notice.examples.join(', ')}` : '';
  const more = notice.examples && (notice.count ?? 0) > notice.examples.length ? '…' : '';
  return `${write(notice.count ?? 1)}${examples}${examples && more}`;
}
