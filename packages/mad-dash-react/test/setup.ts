import { afterEach, vi } from 'vitest';
import { cleanup } from '@testing-library/react';

// React 18 concurrent act() support.
(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});
