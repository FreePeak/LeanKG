import { useCallback, useEffect, useState } from 'react';

interface State<T> { data?: T; scope: string; key?: string; error?: Error }

/** Data is only ever shown for the scope (the project) it was loaded for. */
export function visibleData<T>(state: { data?: T; scope: string }, scope: string): T | undefined {
  return state.scope === scope ? state.data : undefined;
}

/**
 * Loads when `key` changes (null: nothing to load). The previous result of the
 * same scope stays visible while the next one is on its way.
 */
export function useLoad<T>(key: string | null, scope: string, load: (signal: AbortSignal) => Promise<T>) {
  const [tick, setTick] = useState(0);
  const [state, setState] = useState<State<T>>({ scope });
  const wanted = key === null ? null : `${tick} ${scope} ${key}`;
  useEffect(() => {
    if (wanted === null) return;
    const ctl = new AbortController();
    load(ctl.signal).then(
      (data) => !ctl.signal.aborted && setState({ data, scope, key: wanted }),
      (error: Error) => !ctl.signal.aborted && setState((s) => ({ data: visibleData(s, scope), scope, key: wanted, error })),
    );
    return () => ctl.abort();
    // `wanted` names everything the loader reads.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted]);
  const reload = useCallback(() => setTick((t) => t + 1), []);
  const current = wanted !== null && state.key === wanted;
  return {
    data: key === null ? undefined : visibleData(state, scope),
    error: current ? state.error : undefined,
    loading: wanted !== null && !current,
    reload,
  };
}
export type Loaded<T> = ReturnType<typeof useLoad<T>>;
