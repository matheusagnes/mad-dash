import type { i18n as I18n } from 'i18next';

const ptBR = {
  card: 'Cartão com desenho próprio',
  stopped: 'Este cartão parou de responder.',
  old: 'Este navegador é antigo demais para mostrar este cartão com segurança. Atualize-o e abra a página de novo.',
  again: 'Tentar de novo',
  waiting: 'Este cartão ainda não está disponível.',
};
const en: typeof ptBR = {
  card: 'Card with its own drawing',
  stopped: 'This card stopped answering.',
  old: 'This browser is too old to show this card safely. Update it and open the page again.',
  again: 'Try again',
  waiting: 'This card is not available yet.',
};
const es: typeof ptBR = {
  card: 'Tarjeta con dibujo propio',
  stopped: 'Esta tarjeta dejó de responder.',
  old: 'Este navegador es demasiado antiguo para mostrar esta tarjeta con seguridad. Actualícelo y abra la página de nuevo.',
  again: 'Intentar de nuevo',
  waiting: 'Esta tarjeta todavía no está disponible.',
};
const fr: typeof ptBR = {
  card: 'Carte avec son propre dessin',
  stopped: 'Cette carte ne répond plus.',
  old: 'Ce navigateur est trop ancien pour afficher cette carte en toute sécurité. Mettez-le à jour et rouvrez la page.',
  again: 'Réessayer',
  waiting: 'Cette carte n’est pas encore disponible.',
};

export function addOwnTexts(i18n: I18n): void {
  for (const [language, texts] of Object.entries({ 'pt-BR': ptBR, en, es, fr })) {
    i18n.addResourceBundle(language, 'own', texts);
  }
}
