/**
 * Monaco pane of the sql-mode model builder. Reuses the widgets feature's
 * pure autocomplete helpers (sql-complete) and mirrors SqlEditorPane's mount
 * wiring (lazy Monaco, schema completion provider, ⌘↵ command, disposal) —
 * a thin local pane instead of the component itself because the action here
 * is "Executar / Detectar campos" (probe → field scaffold, models i18n
 * namespace), not the widget run, and there is no run-dirty/insert-rail
 * concept. Run is ALWAYS explicit (button / ⌘↵ — never on keystrokes).
 *
 * Snippets and query history ARE shared with the widget pane (same components,
 * same `md.sqlHistory` store) — a fragment or a past statement is worth just
 * as much here. Only the WRITE side of the history is not shared: a probe
 * returns result columns, not rows, so there is no run to record.
 */
import type { Monaco } from '@monaco-editor/react';
import type { editor, IDisposable, Position } from 'monaco-editor';
import { Loader2, Play } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useUiStore } from '@/app/ui-store';
import type { DataSourceSchemaPayload } from '@/features/datasources/types';
import { SnippetsMenu } from '@/features/snippets/components/SnippetsMenu';
import { QueryHistoryPanel } from '@/features/query-history/components/QueryHistoryPanel';
import {
  buildCandidates,
  getSchemaSuggestions,
  type SqlSuggestionKind,
} from '@/features/widgets/components/sql/sql-complete';
import { SqlTools } from '@/features/widgets/components/sql/SqlTools';
import type { SnippetParam } from '@/features/snippets/types';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import SqlEditor from '@/shared/ui/sql-editor';

interface SqlModelEditorProps {
  value: string;
  onChange: (value: string) => void;
  onRun: () => void;
  running: boolean;
  canRun: boolean;
  error: unknown;
  schema: DataSourceSchemaPayload | null;
  dataSourceUlid: string | null;
  /** The parameters that came with a snippet. */
  onValues: (params: SnippetParam[]) => void;
}

function monacoKind(monaco: Monaco, kind: SqlSuggestionKind): number {
  const K = monaco.languages.CompletionItemKind;
  switch (kind) {
    case 'table':
      return K.Struct;
    case 'view':
      return K.Interface;
    case 'column':
      return K.Field;
    case 'keyword':
      return K.Keyword;
  }
}

export function SqlModelEditor({
  value,
  onChange,
  onRun,
  running,
  canRun,
  error,
  schema,
  dataSourceUlid,
  onValues,
}: SqlModelEditorProps) {
  const { t } = useTranslation('models');
  const { t: tErrors } = useTranslation('errors');
  const theme = useUiStore((s) => s.theme);
  const dark =
    theme === 'dark' ||
    (theme === 'system' &&
      typeof window !== 'undefined' &&
      window.matchMedia('(prefers-color-scheme: dark)').matches);

  // Refs read inside the provider/command so they always see current state.
  const candRef = useRef(buildCandidates(schema));
  const runRef = useRef(onRun);
  const disposablesRef = useRef<IDisposable[]>([]);
  // The live editor, for caret insertion and reading the selection.
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null);

  useEffect(() => {
    candRef.current = buildCandidates(schema);
  }, [schema]);
  useEffect(() => {
    runRef.current = onRun;
  }, [onRun]);
  useEffect(
    () => () => {
      disposablesRef.current.forEach((d) => d.dispose());
      disposablesRef.current = [];
    },
    [],
  );

  /** Pastes at the caret (replacing the selection, like typing would). */
  const insertAtCursor = (text: string) => {
    const ed = editorRef.current;
    if (ed === null) return;
    ed.trigger('snippets', 'type', { text });
    ed.focus();
  };

  /** '' when nothing is selected — that is what disables "save selection". */
  const readSelection = (): string => {
    const ed = editorRef.current;
    if (ed === null) return '';
    const selection = ed.getSelection();
    if (selection === null || selection.isEmpty()) return '';
    return ed.getModel()?.getValueInRange(selection) ?? '';
  };

  const handleMount = (ed: editor.IStandaloneCodeEditor, monaco: Monaco) => {
    editorRef.current = ed;
    const provider = monaco.languages.registerCompletionItemProvider('sql', {
      triggerCharacters: ['.', ' '],
      provideCompletionItems(model: editor.ITextModel, position: Position) {
        const word = model.getWordUntilPosition(position);
        const range = new monaco.Range(
          position.lineNumber,
          word.startColumn,
          position.lineNumber,
          word.endColumn,
        );
        const offset = model.getOffsetAt(position);
        const suggestions = getSchemaSuggestions(model.getValue(), offset, candRef.current).map(
          (s) => ({
            label: s.label,
            kind: monacoKind(monaco, s.kind),
            detail: s.detail,
            insertText: s.insertText,
            range,
          }),
        );
        return { suggestions };
      },
    });
    disposablesRef.current.push(provider);
    // ⌘↵ / Ctrl+↵ probes the query (mirrors the button).
    ed.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => runRef.current());
  };

  const apiError = error instanceof ApiError ? error : null;
  const hint = typeof apiError?.details?.hint === 'string' ? apiError.details.hint : null;
  const driverMessage =
    typeof apiError?.details?.driverMessage === 'string' ? apiError.details.driverMessage : null;

  return (
    <div className="flex min-h-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={onRun} disabled={running || !canRun}>
          {running ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          ) : (
            <Play aria-hidden className="h-4 w-4" />
          )}
          {t('sqlTab.probe')}
          <kbd className="ml-1 rounded border border-border bg-muted px-1 font-mono text-[10px] text-muted-foreground">
            ⌘↵
          </kbd>
        </Button>
        <SnippetsMenu
          onInsert={insertAtCursor}
          getSelection={readSelection}
          dataSourceUlid={dataSourceUlid}
          onValues={onValues}
        />
        <SqlTools
          value={value}
          onChange={onChange}
          engine={schema?.engine ?? null}
          dataSourceUlid={dataSourceUlid}
          error={error}
        />
        {/* Restoring replaces the model's base SELECT — always confirm when
            there is something to lose. */}
        <QueryHistoryPanel
          onRestore={onChange}
          onInsert={insertAtCursor}
          dirty={value.trim() !== ''}
        />
        {!canRun && (
          <span className="text-xs text-muted-foreground">{t('sqlTab.pickDatasource')}</span>
        )}
      </div>

      <div className="h-[320px] overflow-hidden rounded-md border border-border">
        <SqlEditor
          height="100%"
          theme={dark ? 'vs-dark' : 'light'}
          value={value}
          onChange={(v) => onChange(v ?? '')}
          onMount={handleMount}
          loading={<Skeleton className="h-full w-full" />}
          options={{
            minimap: { enabled: false },
            fontSize: 13,
            lineNumbers: 'on',
            scrollBeyondLastLine: false,
            automaticLayout: true,
            wordWrap: 'on',
            tabSize: 2,
            padding: { top: 8, bottom: 8 },
            fixedOverflowWidgets: true,
          }}
        />
      </div>

      {apiError !== null && (
        <div
          role="alert"
          className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
        >
          <p className="font-medium text-destructive">
            {tErrors(apiError.code, { defaultValue: apiError.message })}
          </p>
          {hint && <p className="mt-1 text-xs text-muted-foreground">{hint}</p>}
          {driverMessage && (
            <p className="mt-1 font-mono text-xs text-muted-foreground">{driverMessage}</p>
          )}
        </div>
      )}
    </div>
  );
}
