#!/usr/bin/env node
/**
 * CI guardrail: every locale bundle in src/app/i18n must expose the exact same
 * key set (namespaces + nested keys) as pt-BR — the source of truth — and no
 * message may be an empty string. Exits 1 with the missing/extra keys listed.
 *
 * Locales are DISCOVERED from the directory (every *.json is a bundle) rather
 * than hard-coded, so adding a fourth language is one file drop; the discovered
 * set is then cross-checked against SUPPORTED_LOCALES in index.ts, which
 * catches a bundle that shipped without being registered (or the reverse).
 */
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const I18N_DIR = path.join(ROOT, 'src/app/i18n');

/** pt-BR is the base every other bundle is compared against. */
const BASE_LOCALE = 'pt-BR';

const discovered = readdirSync(I18N_DIR)
  .filter((file) => file.endsWith('.json'))
  .map((file) => file.slice(0, -'.json'.length))
  .sort();

const LOCALES = [BASE_LOCALE, ...discovered.filter((locale) => locale !== BASE_LOCALE)];

function load(locale) {
  return JSON.parse(readFileSync(path.join(I18N_DIR, `${locale}.json`), 'utf8'));
}

function flatten(obj, prefix = '') {
  const keys = [];
  for (const [key, value] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${key}` : key;
    if (value !== null && typeof value === 'object') {
      keys.push(...flatten(value, full));
    } else {
      keys.push([full, value]);
    }
  }
  return keys;
}

let failed = false;

if (!discovered.includes(BASE_LOCALE)) {
  console.error(`check-i18n: base bundle ${BASE_LOCALE}.json is missing from src/app/i18n`);
  process.exit(1);
}

// The bundles on disk and the locales the app actually offers must agree.
const indexSource = readFileSync(path.join(I18N_DIR, 'index.ts'), 'utf8');
const declared = (indexSource.match(/SUPPORTED_LOCALES\s*=\s*\[([^\]]*)\]/)?.[1] ?? '')
  .split(',')
  .map((entry) => entry.trim().replace(/^['"]|['"]$/g, ''))
  .filter(Boolean)
  .sort();

const unregistered = discovered.filter((locale) => !declared.includes(locale));
const unbundled = declared.filter((locale) => !discovered.includes(locale));
if (unregistered.length > 0) {
  failed = true;
  console.error('check-i18n: bundles on disk that SUPPORTED_LOCALES does not list:');
  for (const locale of unregistered) console.error(`  ${locale}.json`);
}
if (unbundled.length > 0) {
  failed = true;
  console.error('check-i18n: locales in SUPPORTED_LOCALES with no bundle on disk:');
  for (const locale of unbundled) console.error(`  ${locale}.json`);
}

const bundles = LOCALES.map((locale) => ({
  locale,
  entries: flatten(load(locale)),
}));

// Empty-string check per locale.
for (const { locale, entries } of bundles) {
  const empty = entries.filter(([, value]) => typeof value === 'string' && value.trim() === '');
  if (empty.length > 0) {
    failed = true;
    console.error(`check-i18n: ${locale} has empty messages:`);
    for (const [key] of empty) console.error(`  ${key}`);
  }
}

// Parity against the base bundle, both directions, for every other locale.
const [base, ...others] = bundles;
const baseKeys = new Set(base.entries.map(([k]) => k));

for (const other of others) {
  const otherKeys = new Set(other.entries.map(([k]) => k));

  const missingInOther = [...baseKeys].filter((k) => !otherKeys.has(k));
  const missingInBase = [...otherKeys].filter((k) => !baseKeys.has(k));

  if (missingInOther.length > 0) {
    failed = true;
    console.error(`check-i18n: keys present in ${base.locale} but missing in ${other.locale}:`);
    for (const key of missingInOther) console.error(`  ${key}`);
  }
  if (missingInBase.length > 0) {
    failed = true;
    console.error(`check-i18n: keys present in ${other.locale} but missing in ${base.locale}:`);
    for (const key of missingInBase) console.error(`  ${key}`);
  }
}

if (failed) {
  process.exit(1);
}

console.log(`check-i18n: OK (${baseKeys.size} keys, ${LOCALES.join(' / ')} in sync)`);
