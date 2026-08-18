import { describe, expect, it } from 'vitest';
import { relativeTime } from './time';

/** Fixed clock so every bucket boundary is exact. */
const NOW = Date.parse('2026-08-16T12:00:00Z');

function ago(ms: number): string {
  return new Date(NOW - ms).toISOString();
}

describe('relativeTime', () => {
  it('returns an empty string for a missing or unparseable timestamp', () => {
    expect(relativeTime(null, 'pt-BR', NOW)).toBe('');
    expect(relativeTime('not-a-date', 'pt-BR', NOW)).toBe('');
  });

  it('counts in seconds under a minute', () => {
    expect(relativeTime(ago(30_000), 'pt-BR', NOW)).toBe('há 30 segundos');
  });

  it('counts in minutes under an hour', () => {
    expect(relativeTime(ago(5 * 60_000), 'pt-BR', NOW)).toBe('há 5 minutos');
  });

  it('counts in hours under a day', () => {
    expect(relativeTime(ago(2 * 3_600_000), 'pt-BR', NOW)).toBe('há 2 horas');
    expect(relativeTime(ago(2 * 3_600_000), 'en', NOW)).toBe('2 hours ago');
  });

  it('counts in days under a month', () => {
    expect(relativeTime(ago(10 * 86_400_000), 'pt-BR', NOW)).toBe('há 10 dias');
  });

  it("spells yesterday out (numeric: 'auto')", () => {
    expect(relativeTime(ago(86_400_000), 'pt-BR', NOW)).toBe('ontem');
    expect(relativeTime(ago(86_400_000), 'en', NOW)).toBe('yesterday');
  });

  it('falls back to an absolute date past ~30 days', () => {
    // Precision stops mattering, and "3 months ago" hides the actual day.
    expect(relativeTime(ago(60 * 86_400_000), 'en', NOW)).toBe(
      new Date(ago(60 * 86_400_000)).toLocaleDateString('en'),
    );
  });

  it('handles a future timestamp', () => {
    expect(relativeTime(new Date(NOW + 2 * 3_600_000).toISOString(), 'pt-BR', NOW)).toBe(
      'em 2 horas',
    );
  });
});
