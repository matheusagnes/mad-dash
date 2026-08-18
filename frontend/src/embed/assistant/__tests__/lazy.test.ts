/**
 * Bundle guard, asserted over the SOURCE rather than over behaviour.
 *
 * The assistant is opt-in per embed token, so its cost must be opt-in too: it
 * may only enter the embed entry through
 * `lazy(() => import('./assistant/EmbedAssistantPanel'))`. A single static
 * `import` (or `import type`, which a careless refactor turns back into a
 * value import) from anywhere else under src/embed/ would let Rollup fold the
 * whole chunk into embed.html's graph again — silently, with no test failing
 * and no error at runtime. Nothing but reading the files catches that, which
 * is why this suite exists at all.
 */
// tsconfig.app.json narrows `types` to vite/client (the app is a browser
// bundle), so the Node typings this source-reading guard needs are pulled in
// here rather than widened for every file in src/.
/// <reference types="node" />
import { readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';

const EMBED_DIR = path.resolve(import.meta.dirname, '../..');
const ASSISTANT_DIR = path.join(EMBED_DIR, 'assistant');

/** `import … from '…'` / `export … from '…'` — statements, never `import(…)`. */
const STATIC_FROM = /\b(?:import|export)\s[^;]*?\bfrom\s*(['"])([^'"]+)\1/g;
/** Bare side-effect import: `import './x'`. */
const SIDE_EFFECT = /\bimport\s*(['"])([^'"]+)\1/g;

function* walk(dir: string): Generator<string> {
  for (const entry of readdirSync(dir)) {
    const full = path.join(dir, entry);
    if (statSync(full).isDirectory()) {
      yield* walk(full);
    } else if (/\.tsx?$/.test(entry)) {
      yield full;
    }
  }
}

/** Every .ts/.tsx under src/embed/ that does NOT live in the assistant folder. */
function outsiderFiles(): string[] {
  return [...walk(EMBED_DIR)].filter((file) => !file.startsWith(ASSISTANT_DIR + path.sep));
}

/**
 * Comments are prose and may legitimately talk ABOUT importing the assistant
 * (the note above the lazy() call does exactly that), so they are removed
 * before anything is matched.
 */
function stripComments(source: string): string {
  return source.replace(/\/\*[\s\S]*?\*\//g, ' ').replace(/(^|[^:'"`])\/\/[^\n]*/g, '$1');
}

function staticSpecifiers(raw: string): string[] {
  const source = stripComments(raw);
  const found: string[] = [];
  for (const re of [STATIC_FROM, SIDE_EFFECT]) {
    re.lastIndex = 0;
    let match: RegExpExecArray | null;
    while ((match = re.exec(source)) !== null) found.push(match[2]);
  }
  return found;
}

describe('embed assistant stays lazy', () => {
  it('has files to check (the walk is not silently empty)', () => {
    expect(outsiderFiles().length).toBeGreaterThan(5);
  });

  it('is never imported statically from outside src/embed/assistant/', () => {
    const offenders: string[] = [];
    for (const file of outsiderFiles()) {
      const source = readFileSync(file, 'utf8');
      for (const spec of staticSpecifiers(source)) {
        if (spec.includes('assistant')) {
          offenders.push(`${path.relative(EMBED_DIR, file)} → ${spec}`);
        }
      }
    }
    expect(offenders).toEqual([]);
  });

  it('EmbedApp reaches the panel through a dynamic import only', () => {
    const source = readFileSync(path.join(EMBED_DIR, 'EmbedApp.tsx'), 'utf8');
    expect(source).toMatch(
      /lazy\(\s*\(\)\s*=>\s*import\(\s*['"]\.\/assistant\/EmbedAssistantPanel['"]\s*\)/,
    );
  });
});
