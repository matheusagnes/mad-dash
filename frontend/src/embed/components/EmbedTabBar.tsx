// Read-only tab bar for the embed. Switching only — the iframe is a viewer,
// so there is no add/rename/reorder here at all.
//
// Renders nothing when the snapshot declares no tab (`tabs: []`, which every
// pre-tabs snapshot does): the host's iframe must not gain a chrome row
// because the studio grew a feature.
import { TabGlyph } from '@/shared/icons/TabGlyph';
import type { EmbedTab } from '../types';

interface Props {
  tabs: EmbedTab[];
  activeTabId: string | null;
  onSelect: (tabId: string) => void;
}

export function EmbedTabBar({ tabs, activeTabId, onSelect }: Props) {
  if (tabs.length === 0) return null;

  return (
    <div className="etabs" role="tablist">
      {tabs.map((tab, index) => (
        <button
          key={tab.id}
          type="button"
          role="tab"
          aria-selected={tab.id === activeTabId}
          className={tab.id === activeTabId ? 'etab etab-on' : 'etab'}
          onClick={() => onSelect(tab.id)}
        >
          <TabGlyph name={tab.icon} size={14} />
          {tab.title.trim() === '' ? `#${index + 1}` : tab.title}
        </button>
      ))}
    </div>
  );
}
