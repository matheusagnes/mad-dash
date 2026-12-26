import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { BlockRenderer } from './BlockRenderer';
import type { Block } from './types';

const list = (title?: string): Block =>
  ({ type: 'list', title, items: [{ title: 'Ana', right: '3' }] }) as Block;

describe('the head of a chart', () => {
  it('takes no room when it has nothing to say', () => {
    const { container, rerender } = render(<BlockRenderer block={list()} />);
    expect(container.querySelector('.block-head')).toBeNull();

    rerender(<BlockRenderer block={list('Clientes')} />);
    expect(container.querySelector('.block-head')).toHaveTextContent('Clientes');
  });
});
