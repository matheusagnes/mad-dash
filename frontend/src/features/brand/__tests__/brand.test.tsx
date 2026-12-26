import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ApiError } from '@/lib/http';
import type { Look } from '@/shared/look';
import { brandApi, type BrandSettings, type Theme } from '../api';
import { BrandPanel } from '../BrandPanel';
import { brandCss, dashboardCss, hslOf } from '../studio-look';
import { ThemeDialog } from '../ThemeDialog';

const shades = {
  page: '#ffffff',
  surface: '#ffffff',
  surface2: '#f3f5f9',
  ink: '#1c2433',
  ink2: '#3d4457',
  muted: '#526176',
  line: '#e2e8f0',
  grid: '#edf1f7',
  accent: '#0f766e',
  strong: '#0b5a54',
  onAccent: '#ffffff',
  pos: '#166534',
  warn: '#92400e',
  neg: '#b91c1c',
};
const look: Look = {
  mode: 'auto',
  light: shades,
  dark: { ...shades, page: '#151b28', surface: '#151b28', ink: '#e6eaf2' },
};
const settings: BrandSettings = {
  name: 'Acme',
  accent: '',
  logo: '',
  logoDark: '',
  icon: '',
  font: '',
  theme: '',
  shown: { name: 'Acme' },
  mailLogo: false,
  doorstep: true,
};
const saved: Theme = {
  ulid: '01maq91dv3qtzvje5ax84xhvyw',
  name: 'Night',
  theme: { mode: 'auto', light: { accent: '#0f766e' }, dark: {} },
  look,
};

function page(children: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{children}</QueryClientProvider>);
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.spyOn(brandApi, 'show').mockResolvedValue(settings);
  vi.spyOn(brandApi, 'themes').mockResolvedValue([saved]);
});
afterEach(() => {
  vi.restoreAllMocks();
});

describe('the brand', () => {
  it('saves the name, and sends a logo as it was made', async () => {
    const update = vi.spyOn(brandApi, 'update').mockResolvedValue(settings);
    const send = vi
      .spyOn(brandApi, 'sendFile')
      .mockResolvedValue({ ulid: 'one', type: 'image/svg+xml', width: 1, height: 1 });
    page(<BrandPanel />);
    const name = await screen.findByLabelText('Name');
    await userEvent.clear(name);
    await userEvent.type(name, 'Acme Insights');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith({ name: 'Acme Insights', accent: '' }));

    const file = new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' });
    fireEvent.change(screen.getByTestId('brand-logo'), { target: { files: [file] } });
    await waitFor(() => expect(update).toHaveBeenCalledWith({ logo: 'one' }));
    expect(send).toHaveBeenCalledWith(file, 'picture');
  });

  it('says why a file was refused', async () => {
    vi.spyOn(brandApi, 'sendFile').mockRejectedValue(
      new ApiError(422, 'validation.failed', 'no', { field: 'file', reason: 'complex' }),
    );
    page(<BrandPanel />);
    fireEvent.change(await screen.findByTestId('brand-font'), {
      target: { files: [new File(['x'], 'a.ttf')] },
    });
    expect(await screen.findByRole('alert')).toHaveTextContent('too many parts');
  });
});

describe('a theme', () => {
  it('cannot be saved while people could not read it', async () => {
    vi.spyOn(brandApi, 'checkTheme').mockResolvedValue({
      look,
      problems: [{ mode: 'light', what: 'text', on: 'card', ratio: 1.3, needs: 4.5 }],
    });
    page(<ThemeDialog theme={saved} onClose={vi.fn()} />);
    expect(await screen.findByText(/its contrast is 1.3, and it needs 4.5/)).toBeVisible();
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  });

  it('is saved with what was chosen', async () => {
    vi.spyOn(brandApi, 'checkTheme').mockResolvedValue({ look, problems: [] });
    const update = vi.spyOn(brandApi, 'updateTheme').mockResolvedValue(saved);
    const onClose = vi.fn();
    page(<ThemeDialog theme={saved} onClose={onClose} />);
    fireEvent.change(await screen.findByLabelText(/Round corners/), { target: { value: '3' } });
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(update).toHaveBeenCalledWith(saved.ulid, {
      name: 'Night',
      theme: { ...saved.theme, radius: 3 },
    });
  });
});

describe('the colors in the studio', () => {
  it('are written as its components read them', () => {
    expect(hslOf('#ffffff')).toBe('0 0% 100%');
    expect(hslOf('#1e55e8')).toBe('223.7 81.5% 51.4%');
    expect(brandCss(undefined)).toBe('');
    const accent = { light: '#1e55e8', dark: '#7aa2ff', onLight: '#ffffff', onDark: '#000000' };
    expect(brandCss({ accent })).toContain('--primary:223.7 81.5% 51.4%;');
  });

  it('paint what is behind a dashboard only when the theme does', () => {
    expect(dashboardCss(undefined)).toBe('');
    expect(dashboardCss(look)).not.toContain('background:hsl');
    const painted = { ...look, light: { ...shades, page: '#fff7ed' } };
    expect(dashboardCss(painted)).toContain('background:hsl');
    expect(dashboardCss({ ...look, palette: ['#123456', 'red'] })).toMatch(
      /--c-1:#123456 !important;\}/,
    );
  });
});
