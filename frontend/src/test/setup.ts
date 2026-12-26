import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach } from 'vitest';

// jsdom has no matchMedia; the ui-store reads it at import time to resolve the
// `system` theme, so any suite touching app state needs the stub in place
// BEFORE the store module evaluates.
if (typeof window !== 'undefined' && typeof window.matchMedia !== 'function') {
  window.matchMedia = ((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
}

// Radix primitives (Select, DropdownMenu, Popover) drive their open/close
// dance through the Pointer Events capture API and scroll the active item into
// view. jsdom implements neither, so a userEvent.click on a trigger throws
// instead of opening the listbox. Stub them once, here, rather than in every
// suite that needs to pick an option.
if (typeof Element !== 'undefined') {
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.setPointerCapture ??= () => {};
  Element.prototype.releasePointerCapture ??= () => {};
  Element.prototype.scrollIntoView ??= () => {};
}

// jsdom hides [popover] as a browser does, but has no way to show it.
if (typeof HTMLElement !== 'undefined') {
  HTMLElement.prototype.showPopover ??= function (this: HTMLElement) {
    this.removeAttribute('popover');
  };
}

afterEach(() => {
  cleanup();
});
