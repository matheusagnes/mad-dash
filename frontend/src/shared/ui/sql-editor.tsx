import type { EditorProps } from '@monaco-editor/react';
import { lazy, Suspense } from 'react';

const Monaco = lazy(async () => {
  const [{ monaco }, react] = await Promise.all([
    import('@/lib/monaco'),
    import('@monaco-editor/react'),
  ]);
  react.loader.config({ monaco });
  return react;
});

/** The SQL editor, which only comes when somebody opens it. */
export default function SqlEditor(props: EditorProps) {
  return (
    <Suspense fallback={props.loading ?? null}>
      <Monaco language="sql" {...props} />
    </Suspense>
  );
}
