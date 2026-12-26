import { describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import {
  NAMED_TOOLS,
  hasNamedLabel,
  normalizeToolName,
  resourceOf,
  toolLabelKey,
  verbOf,
} from '../tool-labels';

describe('tool label mapping', () => {
  it('classifies verbs from the tool name prefix', () => {
    expect(verbOf('create_widget')).toBe('create');
    expect(verbOf('update_dashboard')).toBe('update');
    expect(verbOf('delete_dataset')).toBe('delete');
    expect(verbOf('list_data_sources')).toBe('read');
    expect(verbOf('probe_dataset_sql')).toBe('read');
    // Unknown verbs read as a lookup rather than a destructive action.
    expect(verbOf('frobnicate_thing')).toBe('read');
  });

  it('picks the most specific resource', () => {
    expect(resourceOf('create_widget')).toBe('widget');
    expect(resourceOf('add_widget_to_dashboard')).toBe('widget');
    expect(resourceOf('update_dashboard')).toBe('dashboard');
    expect(resourceOf('create_data_source')).toBe('datasource');
    expect(resourceOf('search_docs')).toBe('generic');
  });

  it('builds keys that exist in every locale', async () => {
    const names = [
      'create_widget',
      'update_dashboard',
      'rename_data_source',
      'list_datasets',
      'frobnicate_thing',
    ];
    for (const locale of ['pt-BR', 'en', 'es', 'fr'] as const) {
      await i18n.changeLanguage(locale);
      for (const name of names) {
        for (const status of ['running', 'done', 'error', 'denied'] as const) {
          const key = toolLabelKey(name, status);
          expect(i18n.exists(key), `${locale} missing ${key}`).toBe(true);
        }
      }
    }
    await i18n.changeLanguage('pt-BR');
  });

  it('renders the expected pt-BR copy for the flagship tools', async () => {
    await i18n.changeLanguage('pt-BR');
    expect(i18n.t(toolLabelKey('create_widget', 'running'))).toBe('Criando análise…');
    expect(i18n.t(toolLabelKey('create_widget', 'done'))).toBe('Análise criada');
    expect(i18n.t(toolLabelKey('delete_widget', 'denied'))).toBe('Recusado');
    expect(i18n.t(toolLabelKey('create_data_source', 'done'))).toBe('Conexão criada');
  });
});

describe('per-tool labels', () => {
  it('routes a known tool to its own copy and an unknown one to the grid', () => {
    expect(toolLabelKey('probe_dataset_sql', 'running')).toBe(
      'assistant:tools.byName.probe_dataset_sql.running',
    );
    expect(hasNamedLabel('probe_dataset_sql')).toBe(true);
    expect(hasNamedLabel('frobnicate_thing')).toBe(false);
    expect(toolLabelKey('frobnicate_thing', 'running')).toBe('assistant:tools.read_generic.running');
  });

  it('normalizes camelCase and kebab-case spellings onto the wire name', () => {
    expect(normalizeToolName('previewWidget')).toBe('preview_widget');
    expect(normalizeToolName('preview-widget')).toBe('preview_widget');
    expect(toolLabelKey('previewWidget', 'done')).toBe('assistant:tools.byName.preview_widget.done');
  });

  it('gives every shipped tool copy in every locale', async () => {
    for (const locale of ['pt-BR', 'en', 'es', 'fr'] as const) {
      await i18n.changeLanguage(locale);
      for (const name of NAMED_TOOLS) {
        for (const status of ['running', 'done'] as const) {
          const key = toolLabelKey(name, status);
          expect(i18n.exists(key), `${locale} missing ${key}`).toBe(true);
          expect(i18n.t(key)).not.toBe(key);
        }
      }
    }
    await i18n.changeLanguage('pt-BR');
  });

  it('gives every shipped tool a DISTINCT running and done sentence', async () => {
    // The bug this suite exists for: two different tools in one turn drew two
    // chips reading "Conexões consultadas".
    for (const locale of ['pt-BR', 'en', 'es', 'fr'] as const) {
      await i18n.changeLanguage(locale);
      for (const status of ['running', 'done'] as const) {
        const labels = [...NAMED_TOOLS].map((name) => i18n.t(toolLabelKey(name, status)));
        expect(new Set(labels).size, `${locale}/${status} has duplicate labels`).toBe(labels.length);
      }
    }
    await i18n.changeLanguage('pt-BR');
  });

  it('separates the two connector reads that used to collide', async () => {
    await i18n.changeLanguage('pt-BR');
    expect(i18n.t(toolLabelKey('list_data_sources', 'done'))).toBe('Conexões listadas');
    expect(i18n.t(toolLabelKey('get_data_source_schema', 'done'))).toBe('Esquema lido');
    expect(i18n.t(toolLabelKey('probe_dataset_sql', 'done'))).toBe('SQL validado');
    expect(i18n.t(toolLabelKey('preview_widget', 'done'))).toBe('Prévia gerada');
  });
});
