/** What a click on a point opens. It has only what the server says that the reader may do. */
import { type KeyboardEvent, type RefObject, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useAnchoredPopover, useDismiss } from '../layout/useAnchoredPopover';
import type { Step } from '../table/reading';
import { type Group, groupName, onlyAt, type Point, type PointsMeta, WHOLE } from './points';
import './points.css';

export interface Extra {
  label: string;
  run: () => void;
}

/** More: it leads to another list, and not away. */
type Item = Extra & { more?: boolean };

interface Props {
  /** Where the menu opens next to. */
  at: RefObject<Pick<HTMLElement, 'getBoundingClientRect'>>;
  /** What has the focus after it. */
  from: RefObject<HTMLElement | null>;
  points: PointsMeta;
  /** Null until the reader chooses one of the list. */
  point: Point | null;
  list: Point[];
  onStep: (step: Step) => void;
  /** What the dashboard would be filtered by, or undefined for nothing. */
  onFilter?: (point: Point) => (() => void) | undefined;
  onXray?: (point: Point) => void;
  onExplore?: (point: Point) => void;
  extras: Extra[];
  onClose: () => void;
}

/** More than these are found by typing. */
const MANY = 8;

export function PointMenu({
  at,
  from,
  points,
  point: clicked,
  list,
  onStep,
  onFilter,
  onXray,
  onExplore,
  extras,
  onClose,
}: Props) {
  const [chosen, choose] = useState(clicked);
  const [wanted, setView] = useState<'main' | 'by' | 'rest' | 'list'>('main');
  const point = chosen ?? (points.parts ? WHOLE : null);
  const view = point === null ? 'list' : wanted;
  const { t } = useTranslation('points');
  const panel = useAnchoredPopover(at);
  const [typed, type] = useState('');
  const title = point?.label || t('whole');
  const options = useRef<HTMLUListElement>(null);
  const isFirst = useRef(true);
  useEffect(() => {
    // The button that had the focus is gone with the list that it was in.
    if (!isFirst.current) options.current?.querySelector('button')?.focus();
    isFirst.current = false;
  }, [view, point]);
  useDismiss(true, panel, from, onClose);

  const show = (next: typeof view) => {
    type('');
    setView(next);
  };
  const done = (run: () => void) => () => {
    onClose();
    from.current?.focus({ preventScroll: true });
    run();
  };
  const step = (next: Omit<Step, 'title'>, did: string) =>
    done(() => onStep({ ...next, title: point?.label ? `${title} · ${did}` : did }));
  const named = ({ label, bucket }: Group) => groupName(t, label, bucket);
  const move = (event: KeyboardEvent) => {
    const by = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (!by) return;
    const all = Array.from(panel.current?.querySelectorAll<HTMLElement>('button, input') ?? []);
    const now = all.indexOf(document.activeElement as HTMLElement);
    event.preventDefault();
    all[(now + by + all.length) % all.length]?.focus();
  };
  const found = <T,>(all: T[], name: (one: T) => string) =>
    all.filter((one) => name(one).toLocaleLowerCase().includes(typed.trim().toLocaleLowerCase()));

  const actions = (of: Point): Item[] => {
    const metric = of.at['#'];
    const records = (points.records ?? []).filter((one) => !metric || one.metric === metric);
    const filter = onFilter?.(of);
    const { level } = points;
    const isPlaced = of.label !== '';
    return [
      ...(filter ? [{ label: t('filter'), run: done(filter) }] : []),
      ...records.map(({ metric: name, label }) => ({
        label: records.length > 1 ? t('recordsOf', { metric: label }) : t('records'),
        run: step({ at: { ...of.at, '#': name }, records: name }, t('didRecords')),
      })),
      ...points.groups.flatMap(({ zoom, field }, place) =>
        zoom &&
        field &&
        of.at[`@${place}`] !== null &&
        (of.at[`@${place}`] !== undefined || points.parts)
          ? [
              {
                label: t('zoom', { period: t(`period.${zoom}`) }),
                run: step(
                  { at: onlyAt(of, place, points), by: { field, bucket: zoom } },
                  t('didBy', { group: t(`period.${zoom}`) }),
                ),
              },
            ]
          : [],
      ),
      ...(level
        ? [
            {
              label: t('down', { group: named(level) }),
              run: step({ at: of.at, by: asked(level) }, t('didBy', { group: named(level) })),
            },
          ]
        : []),
      ...(points.by?.length ? [{ label: t('by'), run: () => show('by'), more: true }] : []),
      ...(points.rest && isPlaced
        ? [{ label: t('rest'), run: () => show('rest'), more: true }]
        : []),
      ...(onXray && points.rest && isPlaced
        ? [{ label: t('xray'), run: done(() => onXray(of)) }]
        : []),
      ...(onExplore && points.explore
        ? [{ label: t('explore'), run: done(() => onExplore(of)) }]
        : []),
      ...extras.map(({ label, run }) => ({ label, run: done(run) })),
      ...(list.length > 0 ? [{ label: t('choose'), run: () => show('list'), more: true }] : []),
    ];
  };

  const items: Item[] =
    view === 'list'
      ? found(list, (one) => one.label).map((one) => ({
          label: one.label,
          run: () => {
            choose(one);
            show('main');
          },
        }))
      : view === 'main'
        ? actions(point!)
        : found(points.by ?? [], named).map((group) => ({
            label: named(group),
            run: step(
              view === 'by'
                ? { at: point!.at, by: asked(group) }
                : { at: point!.at, rest: asked(group) },
              t(view === 'by' ? 'didBy' : 'didRest', { group: named(group) }),
            ),
          }));
  const all = view === 'list' ? list.length : view === 'main' ? 0 : (points.by?.length ?? 0);

  return (
    <div
      ref={panel}
      popover="manual"
      role="dialog"
      aria-label={view === 'list' ? t('choose') : t('menu', { point: title })}
      className="pt-menu"
      onKeyDown={move}
    >
      <div className="pt-title">
        {view !== 'main' && point && (
          <button
            type="button"
            className="pt-back"
            aria-label={t('back')}
            onClick={() => show('main')}
          >
            ‹
          </button>
        )}
        <span>{view === 'list' ? t('choose') : title}</span>
      </div>
      {all > MANY && (
        <input
          className="pt-search"
          aria-label={t('search')}
          placeholder={t('search')}
          value={typed}
          onChange={(event) => type(event.target.value)}
        />
      )}
      {items.length === 0 && <p className="pt-none">{t('none')}</p>}
      <ul ref={options}>
        {items.map((item, index) => (
          <li key={index}>
            <button type="button" className="pt-item" onClick={item.run}>
              <span>{item.label}</span>
              {item.more && <span aria-hidden="true">›</span>}
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

const asked = ({ field, bucket }: Group) => ({ field, ...(bucket ? { bucket } : {}) });
