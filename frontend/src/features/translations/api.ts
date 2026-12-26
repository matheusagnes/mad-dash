import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

const BASE = '/api/v1/organizations/current/translations';

/** A text of the content of the organization, and how it is said in another language. */
export interface Translation {
  source: string;
  text: string;
}

const keys = { all: ['translations'] as const, one: (locale: string) => ['translations', locale] };

/** As the server takes it, like es or pt-BR. */
export const isLocale = (text: string) =>
  text.length <= 20 && /^[a-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$/.test(text);

export function useLanguages() {
  return useQuery({
    queryKey: keys.all,
    queryFn: () => api.get<Array<{ locale: string; texts: number }>>(BASE),
  });
}

export function useTranslations(locale: string) {
  return useQuery({
    queryKey: keys.one(locale),
    queryFn: () => api.get<Translation[]>(`${BASE}/${locale}`),
    enabled: isLocale(locale),
    refetchOnWindowFocus: false, // somebody may be writing over it
  });
}

/** All the texts of the language, in the place of the ones that it had. */
export function useSaveTranslations(locale: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (texts: Translation[]) => api.put<Translation[]>(`${BASE}/${locale}`, { texts }),
    onSuccess: async (saved) => {
      queryClient.setQueryData(keys.one(locale), saved);
      await queryClient.invalidateQueries({ queryKey: keys.all, exact: true });
    },
  });
}
