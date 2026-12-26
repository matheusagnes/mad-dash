/**
 * Contextual help: a popover, never a tour.
 *
 * The bar for shipping a "?" is that it EXPLAINS something the UI cannot, so
 * the tests here check the copy actually exists in all three languages and
 * that the affordance is a real, named button rather than a decorative glyph.
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { HelpHint } from '../components/HelpHint';
import { CONCEPT_DOC, HELP_CONCEPTS, docPath } from '../concepts';

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function scrollIntoView() {};
Element.prototype.hasPointerCapture ??= function hasPointerCapture() {
  return false;
};

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('HelpHint', () => {
  it('is a named button, not a decorative glyph', () => {
    render(<HelpHint concept="draftVsPublished" />);
    const trigger = screen.getByRole('button');
    expect(trigger).toHaveAccessibleName(/Rascunho ou publicado/);
  });

  it('explains the concept on click and points at the doc page', async () => {
    const user = userEvent.setup();
    render(<HelpHint concept="fanoutCardinality" />);

    await user.click(screen.getByRole('button'));

    expect(await screen.findByText(/Cardinalidade e contagem inflada/)).toBeInTheDocument();
    expect(screen.getByText(/desduplicar por chave/)).toBeInTheDocument();
    // No VITE_DOCS_URL in tests: the path is shown instead of a dead link.
    expect(screen.getByText(docPath('fanoutCardinality'))).toBeInTheDocument();
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
  });

  it('carries a title and a real explanation for every concept, in every language', async () => {
    for (const locale of ['pt-BR', 'en', 'es', 'fr'] as const) {
      await i18n.changeLanguage(locale);
      for (const concept of HELP_CONCEPTS) {
        const title = `help:concepts.${concept}.title`;
        const body = `help:concepts.${concept}.body`;
        expect(i18n.t(title), `${title} missing in ${locale}`).not.toBe(title);
        expect(i18n.t(body), `${body} missing in ${locale}`).not.toBe(body);
        // A one-line "?" is noise. The body has to actually say something.
        expect(i18n.t(body).length, `${body} too short in ${locale}`).toBeGreaterThan(120);
      }
    }
    await i18n.changeLanguage('pt-BR');
  });

  it('documents every concept against a doc page that exists in the repo', () => {
    const pages = [
      'architecture.md',
      'browse-and-xray.md',
      'connectors.md',
      'embedding.md',
      'explore.md',
      'lineage.md',
      'mcp.md',
      'notifications.md',
      'self-hosting.md',
      'semantic-layer.md',
      'api-errors.md',
      'onboarding.md',
    ];
    for (const concept of HELP_CONCEPTS) {
      expect(pages, concept).toContain(CONCEPT_DOC[concept]);
    }
  });
});
