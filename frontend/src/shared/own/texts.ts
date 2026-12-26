import type { i18n as I18n } from 'i18next';

const ptBR = {
  card: 'Cartão com desenho próprio',
  stopped: 'Este cartão parou de responder.',
  again: 'Tentar de novo',
  waiting: 'Este cartão ainda não está disponível.',
};
const en: typeof ptBR = {
  card: 'Card with its own drawing',
  stopped: 'This card stopped answering.',
  again: 'Try again',
  waiting: 'This card is not available yet.',
};
const es: typeof ptBR = {
  card: 'Tarjeta con dibujo propio',
  stopped: 'Esta tarjeta dejó de responder.',
  again: 'Intentar de nuevo',
  waiting: 'Esta tarjeta todavía no está disponible.',
};
const fr: typeof ptBR = {
  card: 'Carte avec son propre dessin',
  stopped: 'Cette carte ne répond plus.',
  again: 'Réessayer',
  waiting: 'Cette carte n’est pas encore disponible.',
};

export function addOwnTexts(i18n: I18n): void {
  for (const [language, texts] of Object.entries({ 'pt-BR': ptBR, en, es, fr })) {
    i18n.addResourceBundle(language, 'own', texts);
  }
}
