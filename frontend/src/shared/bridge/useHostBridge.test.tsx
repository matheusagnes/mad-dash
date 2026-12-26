import { render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useHostBridge } from './useHostBridge';

const init = { v: 1, type: 'host:init', session: { token: 't' } };

/** jsdom has one window, which is its own parent: this gives it another. */
function framed() {
  const parent = { postMessage: vi.fn() } as unknown as Window;
  vi.spyOn(window, 'parent', 'get').mockReturnValue(parent);
  return parent;
}

function listening() {
  const onInit = vi.fn();
  const onFilters = vi.fn();
  function Page() {
    useHostBridge({ handlers: { onInit, onFilters }, capabilities: [] });
    return null;
  }
  render(<Page />);
  return { onInit, onFilters };
}

const send = (data: unknown, source: Window | null, origin = 'https://shop.example') =>
  window.dispatchEvent(new MessageEvent('message', { data, origin, source }));

afterEach(() => vi.restoreAllMocks());

describe('useHostBridge', () => {
  it('hears only the page that has the iframe, and says who it is', () => {
    const parent = framed();
    const { onInit, onFilters } = listening();
    send(init, null);
    send(init, window); // another window that found this one
    expect(onInit).not.toHaveBeenCalled();
    send(init, parent);
    expect(onInit).toHaveBeenCalledWith(init, 'https://shop.example');

    const filters = { v: 1, type: 'host:filters', filters: { region: 'sul' } };
    send(filters, parent, 'https://other.example');
    expect(onFilters).not.toHaveBeenCalled();
    send(filters, parent);
    expect(onFilters).toHaveBeenCalledWith(filters);
  });

  it('hears nobody when it is not in an iframe', () => {
    const { onInit } = listening();
    send(init, window);
    expect(onInit).not.toHaveBeenCalled();
  });
});
