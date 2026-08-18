/**
 * The lucide glyph behind a timeline's `icon` name.
 *
 * The NAMES are the contract (they travel in the block payload and are stored
 * on the row); which library draws them is a studio detail. `shared/blocks`
 * deliberately does not import lucide — the embed bundle must not grow an icon
 * set for eight marker glyphs — so the chart card shows the timeline's COLOR
 * and this component is studio-only.
 */
import {
  Bell,
  Calendar,
  Flag,
  Rocket,
  ShoppingCart,
  Star,
  TriangleAlert,
  Wrench,
  type LucideIcon,
} from 'lucide-react';

const GLYPHS: Record<string, LucideIcon> = {
  flag: Flag,
  rocket: Rocket,
  alert: TriangleAlert,
  star: Star,
  bell: Bell,
  cart: ShoppingCart,
  wrench: Wrench,
  calendar: Calendar,
};

export function TimelineGlyph({
  icon,
  className,
  color,
}: {
  icon: string | null | undefined;
  className?: string;
  color?: string;
}) {
  const Glyph = GLYPHS[icon ?? 'flag'] ?? Flag;
  return <Glyph className={className} style={color ? { color } : undefined} aria-hidden="true" />;
}
