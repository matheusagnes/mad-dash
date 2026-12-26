/** The words of PdfButton. Each bundle registers them in its own i18next. */
import type { i18n as I18n } from 'i18next';

const texts = {
  'pt-BR': {
    button: 'Exportar PDF',
    waiting: 'PDF na fila…',
    progress: 'Gerando PDF… {{done}} de {{total}} cartões',
    cancel: 'Cancelar',
    cancelled: 'Exportação cancelada.',
    failed: 'Não foi possível gerar o PDF. Tente de novo.',
    tooLarge: 'O dashboard é grande demais para um PDF. Use os filtros.',
    busy: 'Há muitos pedidos agora. Tente de novo em um minuto.',
    unavailable: 'Esta instalação não faz PDF.',
  },
  en: {
    button: 'Export PDF',
    waiting: 'PDF in the queue…',
    progress: 'Building PDF… {{done}} of {{total}} cards',
    cancel: 'Cancel',
    cancelled: 'Export cancelled.',
    failed: 'Could not build the PDF. Try again.',
    tooLarge: 'The dashboard is too large for a PDF. Use the filters.',
    busy: 'There are many requests now. Try again in a minute.',
    unavailable: 'This installation does not make PDF files.',
  },
  es: {
    button: 'Exportar PDF',
    waiting: 'PDF en la cola…',
    progress: 'Generando PDF… {{done}} de {{total}} tarjetas',
    cancel: 'Cancelar',
    cancelled: 'Exportación cancelada.',
    failed: 'No se pudo generar el PDF. Inténtelo de nuevo.',
    tooLarge: 'El dashboard es demasiado grande para un PDF. Use los filtros.',
    busy: 'Hay muchas solicitudes ahora. Inténtelo de nuevo en un minuto.',
    unavailable: 'Esta instalación no hace PDF.',
  },
  fr: {
    button: 'Exporter en PDF',
    waiting: 'PDF en file d’attente…',
    progress: 'Génération du PDF… {{done}} cartes sur {{total}}',
    cancel: 'Annuler',
    cancelled: 'Export annulé.',
    failed: 'Impossible de générer le PDF. Réessayez.',
    tooLarge: 'Le tableau de bord est trop grand pour un PDF. Utilisez les filtres.',
    busy: 'Il y a beaucoup de demandes en ce moment. Réessayez dans une minute.',
    unavailable: 'Cette installation ne génère pas de PDF.',
  },
};

export function addPdfTexts(i18n: I18n): void {
  for (const [language, words] of Object.entries(texts)) {
    i18n.addResourceBundle(language, 'pdf', words);
  }
}
