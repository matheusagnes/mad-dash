import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/http';

interface Destinations {
  publicLinks: number;
  embedTokens: number;
  subscriptions: number;
}
export interface DataAccessInventory {
  enforced: boolean;
  generatedAt: string;
  unavailableDestinations: number;
  publicationIssues: (Destinations & {
    dashboardUlid: string;
    name: string;
    version: number | null;
    reason: 'missing_publication' | 'missing_version' | 'missing_dependency' | 'unreadable';
  })[];
  connections: {
    ulid: string;
    name: string;
    engine: string;
    resourceRestricted: boolean;
    review: 'unreviewed' | 'stale' | 'restricted' | 'unrestricted';
    /** Names the settings that the connection has now, to decide about them. */
    seal: string;
    managedStorage: boolean;
    models: {
      ulid: string;
      name: string;
      sqlBased: boolean;
      tables: string[];
      unreadable?: boolean;
    }[];
    analyses: { ulid: string; name: string; kind: string }[];
    publications: (Destinations & {
      dashboardUlid: string;
      name: string;
      version: number;
      current: boolean;
      incomplete: boolean;
      analyses: number;
      sqlAnalyses: number;
      tables: string[];
    })[];
  }[];
}

export function useDataAccessInventory() {
  return useQuery({
    queryKey: ['data-access-inventory'],
    queryFn: () =>
      api.get<DataAccessInventory>('/api/v1/organizations/current/data-access-inventory'),
  });
}
