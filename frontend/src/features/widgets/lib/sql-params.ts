/**
 * Client-side `:placeholder` extraction — mirrors the backend
 * engine/params walker rule for rule so the params section
 * can flag mismatches BEFORE save (the server re-checks with the same rules):
 *
 * - '…' / "…" / `…` literals are skipped (doubled-quote escaping only, no
 *   backslash escapes);
 * - `-- ` line comments (whitespace/EOF must follow the dashes) and
 *   non-nesting slash-star block comments are skipped;
 * - $tag$ … $tag$ dollar-quoting is skipped for engine 'pgsql' only;
 * - a placeholder colon must not follow `:` (pgsql `expr::type` cast) or a
 *   word character, and the name matches [A-Za-z_][A-Za-z0-9_]*.
 *
 * Returns distinct names in order of first occurrence.
 */

const NAME_RE = /^:([A-Za-z_][A-Za-z0-9_]*)/;
const DOLLAR_RE = /^\$([A-Za-z_][A-Za-z0-9_]*)?\$/;

export function extractPlaceholders(sql: string, engine?: string | null): string[] {
  const seen = new Set<string>();
  const len = sql.length;
  const dollarQuotes = engine === 'pgsql';
  let i = 0;

  while (i < len) {
    const c = sql[i];

    // 'string' / "string or identifier" / `identifier`
    if (c === "'" || c === '"' || c === '`') {
      let j = i + 1;
      while (j < len) {
        if (sql[j] === c) {
          if (j + 1 < len && sql[j + 1] === c) {
            j += 2;
            continue;
          }
          break;
        }
        j++;
      }
      i = Math.min(j + 1, len);
      continue;
    }

    // -- line comment (whitespace/EOF must follow, matching SqlGuard)
    if (
      c === '-' &&
      sql[i + 1] === '-' &&
      (i + 2 >= len || [' ', '\t', '\r', '\n'].includes(sql[i + 2]))
    ) {
      const nl = sql.indexOf('\n', i);
      i = nl === -1 ? len : nl;
      continue;
    }

    // /* block comment */ — non-nesting
    if (c === '/' && sql[i + 1] === '*') {
      const end = sql.indexOf('*/', i + 2);
      i = end === -1 ? len : end + 2;
      continue;
    }

    // $tag$ … $tag$ (pgsql only)
    if (dollarQuotes && c === '$' && (i === 0 || !/[\w$]/.test(sql[i - 1]))) {
      const m = DOLLAR_RE.exec(sql.slice(i));
      if (m) {
        const tag = m[0];
        const close = sql.indexOf(tag, i + tag.length);
        i = close === -1 ? len : close + tag.length;
        continue;
      }
    }

    // :name placeholder — not after ':' (cast) or a word character
    if (c === ':' && (i === 0 || !/[:\w]/.test(sql[i - 1]))) {
      const m = NAME_RE.exec(sql.slice(i));
      if (m) {
        seen.add(m[1]);
        i += m[0].length;
        continue;
      }
    }

    i++;
  }

  return [...seen];
}

interface DeclaredParam {
  name: string;
  type?: string;
  column?: string;
}

/** The :names a parameter fills: its own, or one for each end of a range of dates. */
export const paramNames = ({ name, type, column }: DeclaredParam): string[] =>
  type === 'date_range' && !column ? [`${name}_from`, `${name}_to`] : [name];

/** What the SQL uses and nobody declared, and the parameters it does not use whole. */
export function paramDiff(
  placeholders: string[],
  declared: DeclaredParam[],
): { undeclared: string[]; missing: string[] } {
  const names = new Set(declared.flatMap(paramNames));
  const used = new Set(placeholders);
  return {
    undeclared: placeholders.filter((name) => !names.has(name)),
    missing: declared
      .filter((param) => paramNames(param).some((name) => !used.has(name)))
      .map((param) => param.name),
  };
}

interface SuggestedParam {
  name: string;
  type: 'string' | 'date_range';
}

/** What to offer to declare: `:when_from` with `:when_to` are one range of dates. */
export function suggestedParams(undeclared: string[]): SuggestedParam[] {
  const names = new Set(undeclared);
  return undeclared.flatMap((name): SuggestedParam[] => {
    const range = /^(.+)_(from|to)$/.exec(name);
    if (range && names.has(`${range[1]}_from`) && names.has(`${range[1]}_to`)) {
      return range[2] === 'from' ? [{ name: range[1], type: 'date_range' }] : [];
    }
    return [{ name, type: 'string' }];
  });
}
