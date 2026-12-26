/**
 * Monaco SQL editor pane — lazy (@monaco-editor/react loads monaco itself
 * on demand), schema-aware autocomplete, explicit Run (⌘↵ / button — NEVER
 * auto-run), error banner with the ApiError hint. The completion provider
 * and the run command are disposed on unmount.
 *
 * The toolbar also carries the two reuse affordances that need the live
 * editor instance: Snippets (insert at caret / save the selection) and
 * History (restore a previous run). They are rendered here rather than by the
 * parent precisely because the caret and the selection live in this module.
 */
import { useEffect, useRef, useState } from 'react';
import type { Monaco } from '@monaco-editor/react';
import type { editor, IDisposable, Position } from 'monaco-editor';
import { Loader2, Play } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { DataSourceSchemaPayload } from '@/features/datasources/types';
import { SnippetsMenu } from '@/features/snippets/components/SnippetsMenu';
import type { SnippetParam } from '@/features/snippets/types';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import SqlEditor from '@/shared/ui/sql-editor';
import { useUiStore } from '@/app/ui-store';
import { QueryHistoryPanel } from '@/features/query-history/components/QueryHistoryPanel';
import {
  buildCandidates,
  getSchemaSuggestions,
  type SqlSuggestionKind,
} from './sql-complete';
import { SqlTools } from './SqlTools';

interface Props {
  value: string;
  onChange: (value: string) => void;
  /** With a part, only that is asked, to look at. */
  onRun: (part?: string) => void;
  running: boolean;
  /** Editor text differs from the last successful run. */
  dirty: boolean;
  canRun: boolean;
  error: unknown;
  schema: DataSourceSchemaPayload | null;
  /** Receives an insert-at-cursor function once the editor mounts. */
  registerInsert?: (insert: (text: string) => void) => void;
  /** Narrows the server-side history to the connector being edited against. */
  dataSourceUlid?: string | null;
  /** The parameters that came with a snippet. */
  onValues?: (params: SnippetParam[]) => void;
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

export function SqlEditorPane({
  value,
  onChange,
  onRun,
  running,
  dirty,
  canRun,
  error,
  schema,
  registerInsert,
  dataSourceUlid = null,
  onValues,
}: Props) {
  const { t } = useTranslation('builder');
  const { t: tErrors } = useTranslation('errors');
  const theme = useUiStore((s) => s.theme);
  const dark =
    theme === 'dark' ||
    (theme === 'system' &&
      typeof window !== 'undefined' &&
      window.matchMedia('(prefers-color-scheme: dark)').matches);

  // Refs read inside the provider/command so they always see current state.
  const candRef = useRef(buildCandidates(schema));
  const [part, setPart] = useState('');
  // Whoever selects everything runs the query, and not a part of it.
  const run = () => onRun(part.trim() !== '' && part.trim() !== value.trim() ? part : undefined);
  const runRef = useRef(run);
  const disposablesRef = useRef<IDisposable[]>([]);
  // The live editor, for caret insertion and reading the selection. Null until
  // Monaco mounts (and in tests, where the editor is stubbed out entirely).
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null);

  useEffect(() => {
    candRef.current = buildCandidates(schema);
  }, [schema]);
  useEffect(() => {
    runRef.current = run;
  });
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
    const selected = ed.onDidChangeCursorSelection(() => setPart(readSelection()));
    disposablesRef.current.push(provider, selected);
    // ⌘↵ / Ctrl+↵ runs the query (mirrors the Run button).
    ed.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => runRef.current());

    registerInsert?.(insertAtCursor);
  };

  const apiError = error instanceof ApiError ? error : null;
  const hint = typeof apiError?.details?.hint === 'string' ? apiError.details.hint : null;
  const driverMessage =
    typeof apiError?.details?.driverMessage === 'string' ? apiError.details.driverMessage : null;

  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={run} disabled={running || !canRun}>
          {running ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          ) : (
            <Play aria-hidden className="h-4 w-4" />
          )}
          {t(part.trim() !== '' && part.trim() !== value.trim() ? 'sql.runPart' : 'sql.run')}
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
        {/*
          Restoring REPLACES the statement, so it is confirmed whenever the
          editor holds anything at all — `dirty` alone would miss text that was
          typed but never run, which is exactly the work worth protecting.
        */}
        <QueryHistoryPanel
          onRestore={onChange}
          onInsert={insertAtCursor}
          dirty={dirty || value.trim() !== ''}
          dataSourceUlid={dataSourceUlid}
        />
        {!canRun && <span className="text-xs text-muted-foreground">{t('sql.pickDatasource')}</span>}
        {dirty && canRun && (
          <span className="text-xs font-medium text-amber-600 dark:text-amber-400">
            {t('sql.dirty')}
          </span>
        )}
      </div>

      <div className="min-h-[200px] flex-1 overflow-hidden rounded-md border border-border">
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
