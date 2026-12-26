import { api } from '@/lib/http';
import type { Brand, Look } from '@/shared/look';

const BASE = '/api/v1/organizations/current';

/** The files and the theme are ULIDs. Empty is the one of the product. */
export interface BrandSettings {
  name: string;
  accent: string;
  logo: string;
  logoDark: string;
  icon: string;
  font: string;
  theme: string;
  shown: Brand | null;
  /** The emails have the logo: they show no SVG, nor a large file. */
  mailLogo: boolean;
  /** It is in the page to sign in. */
  doorstep: boolean;
}

export type BrandPatch = Partial<
  Record<'name' | 'accent' | 'logo' | 'logoDark' | 'icon' | 'font' | 'theme', string | null>
>;

export interface ThemeColors {
  accent?: string;
  page?: string;
  card?: string;
  text?: string;
}

export interface ThemeBody {
  mode: 'auto' | 'light' | 'dark';
  light: ThemeColors;
  dark: ThemeColors;
  radius?: number | null;
  spacing?: 'compact' | 'normal' | 'wide' | null;
  palette?: string[] | null;
}

export interface Theme {
  ulid: string;
  name: string;
  theme: ThemeBody;
  look: Look;
}

/** What people could not read. */
export interface ThemeProblem {
  mode: 'light' | 'dark';
  what: 'text' | 'accent';
  on: 'card' | 'page';
  ratio: number;
  needs: number;
}

export interface SentFile {
  ulid: string;
  type: string;
  width: number;
  height: number;
  family?: string;
}

function form(file: Blob, fields: Record<string, string> = {}): FormData {
  const body = new FormData();
  for (const [name, value] of Object.entries(fields)) body.append(name, value);
  body.append('file', file);
  return body;
}

export const brandApi = {
  show: () => api.get<BrandSettings>(`${BASE}/brand`),
  update: (patch: BrandPatch) => api.put<BrandSettings>(`${BASE}/brand`, patch),
  sendFile: (file: Blob, kind: 'picture' | 'font') =>
    api.post<SentFile>(`${BASE}/brand/files`, form(file, { kind })),
  /** For a card of a dashboard. */
  sendPicture: (file: Blob) => api.post<SentFile>(`${BASE}/pictures`, form(file)),

  themes: () => api.get<Theme[]>(`${BASE}/themes`),
  createTheme: (body: { name: string; theme: ThemeBody }) =>
    api.post<Theme>(`${BASE}/themes`, body),
  updateTheme: (ulid: string, body: { name: string; theme: ThemeBody }) =>
    api.put<Theme>(`${BASE}/themes/${ulid}`, body),
  deleteTheme: (ulid: string) => api.delete<void>(`${BASE}/themes/${ulid}`),
  checkTheme: (theme: ThemeBody) =>
    api.post<{ look: Look; problems: ThemeProblem[] }>(`${BASE}/themes/check`, { theme }),
};
