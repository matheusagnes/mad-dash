/**
 * Route targets for /connections* — thin wrappers so the router keeps its
 * export names while the real screens live in features/datasources.
 * New and View share DatasourceFormPage (create vs edit by :ulid presence).
 */
import { DatasourceFormPage } from '@/features/datasources/pages/DatasourceFormPage';
import { DatasourceListPage } from '@/features/datasources/pages/DatasourceListPage';

export function ConnectionListPage() {
  return <DatasourceListPage />;
}

export function ConnectionNewPage() {
  return <DatasourceFormPage />;
}

export function ConnectionViewPage() {
  return <DatasourceFormPage />;
}
