/**
 * Human labels for tool activity chips.
 *
 * Two layers, and the order matters:
 *
 * 1. **Per-tool copy** — `assistant:tools.byName.<tool_name>.<running|done>`.
 *    The backend tool belt is a known, closed list (the `tools` package),
 *    and reducing it to a (verb, resource) grid collapsed distinct actions
 *    onto the same sentence: `list_data_sources` and `get_data_source_schema`
 *    both came out as "Conexões consultadas", so a turn that did two very
 *    different things showed two identical chips. Every shipped tool now has
 *    its own running/done pair.
 *
 * 2. **The (verb, resource) grid** — `assistant:tools.<verb>_<resource>.…`,
 *    used for anything NOT in the list. A tool added to the backend before the
 *    frontend knows about it still renders "Criando widget…" instead of a raw
 *    identifier, which is the whole reason the grid stays.
 *
 * Error and denial are per-STATUS, not per-tool: the chip already carries the
 * tool name in its title, and "Falhou" reads better than 24 variations of it.
 */
import { resourcesOf } from './invalidation';

export type ToolVerb = 'create' | 'update' | 'delete' | 'read';
export type ToolResource = 'datasource' | 'dataset' | 'widget' | 'dashboard' | 'generic';
export type ToolLabelStatus = 'running' | 'done' | 'error' | 'denied';

const VERB_PREFIXES: [ToolVerb, string[]][] = [
  ['create', ['create', 'add', 'new', 'attach', 'duplicate']],
  ['delete', ['delete', 'remove', 'destroy', 'detach']],
  [
    'update',
    ['update', 'set', 'rename', 'move', 'publish', 'rollback', 'save', 'edit', 'share', 'revoke'],
  ],
  ['read', ['list', 'get', 'preview', 'probe', 'test', 'search', 'describe', 'inspect']],
];

/**
 * Tools with dedicated copy. Kept as a Set of WIRE names (the snake_case
 * class basenames the agent serializes) rather than a name→key map: the i18n
 * key is mechanical, so the only thing worth storing is "do we have copy".
 * Adding a tool here means adding `tools.byName.<name>.{running,done}` to
 * EVERY locale bundle — `tool-labels.test.ts` fails otherwise.
 */
export const NAMED_TOOLS: ReadonlySet<string> = new Set([
  // Data sources
  'list_data_sources',
  'get_data_source_schema',
  'create_data_source',
  'rename_data_source',
  'test_data_source',
  'run_sql',
  // The lake
  'list_lake_tables',
  'get_lake_table',
  'inspect_lake_source',
  'query_lake',
  'propose_lake_plan',
  'get_lake_plan',
  'cancel_lake_plan',
  'run_lake_table',
  'cancel_lake_run',
  'list_transforms',
  'get_transform',
  'inspect_transform',
  'propose_transform',
  'get_transform_plan',
  'cancel_transform_plan',
  'run_transform',
  // Datasets (semantic models)
  'list_datasets',
  'get_dataset',
  'create_dataset',
  'update_dataset',
  'list_metrics',
  'search_records',
  'probe_dataset_sql',
  'delete_dataset',
  'get_dataset_usage',
  'get_glossary',
  'list_goals',
  'get_goal',
  'get_goal_progress',
  'create_goal',
  'update_goal',
  'set_goal_values',
  'delete_goal',
  // Ads
  'check_ad_account',
  'list_ads',
  'list_ad_creatives',
  'propose_ad_change',
  'propose_ad_boost',
  'list_ad_changes',
  // Social networks
  'list_post_profiles',
  'list_post_choices',
  'list_post_snippets',
  'list_posts',
  'get_post',
  'create_post',
  'update_post',
  'comment_on_post',
  'delete_post',
  // Other systems
  'list_webhooks',
  'create_webhook',
  'update_webhook',
  'test_webhook',
  'delete_webhook',
  // Widgets
  'list_widgets',
  'get_widget',
  'create_widget',
  'update_widget',
  'preview_widget',
  'render_widget',
  'list_figures',
  'delete_widget',
  // Dashboards
  'list_customers',
  'compare_customers',
  'list_dashboards',
  'get_dashboard',
  'create_dashboard',
  'duplicate_dashboard',
  'update_dashboard',
  'delete_dashboard',
  'publish_dashboard',
  'list_dashboard_versions',
  'list_comments',
  'add_comment',
  'list_templates',
  'get_template',
  'apply_template',
  'rollback_dashboard',
  'share_dashboard',
  'revoke_public_link',
  'share_timeline',
  'revoke_timeline_link',
  'create_timeline_embed_token',
  'create_embed_token',
  // Models and widgets
  'list_versions',
  'restore_version',
  // The content as files
  'read_content_files',
  'plan_content_files',
  'apply_content_files',
  'propose_content_changes',
  // Everything
  'search',
  'whoami',
]);

/** Wire names are snake_case; tolerate camelCase/kebab-case spellings too. */
export function normalizeToolName(toolName: string): string {
  return toolName
    .trim()
    .replace(/[-\s]+/g, '_')
    .replace(/([a-z0-9])([A-Z])/g, '$1_$2')
    .toLowerCase();
}

export function verbOf(toolName: string): ToolVerb {
  const flat = toolName.toLowerCase().replace(/[^a-z]/g, '');
  for (const [verb, prefixes] of VERB_PREFIXES) {
    if (prefixes.some((prefix) => flat.startsWith(prefix))) return verb;
  }
  return 'read';
}

export function resourceOf(toolName: string): ToolResource {
  const resources = resourcesOf(toolName);
  // Most specific first: `add_widget_to_dashboard` is a widget action.
  for (const candidate of ['widget', 'dashboard', 'dataset', 'datasource'] as const) {
    if (resources.includes(candidate)) return candidate;
  }
  return 'generic';
}

/** True when this tool has its own copy rather than the (verb, resource) one. */
export function hasNamedLabel(toolName: string): boolean {
  return NAMED_TOOLS.has(normalizeToolName(toolName));
}

/** Fully-qualified i18n key for a chip in the given state. */
export function toolLabelKey(toolName: string, status: ToolLabelStatus): string {
  if (status === 'error') return 'assistant:tools.status.error';
  if (status === 'denied') return 'assistant:tools.status.denied';

  const name = normalizeToolName(toolName);
  if (NAMED_TOOLS.has(name)) return `assistant:tools.byName.${name}.${status}`;

  return `assistant:tools.${verbOf(toolName)}_${resourceOf(toolName)}.${status}`;
}
