/** The words around the events, for the iframe and the public page. See period/texts.ts. */
import type { i18n as I18n } from 'i18next';

const ptBR = {
  empty: 'Nada aconteceu nesta linha do tempo ainda.',
  more: 'Há eventos mais antigos, que não aparecem aqui.',
};

const en: typeof ptBR = {
  empty: 'Nothing has happened in this timeline yet.',
  more: 'There are older events, which are not shown here.',
};

const es: typeof ptBR = {
  empty: 'Todavía no pasó nada en esta línea de tiempo.',
  more: 'Hay eventos más antiguos, que no aparecen aquí.',
};

const fr: typeof ptBR = {
  empty: 'Il ne s’est encore rien passé sur cette chronologie.',
  more: 'Il y a des événements plus anciens, qui ne sont pas affichés ici.',
};

export function addTimelineTexts(i18n: I18n): void {
  for (const [language, texts] of Object.entries({ 'pt-BR': ptBR, en, es, fr })) {
    i18n.addResourceBundle(language, 'timeline', texts);
  }
}
