import { useCallback, useEffect, useRef, useState } from 'react';
import {
  type AskChoices,
  type Choices,
  dependents,
  type FilterLike,
  type FilterValues,
  follow,
  parentsOf,
  valueIn,
} from './filters';

interface Form {
  defs: FilterLike[];
  /** What the cards show now. */
  values: FilterValues;
  /** The person applies the changes with a button. */
  manual: boolean;
  ask: AskChoices;
  /** Sets every changed value at once. */
  onApply: (changes: FilterValues) => void;
}

/** The filters that somebody is choosing, which may not be the applied ones yet. */
export function useFilterForm({ defs, values, manual, ask, onApply }: Form) {
  const [picked, setPicked] = useState<FilterValues>({});
  const [checking, setChecking] = useState(false);
  const last = useRef({ run: 0, picked: {} as FilterValues });
  const settled = useRef('');

  const settle = (changes: FilterValues) => {
    setChecking(false);
    if (manual) {
      last.current.picked = changes;
      setPicked(changes);
      return;
    }
    last.current.picked = {};
    setPicked({});
    settled.current = JSON.stringify({ ...values, ...changes });
    onApply(changes);
  };

  const change = (key: string, value: string) => {
    const changes = { ...last.current.picked, [key]: value };
    const run = (last.current.run += 1);
    if (dependents(defs, { ...values, ...changes }, Object.keys(changes)).length === 0) {
      settle(changes);
      return;
    }
    last.current.picked = changes;
    setPicked(changes);
    setChecking(true);
    // What nobody could check goes away: a wrong city would only give empty cards.
    const checked: AskChoices = (...asked) =>
      ask(...asked).catch(() => ({ values: [], truncated: false }));
    void follow(defs, values, changes, checked).then((all) => {
      if (last.current.run === run) settle(all);
    });
  };

  const undo = () => {
    last.current = { run: last.current.run + 1, picked: {} };
    setPicked({});
    setChecking(false);
  };

  const apply = () => {
    settled.current = JSON.stringify({ ...values, ...picked });
    onApply(picked);
    undo();
  };

  // Values also come from a click on a chart, from a link and from the last visit.
  useEffect(() => {
    const key = JSON.stringify(values);
    if (settled.current === key) return;
    settled.current = key;
    if (dependents(defs, values, Object.keys(values)).length === 0) return;
    let isCurrent = true;
    let isDone = false;
    follow(defs, values, {}, ask, Object.keys(values)).then(
      (gone) => {
        isDone = true;
        if (isCurrent && Object.keys(gone).length > 0) onApply(gone);
      },
      () => {
        isDone = true; // the cards say what is wrong
      },
    );
    return () => {
      isCurrent = false;
      if (!isDone) settled.current = '';
    };
  }, [defs, values, ask, onApply]);

  const waiting = defs.filter(
    (def) => picked[def.key] !== undefined && picked[def.key] !== valueIn(values, def),
  ).length;

  return { values: { ...values, ...picked }, change, apply, undo, waiting, checking };
}

/** The options of a filter that come from the data, for the values of the others. */
export function useChoices(def: FilterLike, values: FilterValues, ask: AskChoices) {
  const [search, setSearch] = useState('');
  const [tries, setTries] = useState(0);
  const filters = JSON.stringify(
    Object.fromEntries(
      parentsOf(def).flatMap((key) => (key in values ? [[key, values[key]]] : [])),
    ),
  );
  const asked = JSON.stringify([filters, search, tries]);
  const [found, setFound] = useState<{ asked: string; choices?: Choices }>();

  useEffect(() => {
    let isCurrent = true;
    const wait = setTimeout(
      () => {
        ask(def.key, { filters: JSON.parse(filters) as FilterValues, search }).then(
          (choices) => isCurrent && setFound({ asked, choices }),
          () => isCurrent && setFound({ asked }),
        );
      },
      search === '' ? 0 : 300,
    );
    return () => {
      isCurrent = false;
      clearTimeout(wait);
    };
  }, [ask, def.key, filters, search, asked]);

  const loading = found?.asked !== asked;
  return {
    choices: found?.choices,
    loading,
    failed: !loading && found?.choices === undefined,
    search,
    setSearch,
    retry: useCallback(() => setTries((n) => n + 1), []),
  };
}
