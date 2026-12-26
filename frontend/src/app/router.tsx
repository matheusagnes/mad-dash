import { createBrowserRouter, Navigate, useLocation, useParams } from 'react-router';
import { StartPage } from '@/app/pages/start';
import { AuthLayout } from '@/app/layouts/AuthLayout';
import { RouteFallback } from '@/app/layouts/RouteFallback';
import { StudioLayout } from '@/app/layouts/StudioLayout';
import { RequireAuth } from '@/features/auth/RequireAuth';
import { WithLinkOrMember } from '@/features/connectors/WithLinkOrMember';
import { OrganizationGate } from '@/features/second-factor/OrganizationGate';
import { RequireEditor } from '@/features/organizations/RequireEditor';

/** An address of before that is still in an email. The secret is after the #. */
function Moved({ to }: { to: string }) {
  const { search, hash } = useLocation();
  const { token } = useParams();
  return <Navigate to={{ pathname: token ? `${to}/${token}` : to, search, hash }} replace />;
}

/**
 * Full route map (per plan) — every screen is lazy. M0 ships placeholder
 * pages (src/app/pages/*) that render the route name; feature milestones
 * replace the lazy targets without touching the map.
 *
 * Both top-level routes declare a `HydrateFallback`: a data router renders it
 * while the first matched route is still resolving, and with every screen
 * behind `lazy` that state is reached on every entry. Without one React Router
 * renders nothing and warns "No `HydrateFallback` element provided" on each
 * navigation.
 *
 * The words of an address are in English, whatever the language of the reader.
 */
