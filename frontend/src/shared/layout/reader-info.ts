import type { Block, BlockFormat } from '../blocks/types';

const en = {
  title: 'About this analysis',
  definition: 'Definition',
  source: 'Source described by the author',
  units: 'Displayed units and formats',
  missingDefinition: 'The author has not provided a definition yet.',
  missingSource: 'The author has not described the source yet.',
  unspecified: 'Unit not specified',
  number: 'Number',
  duration: 'Duration',
  date: 'Date',
  percent: 'Percentage',
  currency: 'Currency',
  value: 'Value',
  editTitle: 'Explain this analysis',
  editHint:
    'These texts are visible to readers, including embedded dashboards and public links. Describe the calculation, relevant exclusions and the source they should know.',
  definitionHint: 'Example: Sum of paid orders, excluding cancellations and freight.',
  sourceHint: 'Example: ERP sales, updated every night.',
  unitsHint:
    'Formats describe presentation; they do not convert currencies or validate the calculation.',
};
type Text = typeof en;
const pt: Text = {
  title: 'Sobre esta análise',
  definition: 'Definição',
  source: 'Origem descrita pelo autor',
  units: 'Unidades e formatos exibidos',
  missingDefinition: 'O autor ainda não informou a definição.',
  missingSource: 'O autor ainda não descreveu a origem.',
  unspecified: 'Unidade não informada',
  number: 'Número',
  duration: 'Duração',
  date: 'Data',
  percent: 'Percentual',
  currency: 'Moeda',
  value: 'Valor',
  editTitle: 'Explique esta análise',
  editHint:
    'Estes textos ficam visíveis aos leitores, inclusive em dashboards incorporados e links públicos. Descreva o cálculo, as exclusões relevantes e a origem que eles devem conhecer.',
  definitionHint: 'Exemplo: Soma dos pedidos pagos, sem cancelamentos e frete.',
  sourceHint: 'Exemplo: Vendas do ERP, atualizadas todas as noites.',
  unitsHint: 'Os formatos descrevem a apresentação; não convertem moedas nem validam o cálculo.',
};
const es: Text = {
  title: 'Sobre este análisis',
  definition: 'Definición',
  source: 'Origen descrito por el autor',
  units: 'Unidades y formatos mostrados',
  missingDefinition: 'El autor aún no ha indicado la definición.',
  missingSource: 'El autor aún no ha descrito el origen.',
  unspecified: 'Unidad no indicada',
  number: 'Número',
  duration: 'Duración',
  date: 'Fecha',
  percent: 'Porcentaje',
  currency: 'Moneda',
  value: 'Valor',
  editTitle: 'Explica este análisis',
  editHint:
    'Estos textos son visibles para los lectores, incluidos los dashboards integrados y los enlaces públicos. Describe el cálculo, las exclusiones relevantes y el origen que deben conocer.',
  definitionHint: 'Ejemplo: Suma de pedidos pagados, sin cancelaciones ni envío.',
  sourceHint: 'Ejemplo: Ventas del ERP, actualizadas cada noche.',
  unitsHint: 'Los formatos describen la presentación; no convierten monedas ni validan el cálculo.',
};
const fr: Text = {
  title: 'À propos de cette analyse',
  definition: 'Définition',
  source: 'Source décrite par l’auteur',
  units: 'Unités et formats affichés',
  missingDefinition: 'L’auteur n’a pas encore donné de définition.',
  missingSource: 'L’auteur n’a pas encore décrit la source.',
  unspecified: 'Unité non précisée',
  number: 'Nombre',
  duration: 'Durée',
  date: 'Date',
  percent: 'Pourcentage',
  currency: 'Devise',
  value: 'Valeur',
  editTitle: 'Expliquez cette analyse',
  editHint:
    'Ces textes sont visibles par les lecteurs, y compris dans les tableaux de bord intégrés et les liens publics. Décrivez le calcul, les exclusions importantes et la source qu’ils doivent connaître.',
  definitionHint: 'Exemple : somme des commandes payées, hors annulations et frais de port.',
  sourceHint: 'Exemple : ventes de l’ERP, mises à jour chaque nuit.',
  unitsHint:
    'Les formats décrivent la présentation ; ils ne convertissent pas les devises et ne valident pas le calcul.',
};
export function readerInfoText(locale: string): Text {
  return locale.toLowerCase().startsWith('pt')
    ? pt
    : locale.toLowerCase().startsWith('es')
      ? es
      : locale.toLowerCase().startsWith('fr')
        ? fr
        : en;
}

export function readerNotes(value: unknown): { definition?: string; source?: string } {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
  const record = value as Record<string, unknown>;
  return {
    definition:
      typeof record.definition === 'string' ? record.definition.trim().slice(0, 2000) : undefined,
    source: typeof record.source === 'string' ? record.source.trim().slice(0, 300) : undefined,
  };
}

/** Uses the rendered formats, never guesses business units from field names. */
export function readerUnits(block: Block, locale: string): Array<{ label: string; unit: string }> {
  const text = readerInfoText(locale);
  const unit = 'unit' in block && typeof block.unit === 'string' ? block.unit : undefined;
  const describe = (format?: BlockFormat) => {
    const kind = format?.kind;
    const formatted =
      kind === 'currency'
        ? `${text.currency}${format?.currency ? ` (${format.currency})` : ''}`
        : kind === 'percent'
          ? text.percent
          : kind === 'number' || kind === 'duration' || kind === 'date'
            ? text[kind]
            : undefined;
    return [unit, formatted].filter(Boolean).join(' · ') || text.unspecified;
  };
  let entries: Array<{ label: string; format?: BlockFormat }>;
  switch (block.type) {
    case 'kpis':
      entries = block.items;
      break;
    case 'line':
    case 'area':
    case 'bars':
    case 'radar':
      entries = block.series.map((s) => ({ label: s.name, format: s.format }));
      break;
    case 'combo':
      entries = [...block.bars, ...block.lines].map((s) => ({ label: s.name, format: s.format }));
      break;
    case 'table':
      entries = block.columns.map((c) => ({ label: c.label ?? c.key, format: c.format }));
      break;
    case 'pivot':
      entries = block.measures.map((m) => ({ label: m.label, format: m.format }));
      break;
    case 'stages':
      entries = block.steps.map((s) => ({ label: s.label, format: s.format ?? block.format }));
      break;
    default:
      entries = [{ label: text.value, format: 'format' in block ? block.format : undefined }];
  }
  return entries.map((entry) => ({ label: entry.label, unit: describe(entry.format) }));
}
