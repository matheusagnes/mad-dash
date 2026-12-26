import type { CSSProperties } from 'react';
import type { BlockFormat, GanttBlock, GanttTask } from './types';
import { categoryColor } from './category-color';
import { dataActionLabel } from './accessibility';
import { formatDate } from './format';
import { blockTexts } from './texts';

const DAY = 86_400_000;
const at = (day: string) => Date.parse(`${day}T00:00:00Z`);

/** Days, weeks, months or years to draw a line at: as many as there is room to write. */
function marks(from: string, to: string): Array<{ day: string; style: BlockFormat['date'] }> {
  const days = (at(to) - at(from)) / DAY + 1;
  const months = days / 30.4;
  const out: Array<{ day: string; style: BlockFormat['date'] }> = [];
  const date = new Date(at(from));
  if (months >= 3) {
    const step = [1, 2, 3, 6, 12, 24, 60, 120].find((n) => months / n <= 6) ?? 240;
    date.setUTCDate(1);
    date.setUTCMonth(step >= 12 ? 0 : Math.floor(date.getUTCMonth() / step) * step);
    for (; date.getTime() <= at(to); date.setUTCMonth(date.getUTCMonth() + step)) {
      out.push({ day: date.toISOString().slice(0, 10), style: step >= 12 ? 'year' : 'month' });
    }
  } else {
    const step = Math.max(1, Math.ceil(days / 6));
    for (; date.getTime() <= at(to); date.setUTCDate(date.getUTCDate() + step)) {
      out.push({ day: date.toISOString().slice(0, 10), style: 'day_month' });
    }
  }
  return out.filter(({ day }) => day >= from);
}

/** What happens from one day to another. The last day of a task is part of it. */
export function Gantt({
  block,
  onTaskClick,
}: {
  block: GanttBlock;
  onTaskClick?: (index: number) => void;
}) {
  const start = at(block.from);
  const width = at(block.to) + DAY - start;
  const place = (time: number) => `${((time - start) / width) * 100}%`;
  const texts = blockTexts();
  const written = (day: string) => formatDate(day, 'medium') ?? day;
  const span = (task: GanttTask) =>
    `${written(task.start)} – ${task.end ? written(task.end) : texts.openEnd}`;
  const lines = marks(block.from, block.to);
  const groups = [
    ...new Map(
      block.tasks.flatMap((task) =>
        task.group ? [[task.group, task.color ?? categoryColor(task.group)] as const] : [],
      ),
    ),
  ];
  return (
    <div className="block-gantt block">
      <div className="block-head">
        <span className="block-title">{block.title}</span>
      </div>
      {groups.length > 0 && (
        <ul className="gantt-groups">
          {groups.map(([group, color]) => (
            <li key={group}>
              <span aria-hidden="true" style={{ background: color }} /> {group}
            </li>
          ))}
        </ul>
      )}
      <div className="gantt-scroll" tabIndex={0} role="region" aria-label={block.title}>
        <div className="gantt">
          <div className="gantt-head" aria-hidden="true">
            {lines.map(({ day, style }) => (
              <span key={day} style={{ left: place(at(day)) }}>
                {formatDate(day, style ?? 'short')}
              </span>
            ))}
          </div>
          <ul className="gantt-tasks">
            {block.tasks.map((task, i) => {
              const end = task.end ? at(task.end) + DAY : start + width;
              const color = task.color ?? categoryColor(task.group ?? task.label);
              const text = [task.label, task.group, span(task)].filter(Boolean).join(' · ');
              const bar = {
                className: `gantt-bar${task.end ? '' : ' gantt-open'}`,
                title: text,
                style: {
                  left: place(at(task.start)),
                  width: place(start + end - at(task.start)),
                  '--gantt-color': color,
                } as CSSProperties,
              };
              return (
                <li key={i}>
                  <span className="gantt-label" title={task.label}>
                    {task.label}
                  </span>
                  <span className="gantt-track">
                    {lines.map(({ day }) => (
                      <i key={day} style={{ left: place(at(day)) }} />
                    ))}
                    {task.k && onTaskClick ? (
                      <button
                        type="button"
                        {...bar}
                        aria-label={dataActionLabel([text])}
                        onClick={() => onTaskClick(i)}
                      />
                    ) : (
                      <span {...bar} role="img" aria-label={span(task)} />
                    )}
                  </span>
                </li>
              );
            })}
          </ul>
        </div>
      </div>
    </div>
  );
}