export const router = createBrowserRouter([
  {
    element: <AuthLayout />,
    HydrateFallback: RouteFallback,
    children: [
      {
        path: '/operations/runtime',
        lazy: async () => ({
          Component: (await import('@/features/operations/ProcessActivityPage'))
            .ProcessActivityPage,
        }),
      },
      {
        path: '/demo',
        lazy: async () => ({ Component: (await import('@/features/demo/DemoPage')).DemoPage }),
      },
      {
        path: '/login',
        lazy: async () => ({ Component: (await import('@/features/auth/LoginPage')).LoginPage }),
      },
      {
        path: '/register',
        lazy: async () => ({
          Component: (await import('@/features/auth/RegisterPage')).RegisterPage,
        }),
      },
      {
        path: '/forgot-password',
        lazy: async () => ({
          Component: (await import('@/features/auth/ForgotPasswordPage')).ForgotPasswordPage,
        }),
      },
      {
        path: '/reset-password',
        lazy: async () => ({
          Component: (await import('@/features/auth/ResetPasswordPage')).ResetPasswordPage,
        }),
      },
      {
        // Landing page for an invitation email. PUBLIC on purpose: the
        // invitee usually has no account yet, so it cannot sit behind
        // RequireAuth. It reads the session itself to offer the one-click
        // path when the signed-in address matches.
        path: '/invitations/:token',
        lazy: async () => ({
          Component: (await import('@/features/organization/pages/AcceptInvitationPage'))
            .AcceptInvitationPage,
        }),
      },
      {
        // Somebody without an account here connects their accounts of other services.
        path: '/connect-account/:token',
        lazy: async () => ({
          Component: (await import('@/features/connectors/InvitedPage')).InvitedPage,
        }),
      },
      { path: '/esqueci-senha', element: <Moved to="/forgot-password" /> },
      { path: '/redefinir-senha', element: <Moved to="/reset-password" /> },
      { path: '/convite/:token', element: <Moved to="/invitations" /> },
      {
        // OIDC hand-off. Also public: the browser arrives here holding the
        // token in the URL fragment, before any session exists.
        path: '/sso/callback',
        lazy: async () => ({
          Component: (await import('@/features/auth/SsoCallbackPage')).SsoCallbackPage,
        }),
      },
    ],
  },
  {
    // Where a service sends the browser back to. It is written in the app of each customer at
    // that service, so it cannot change. Who comes back may be a member, or have a link.
    path: '/connectors/callback',
    element: <WithLinkOrMember />,
    HydrateFallback: RouteFallback,
    children: [
      {
        element: <RequireAuth />,
        children: [
          {
            element: (
              <OrganizationGate>
                <AuthLayout />
              </OrganizationGate>
            ),
            children: [
              {
                index: true,
                lazy: async () => ({
                  Component: (await import('@/features/connectors/CallbackPage')).CallbackPage,
                }),
              },
            ],
          },
        ],
      },
    ],
  },
  {
    element: <RequireAuth />,
    HydrateFallback: RouteFallback,
    children: [
      {
        element: (
          <OrganizationGate>
            <AuthLayout />
          </OrganizationGate>
        ),
        children: [
          {
            path: '/connect',
            lazy: async () => ({
              Component: (await import('@/features/mcp/ConnectProgramPage')).ConnectProgramPage,
            }),
          },
        ],
      },
      {
        // The whole screen, without the menus of the studio.
        path: '/tv',
        lazy: async () => {
          const { TvPage } = await import('@/features/tv/TvPage');
          return {
            element: (
              <OrganizationGate>
                <TvPage />
              </OrganizationGate>
            ),
          };
        },
      },
      {
        element: (
          <OrganizationGate>
            <StudioLayout />
          </OrganizationGate>
        ),
        children: [
          { path: '/', element: <StartPage /> },
          {
            path: '/operations',
            lazy: async () => ({
              Component: (await import('@/features/operations/OperationsPage')).OperationsPage,
            }),
          },
          {
            path: '/operations/details',
            lazy: async () => ({
              Component: (await import('@/features/operations/OperationalDiagnosticsPage'))
                .OperationalDiagnosticsPage,
            }),
          },
          {
            path: '/operations/content',
            lazy: async () => ({
              Component: (await import('@/features/operations/center/ContentHealthPage'))
                .ContentHealthPage,
            }),
          },
          {
            path: '/operations/work',
            lazy: async () => ({
              Component: (await import('@/features/operations/center/BackgroundWorkPage'))
                .BackgroundWorkPage,
            }),
          },
          {
            path: '/search',
            lazy: async () => ({
              Component: (await import('@/features/search/SearchPage')).SearchPage,
            }),
          },

          {
            path: '/home',
            lazy: async () => ({ Component: (await import('@/app/pages/home')).HomePage }),
          },
          {
            path: '/collections/:ulid?',
            lazy: async () => ({
              Component: (await import('@/features/collections/pages/CollectionsPage'))
                .CollectionsPage,
            }),
          },
          {
            path: '/dashboards',
            lazy: async () => ({
              Component: (await import('@/app/pages/dashboards')).DashboardListPage,
            }),
          },
          {
            path: '/dashboards/:ulid',
            lazy: async () => ({
              Component: (await import('@/app/pages/dashboards')).DashboardViewPage,
            }),
          },
          {
            path: '/dashboards/:ulid/edit',
            lazy: async () => ({
              Component: (await import('@/app/pages/dashboards')).DashboardEditPage,
            }),
          },
          {
            path: '/dashboards/:ulid/versions',
            lazy: async () => ({
              Component: (await import('@/app/pages/dashboards')).DashboardVersionsPage,
            }),
          },
          {
            path: '/customers',
            lazy: async () => ({
              Component: (await import('@/features/customers/CustomersPage')).CustomersPage,
            }),
          },
          {
            path: '/customers/overview',
            lazy: async () => ({
              Component: (await import('@/features/customers/OverviewPage')).OverviewPage,
            }),
          },
          {
            path: '/customers/templates',
            lazy: async () => ({
              Component: (await import('@/features/templates/TemplatesPage')).TemplatesPage,
            }),
          },
          {
            path: '/customers/templates/:ulid',
            lazy: async () => ({
              Component: (await import('@/features/templates/TemplatePage')).TemplatePage,
            }),
          },
          {
            path: '/customers/:ulid',
            lazy: async () => ({
              Component: (await import('@/features/customers/CustomerPage')).CustomerPage,
            }),
          },
          {
            path: '/widgets',
            lazy: async () => ({ Component: (await import('@/app/pages/widgets')).WidgetListPage }),
          },

          {
            path: '/widgets/:ulid/edit',
            lazy: async () => ({ Component: (await import('@/app/pages/widgets')).WidgetEditPage }),
          },
          {
            path: '/widgets/:ulid',
            lazy: async () => ({
              Component: (await import('@/features/widgets/pages/WidgetViewPage')).WidgetViewPage,
            }),
          },

          {
            // "Explorar dados": the data browser. The selected table rides in
            // ?datasource=&table= rather than the path, because table names
            // legitimately contain characters a path segment does not survive.
            path: '/browse',
            lazy: async () => ({
              Component: (await import('@/features/browse/pages/BrowsePage')).BrowsePage,
            }),
          },
          {
            path: '/data',
            lazy: async () => ({
              Component: (await import('@/features/data/DataPage')).DataPage,
            }),
          },
          {
            path: '/dictionary',
            lazy: async () => ({
              Component: (await import('@/features/browse/DictionaryPage')).DictionaryPage,
            }),
          },
          {
            path: '/library',
            lazy: async () => ({
              Component: (await import('@/features/metrics/LibraryPage')).LibraryPage,
            }),
          },
          {
            path: '/metrics',
            lazy: async () => ({
              Component: (await import('@/features/metrics/MetricsPage')).MetricsPage,
            }),
          },
          {
            path: '/metrics/compare',
            lazy: async () => ({
              Component: (await import('@/features/metrics/ComparePage')).ComparePage,
            }),
          },
          {
            path: '/metrics/:dataset/:metric',
            lazy: async () => ({
              Component: (await import('@/features/metrics/MetricPage')).MetricPage,
            }),
          },
          {
            path: '/models',
            lazy: async () => ({ Component: (await import('@/app/pages/models')).ModelListPage }),
          },
          {
            path: '/models/new',
            lazy: async () => ({ Component: (await import('@/app/pages/models')).ModelNewPage }),
          },
          {
            path: '/models/:ulid',
            lazy: async () => ({ Component: (await import('@/app/pages/models')).ModelViewPage }),
          },
          {
            path: '/studies',
            lazy: async () => ({
              Component: (await import('@/features/studies/StudiesPage')).StudiesPage,
            }),
          },
          {
            path: '/studies/:ulid',
            lazy: async () => ({
              Component: (await import('@/features/studies/StudyPage')).StudyPage,
            }),
          },
          {
            path: '/glossary',
            lazy: async () => ({
              Component: (await import('@/features/glossary/GlossaryPage')).GlossaryPage,
            }),
          },
          {
            path: '/goals',
            lazy: async () => ({
              Component: (await import('@/features/goals/GoalsPage')).GoalsPage,
            }),
          },
          {
            path: '/goals/:ulid',
            lazy: async () => ({
              Component: (await import('@/features/goals/GoalPage')).GoalPage,
            }),
          },
          {
            path: '/connections',
            lazy: async () => ({
              Component: (await import('@/app/pages/connections')).ConnectionListPage,
            }),
          },
          {
            path: '/connections/new',
            lazy: async () => ({
              Component: (await import('@/app/pages/connections')).ConnectionNewPage,
            }),
          },
          {
            path: '/connections/sent',
            lazy: async () => ({
              Component: (await import('@/features/uploads/pages/SentTablesPage')).SentTablesPage,
            }),
          },
          {
            path: '/connections/:ulid',
            lazy: async () => ({
              Component: (await import('@/app/pages/connections')).ConnectionViewPage,
            }),
          },
          {
            path: '/connectors',
            lazy: async () => ({
              Component: (await import('@/features/connectors/AccountsPage')).AccountsPage,
            }),
          },
          {
            // Timelines & events — the commentary layer on time charts. A
            // Portuguese path like every other user-facing destination.
            path: '/timelines',
            lazy: async () => ({
              Component: (await import('@/features/timelines/pages/TimelinesPage')).TimelinesPage,
            }),
          },
          {
            path: '/tools',
            lazy: async () => ({
              Component: (await import('@/features/calculators/ToolsPage')).ToolsPage,
            }),
          },
          {
            // Trash. A Portuguese path because it is a destination users type
            // and bookmark, like the rest of the studio's user-facing routes.
            path: '/trash',
            lazy: async () => ({
              Component: (await import('@/features/trash/pages/TrashPage')).TrashPage,
            }),
          },
          {
            // Lineage map. Lazy like every other screen, and its SVG canvas
            // is split again inside the page — the studio's main chunk never
            // carries any of it.
            path: '/lineage',
            lazy: async () => ({
              Component: (await import('@/features/lineage/pages/LineagePage')).LineagePage,
            }),
          },

          {
            // Ad-hoc exploration, for readers too: the whole question rides in ?q=, so the
            // route itself carries no params.
            path: '/explore',
            lazy: async () => ({
              Component: (await import('@/features/explore/pages/ExplorePage')).ExplorePage,
            }),
          },
          {
            path: '/settings/*',
            lazy: async () => ({ Component: (await import('@/app/pages/settings')).SettingsPage }),
          },
          {
            element: <RequireEditor />,
            children: [
              {
                path: '/kits',
                lazy: async () => ({
                  Component: (await import('@/features/business-kits/BusinessKitsPage'))
                    .BusinessKitsPage,
                }),
              },
              {
                path: '/posts',
                lazy: async () => ({
                  Component: (await import('@/features/posts/PostsPage')).PostsPage,
                }),
              },
              {
                path: '/posts/new',
                lazy: async () => ({
                  Component: (await import('@/features/posts/PostPage')).PostPage,
                }),
              },
              {
                path: '/posts/accounts',
                lazy: async () => ({
                  Component: (await import('@/features/posts/PostAccountsPage')).PostAccountsPage,
                }),
              },
              {
                // Written in the app of each organization at the networks, so it cannot change.
                path: '/posts/callback',
                lazy: async () => ({
                  Component: (await import('@/features/posts/PostsCallbackPage')).PostsCallbackPage,
                }),
              },
              {
                path: '/posts/:ulid',
                lazy: async () => ({
                  Component: (await import('@/features/posts/PostPage')).PostPage,
                }),
              },
              {
                path: '/posts/:ulid/boost/:place',
                lazy: async () => ({
                  Component: (await import('@/features/ads/BoostPage')).BoostPage,
                }),
              },
              {
                path: '/campaigns',
                lazy: async () => ({
                  Component: (await import('@/features/ads/AdsPage')).AdsPage,
                }),
              },
              {
                path: '/campaigns/new',
                lazy: async () => ({
                  Component: (await import('@/features/ads/NewAdChangePage')).NewAdChangePage,
                }),
              },
              {
                path: '/campaigns/accounts',
                lazy: async () => ({
                  Component: (await import('@/features/ads/AdAccountsPage')).AdAccountsPage,
                }),
              },
              {
                path: '/campaigns/:ulid',
                lazy: async () => ({
                  Component: (await import('@/features/ads/AdChangePage')).AdChangePage,
                }),
              },
              {
                path: '/connectors/:ulid/health',
                lazy: async () => ({
                  Component: (await import('@/features/connectors/HealthPage')).HealthPage,
                }),
              },
              {
                path: '/connectors/new',
                lazy: async () => ({
                  Component: (await import('@/features/connectors/NewAccountPage')).NewAccountPage,
                }),
              },
              {
                path: '/models/:ulid/versions',
                lazy: async () => ({
                  Component: (await import('@/features/history/HistoryPage')).ModelHistoryPage,
                }),
              },
              {
                path: '/models/:ulid/tests',
                lazy: async () => ({
                  Component: (await import('@/features/data-tests/ModelTestsPage')).ModelTestsPage,
                }),
              },
              {
                path: '/widgets/:ulid/versions',
                lazy: async () => ({
                  Component: (await import('@/features/history/HistoryPage')).WidgetHistoryPage,
                }),
              },
              {
                path: '/lake',
                lazy: async () => ({
                  Component: (await import('@/features/lake/pages/LakePage')).LakePage,
                }),
              },
              {
                path: '/lake/new',
                lazy: async () => ({
                  Component: (await import('@/features/lake/pages/NewLakePage')).NewLakePage,
                }),
              },
              {
                path: '/lake/people',
                lazy: async () => ({
                  Component: (await import('@/features/lake/pages/ErasePersonPage'))
                    .ErasePersonPage,
                }),
              },
              {
                path: '/lake/plans/:ulid',
                lazy: async () => ({
                  Component: (await import('@/features/lake/pages/LakePlanPage')).LakePlanPage,
                }),
              },
              {
                path: '/lake/transform-plans/:ulid',
                lazy: async () => ({
                  Component: (await import('@/features/transforms/pages/TransformPlanPage'))
                    .TransformPlanPage,
                }),
              },
              {
                path: '/lake/:ulid',
                lazy: async () => ({
                  Component: (await import('@/features/lake/pages/LakeTablePage')).LakeTablePage,
                }),
              },
              {
                path: '/lake/:ulid/edit',
                lazy: async () => ({
                  Component: (await import('@/features/lake/pages/EditLakeTablePage'))
                    .EditLakeTablePage,
                }),
              },
              {
                path: '/transforms',
                lazy: async () => ({
                  Component: (await import('@/features/transforms/pages/TransformsPage'))
                    .TransformsPage,
                }),
              },
              {
                path: '/transforms/new',
                lazy: async () => ({
                  Component: (await import('@/features/transforms/pages/TransformFormPage'))
                    .NewTransformPage,
                }),
              },
              {
                path: '/transforms/:ulid',
                lazy: async () => ({
                  Component: (await import('@/features/transforms/pages/TransformPage'))
                    .TransformPage,
                }),
              },
              {
                path: '/transforms/:ulid/inspect',
                lazy: async () => ({
                  Component: (await import('@/features/transforms/pages/InspectPage')).InspectPage,
                }),
              },
              {
                path: '/transforms/:ulid/edit',
                lazy: async () => ({
                  Component: (await import('@/features/transforms/pages/TransformFormPage'))
                    .EditTransformPage,
                }),
              },
              {
                path: '/widgets/new',
                lazy: async () => ({
                  Component: (await import('@/app/pages/widgets')).WidgetNewPage,
                }),
              },
              {
                // First-run setup, reachable for good from the help menu: the
                // flow is a checklist you can come back to, not a one-shot wizard.
                path: '/getting-started',
                lazy: async () => ({
                  Component: (await import('@/features/onboarding/pages/SetupPage')).SetupPage,
                }),
              },
            ],
          },
          {
            path: '*',
            lazy: async () => ({ Component: (await import('@/app/pages/not-found')).NotFoundPage }),
          },
        ],
      },
    ],
  },
]);
