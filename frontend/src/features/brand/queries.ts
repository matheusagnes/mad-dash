import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { dashboardKeys } from '@/features/dashboards/queries';
import { settingsKeys } from '@/features/settings/queries';
import { brandApi, type BrandPatch, type ThemeBody } from './api';

const brandKeys = {
  settings: ['brand', 'settings'] as const,
  themes: ['brand', 'themes'] as const,
  check: (theme: string) => ['brand', 'check', theme] as const,
};

export const useBrand = () =>
  useQuery({ queryKey: brandKeys.settings, queryFn: () => brandApi.show() });

export const useThemes = (enabled = true) =>
  useQuery({ queryKey: brandKeys.themes, queryFn: () => brandApi.themes(), enabled });

/** What changes how things look reaches the studio, its dashboards and the page to sign in. */
function useLooksChanged() {
  const client = useQueryClient();
  return () => {
    void client.invalidateQueries({ queryKey: settingsKeys.organization() });
    void client.invalidateQueries({ queryKey: dashboardKeys.all });
    void client.invalidateQueries({ queryKey: ['auth', 'sso-config'] });
  };
}

export function useUpdateBrand() {
  const client = useQueryClient();
  const changed = useLooksChanged();
  return useMutation({
    mutationFn: (patch: BrandPatch) => brandApi.update(patch),
    onSuccess: (settings) => {
      client.setQueryData(brandKeys.settings, settings);
      changed();
    },
  });
}

export function useSaveTheme() {
  const client = useQueryClient();
  const changed = useLooksChanged();
  return useMutation({
    mutationFn: ({ ulid, ...body }: { ulid?: string; name: string; theme: ThemeBody }) =>
      ulid === undefined ? brandApi.createTheme(body) : brandApi.updateTheme(ulid, body),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: brandKeys.themes });
      changed();
    },
  });
}

export function useDeleteTheme() {
  const client = useQueryClient();
  const changed = useLooksChanged();
  return useMutation({
    mutationFn: (ulid: string) => brandApi.deleteTheme(ulid),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: brandKeys.themes });
      changed();
    },
  });
}

/** How colors would look, and what nobody could read. */
export function useThemeCheck(theme: ThemeBody) {
  return useQuery({
    queryKey: brandKeys.check(JSON.stringify(theme)),
    queryFn: () => brandApi.checkTheme(theme),
    placeholderData: (before) => before,
    staleTime: Infinity,
  });
}
