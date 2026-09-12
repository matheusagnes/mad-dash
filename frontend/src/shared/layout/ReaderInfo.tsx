import { useTranslation } from 'react-i18next';
import type { Block } from '../blocks/types';
import { readerInfoText, readerNotes, readerUnits } from './reader-info';
import './reader-info.css';

export function ReaderInfo({
  block,
  notes,
  expanded = false,
}: {
  block: Block;
  notes: unknown;
  expanded?: boolean;
}) {
  const { i18n } = useTranslation();
  const locale = i18n.resolvedLanguage || i18n.language || 'en';
  const text = readerInfoText(locale);
  const declared = readerNotes(notes);
  const units = readerUnits(block, locale);
  return (
    <details className="reader-info" open={expanded || undefined}>
      <summary>{text.title}</summary>
      <div className="reader-info-body">
        <dl>
          <dt>{text.definition}</dt>
          <dd>{declared.definition || text.missingDefinition}</dd>
          <dt>{text.source}</dt>
          <dd>{declared.source || text.missingSource}</dd>
          <dt>{text.units}</dt>
          <dd>
            <ul>
              {units.map((row, i) => (
                <li key={i}>
                  <strong>{row.label}</strong>: {row.unit}
                </li>
              ))}
            </ul>
          </dd>
        </dl>
        <p>{text.unitsHint}</p>
      </div>
    </details>
  );
}
