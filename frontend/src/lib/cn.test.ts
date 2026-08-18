import { describe, expect, it } from 'vitest';
import { cn } from './cn';

describe('cn', () => {
  it('merges conditional classes', () => {
    const enabled: boolean = false;
    expect(cn('a', enabled && 'b', 'c')).toBe('a c');
  });

  it('resolves Tailwind conflicts (last wins)', () => {
    expect(cn('px-2', 'px-4')).toBe('px-4');
  });
});
