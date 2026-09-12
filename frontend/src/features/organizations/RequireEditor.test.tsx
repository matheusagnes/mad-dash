import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setupTestServer } from '@/test/msw';
import { membership } from '@/test/membership';
import { RequireEditor } from './RequireEditor';

const server = setupTestServer();
const EditorPage = vi.fn(() => <div>authoring page</div>);
beforeEach(() => {
  EditorPage.mockClear();
});

function renderRoute() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={['/create']}>
        <Routes>
          <Route path="/home" element={<div>reader home</div>} />
          <Route element={<RequireEditor />}>
            <Route path="/create" element={<EditorPage />} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('Authoring route access', () => {
  it('does not mount an authoring page until membership resolves', async () => {
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    let requested = false;
    server.use(
      http.get('*/api/v1/auth/me', async () => {
        requested = true;
        await pending;
        return HttpResponse.json({ data: membership('editor') });
      }),
    );
    renderRoute();
    await waitFor(() => expect(requested).toBe(true));
    expect(EditorPage).not.toHaveBeenCalled();
    release();
    expect(await screen.findByText('authoring page')).toBeVisible();
  });

  it('redirects a reader before editor effects can run', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('viewer') })),
    );
    renderRoute();
    expect(await screen.findByText('reader home')).toBeVisible();
    expect(EditorPage).not.toHaveBeenCalled();
  });

  it('does not mount authoring when membership cannot be checked', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () =>
        HttpResponse.json(
          { error: { code: 'http.unexpected', message: 'Unavailable' } },
          { status: 503 },
        ),
      ),
    );
    renderRoute();
    expect(await screen.findByText('reader home')).toBeVisible();
    expect(EditorPage).not.toHaveBeenCalled();
  });
});
