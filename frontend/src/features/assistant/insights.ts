/**
 * Auto-insights ("Analisar com IA") — the 1-click analysis entry points.
 *
 * There is no second agent behind this: every button composes a structured
 * prompt and hands it to the SAME Studio assistant through `sendAuto`, which
 * opens the dock and dispatches the turn. The agent's system prompt carries an
 * "Insight dashboards" section telling it how to answer one of these (preview
 * before persisting, ≤6 widgets, sane 12-column grid, bullet summary at the
 * end), so the templates here stay short and only supply the SUBJECT.
 *
 * The templates live in the locale bundles: the assistant mirrors the user's
 * language, so an English-locale user asking for an analysis should get the
 * question — and therefore the answer — in English.
 */
import { useTranslation } from 'react-i18next';
import type { ChatContext } from './api';
import { useChatStore } from './chat-store';

/** The route is read from the browser: these buttons live all over the app. */
function currentRoute(): string {
  return typeof window === 'undefined' ? '' : window.location.pathname;
}

export interface InsightActions {
  /** True while a turn is streaming — every trigger must be disabled. */
  busy: boolean;
  /** Dataset builder header / model card: analyse one semantic model. */
  analyzeDataset: (dataset: { ulid: string; name: string }) => void;
  /** Schema explorer: analyse one raw table, creating a model first if needed. */
  analyzeTable: (table: { name: string; datasourceUlid: string; datasourceName: string }) => void;
  /** Dashboards empty state: pick a subject and build the first dashboard. */
  analyzeForFirstDashboard: () => void;
}

export function useInsightActions(): InsightActions {
  const { t } = useTranslation('assistant');
  const sendAuto = useChatStore((state) => state.sendAuto);
  const busy = useChatStore((state) => state.streaming);

  const dispatch = (prompt: string, context: ChatContext): void => {
    void sendAuto(prompt, context);
  };

  return {
    busy,
    analyzeDataset: (dataset) =>
      dispatch(t('insights.prompts.dataset', { name: dataset.name, ulid: dataset.ulid }), {
        route: currentRoute(),
        datasetUlid: dataset.ulid,
      }),
    analyzeTable: (table) =>
      dispatch(
        t('insights.prompts.table', {
          table: table.name,
          datasource: table.datasourceName,
          ulid: table.datasourceUlid,
        }),
        { route: currentRoute() },
      ),
    analyzeForFirstDashboard: () =>
      dispatch(t('insights.prompts.firstDashboard'), { route: currentRoute() }),
  };
}
