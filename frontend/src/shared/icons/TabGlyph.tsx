/**
 * Renders one allowed tab icon from TAB_ICON_PATHS.
 *
 * Deliberately className-free: the embed and public entries are Tailwind-free
 * zones policed by scripts/check-shared-css.mjs, and this component is shared
 * by all three surfaces. Size and color come from props / currentColor.
 */
import { TAB_ICON_PATHS, isTabIcon } from './tab-icons';

export function TabGlyph({ name, size = 14 }: { name?: string; size?: number }) {
  if (!isTabIcon(name)) return null;

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {TAB_ICON_PATHS[name].map((d) => (
        <path key={d} d={d} />
      ))}
    </svg>
  );
}
