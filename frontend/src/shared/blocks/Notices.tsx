import type { Notice } from './types';
import { Icon } from './Icon';
import { noticeText } from './texts';

/** What the chart left out. Without it, a total that does not match has no explanation. */
export function Notices({ items }: { items?: Notice[] }) {
  const texts = (items ?? []).flatMap((notice) => noticeText(notice) ?? []);
  if (texts.length === 0) return null;
  return (
    <ul className="block-notices">
      {texts.map((text) => (
        <li key={text}>
          <Icon name="info" size={12} /> {text}
        </li>
      ))}
    </ul>
  );
}
