#!/usr/bin/env node
/**
 * CI guardrail: keeps the reusable render layer decoupled from the studio.
 *
 * src/shared/{blocks,bridge,export,icons,layout,notes,timeline} feed EVERY Vite entry, and src/embed /
 * src/public-page are standalone entries of their own (the iframe embed and
 * the /p/{token} public page). All of them must:
 *   1. never import from @/features or @/app (studio-only module graphs);
 *   2. never carry Tailwind-shaped className tokens — their styling comes
 *      from semantic classes (`.block .tbl .pvt .kpi`, `.embed-*`) themed by
 *      styles/blocks-studio.css and embed/embed.css.
 *
 * Exit code 1 with a per-finding report when a violation exists. Directories
 * that do not exist yet (ported in a later wave) are skipped silently.
 */
import { readdirSync, readFileSync, statSync, existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

const GUARDED_DIRS = [
  'src/shared/blocks',
  'src/shared/bridge',
  'src/shared/export',
  'src/shared/filters',
  'src/shared/icons',
  'src/shared/layout',
  'src/shared/notes',
  'src/shared/period',
  'src/shared/table',
  'src/shared/timeline',
  'src/shared/writes',
  'src/element',
  'src/embed',
  'src/public-page',
];

const FORBIDDEN_IMPORT =
  /from\s+['"](?:@\/(?:features|app)(?:\/|['"])|(?:\.\.\/)+(?:features|app)\/)/;

// Deliberately NOT flagged: bare `block` (the semantic block class), BEM-ish
// names (`embed-boot__spinner`), and anything without a Tailwind utility stem.
const TW_EXACT = new Set([
  'flex',
  'inline-flex',
  'grid',
  'inline-grid',
  'hidden',
  'absolute',
  'relative',
  'fixed',
  'sticky',
  'truncate',
  'sr-only',
  'inline-block',
  'uppercase',
  'lowercase',
  'capitalize',
  'italic',
  'underline',
  'antialiased',
]);

const TW_STEM =
  /^(?:-?(?:[a-z-]+:))*-?(?:bg|text|border|rounded|p|px|py|pt|pb|pl|pr|m|mx|my|mt|mb|ml|mr|w|h|size|gap|gap-x|gap-y|space-x|space-y|min-w|min-h|max-w|max-h|inset|top|bottom|left|right|z|flex|grid-cols|grid-rows|col-span|row-span|order|basis|grow|shrink|items|content|justify|self|place-items|place-content|font|leading|tracking|list|shadow|ring|ring-offset|outline|opacity|transition|duration|delay|ease|animate|cursor|select|pointer-events|resize|scroll|overflow|overflow-x|overflow-y|whitespace|break|divide-x|divide-y|translate-x|translate-y|scale|rotate|skew|origin|fill|stroke|object|aspect|columns|backdrop-blur|blur|brightness|contrast)-[a-zA-Z0-9[\]/.%#(),_-]+$/;

function isTailwindToken(token) {
  return TW_EXACT.has(token) || TW_STEM.test(token);
}

function* walk(dir) {
  for (const entry of readdirSync(dir)) {
    const full = path.join(dir, entry);
    const st = statSync(full);
    if (st.isDirectory()) {
      if (entry === 'node_modules') continue;
      yield* walk(full);
    } else if (/\.(ts|tsx|jsx)$/.test(entry)) {
      yield full;
    }
  }
}

/** Extract the raw string contents of every className attribute value. */
function extractClassNameStrings(source) {
  const results = [];
  const attr = /className\s*=\s*/g;
  while (attr.exec(source) !== null) {
    let i = attr.lastIndex;
    const open = source[i];
    if (open === '"' || open === "'") {
      const end = source.indexOf(open, i + 1);
      if (end !== -1) {
        results.push({ index: i, value: source.slice(i + 1, end) });
      }
    } else if (open === '{') {
      // Grab the balanced-brace expression, then every string literal in it
      // (covers cn('...'), conditionals, template literals).
      let depth = 0;
      let end = i;
      for (; end < source.length; end++) {
        if (source[end] === '{') depth++;
        else if (source[end] === '}') {
          depth--;
          if (depth === 0) break;
        }
      }
      const expr = source.slice(i + 1, end);
      const str = /(["'`])((?:\\.|(?!\1)[^\\])*)\1/g;
      let s;
      while ((s = str.exec(expr)) !== null) {
        // Strip template interpolations so `${x} px-2` still flags px-2.
        results.push({ index: i, value: s[2].replace(/\$\{[^}]*\}/g, ' ') });
      }
    }
  }
  return results;
}

function lineOf(source, index) {
  return source.slice(0, index).split('\n').length;
}

const findings = [];

for (const rel of GUARDED_DIRS) {
  const dir = path.join(ROOT, rel);
  if (!existsSync(dir)) continue;
  for (const file of walk(dir)) {
    const source = readFileSync(file, 'utf8');
    const relFile = path.relative(ROOT, file);

    for (const [lineNo, line] of source.split('\n').entries()) {
      if (FORBIDDEN_IMPORT.test(line)) {
        findings.push(`${relFile}:${lineNo + 1}  forbidden import (features/app): ${line.trim()}`);
      }
    }

    for (const { index, value } of extractClassNameStrings(source)) {
      const bad = value.split(/\s+/).filter(Boolean).filter(isTailwindToken);
      if (bad.length > 0) {
        findings.push(
          `${relFile}:${lineOf(source, index)}  Tailwind-shaped className in shared/embed code: ${bad.join(' ')}`,
        );
      }
    }
  }
}

if (findings.length > 0) {
  console.error('check-shared-css: shared/embed decoupling violations found\n');
  for (const finding of findings) console.error(`  ${finding}`);
  console.error(`\n${findings.length} violation(s).`);
  process.exit(1);
}

console.log(
  'check-shared-css: OK (shared/blocks|bridge|export, embed and public-page are decoupled)',
);
