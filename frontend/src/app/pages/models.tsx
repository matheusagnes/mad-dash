/**
 * M2: the /models routes are served by the datasets feature (semantic model
 * builder). Route names stay stable for the router; only the lazy targets
 * changed from RouteStub to the real pages.
 */
export { DatasetListPage as ModelListPage } from '@/features/datasets/pages/DatasetListPage';
export {
  DatasetBuilderPage as ModelNewPage,
  DatasetBuilderPage as ModelViewPage,
} from '@/features/datasets/pages/DatasetBuilderPage';
