import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react';

interface State<T> { data?: T; scope: string; key?: string; error?: Error }

/** Data is only ever shown for the scope (the project) it was loaded for. */
export function visibleData<T>(state: { data?: T; scope: string }, scope: string): T | undefined {
  return state.scope === scope ? state.data : undefined;
}

/** When the figures on screen were loaded, and whether the last reload could renew them. */
export interface Freshness { at?: number; failed: boolean }

let freshness: Freshness = { failed: false };
const watchers = new Set<() => void>();
const say = (next: Freshness) => {
  freshness = next;
  watchers.forEach((w) => w());
};
const watch = (w: () => void) => {
  watchers.add(w);
  return () => { watchers.delete(w); };
};
export const useFreshness = () => useSyncExternalStore(watch, () => freshness);

/** A mounted loader asking again: false when figures it shows could not be renewed, null when it has nothing to ask. */
type Again = (byItself: boolean) => Promise<boolean> | null;
const loaders = new Set<Again>();
let running: Promise<void> | null = null;

/** Asks again for everything on screen, without a loading state. One reload at a time. */
export function refresh(byItself = false): Promise<void> {
  if (running) return running;
  const jobs = [...loaders].flatMap((again) => again(byItself) ?? []);
  if (!jobs.length) return Promise.resolve();
  running = Promise.all(jobs).then((renewed) => {
    running = null;
    say(renewed.includes(false) ? { at: freshness.at, failed: true } : { at: Date.now(), failed: false });
  });
  return running;
}

const EVERY = 30_000;

/** Reloads when the tab comes back and every 30 seconds while it is visible. Does nothing while `on` is false. */
export function useAutoRefresh(on: boolean) {
  useEffect(() => {
    if (!on) return;
    let timer: number | undefined;
    const arm = () => {
      window.clearInterval(timer);
      timer = document.visibilityState === 'visible' ? window.setInterval(() => void refresh(true), EVERY) : undefined;
    };
    const turned = () => {
      if (document.visibilityState === 'visible') void refresh(true);
      arm();
    };
    arm();
    document.addEventListener('visibilitychange', turned);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', turned);
    };
  }, [on]);
}

/**
 * Loads when `key` changes (null: nothing to load). The previous result of the
 * same scope stays visible while the next one is on its way. A `still` loader is
 * costly and is only asked again by the reload button, never by itself.
 */
export function useLoad<T>(key: string | null, scope: string, load: (signal: AbortSignal) => Promise<T>, { still = false } = {}) {
  const [tick, setTick] = useState(0);
  const [state, setState] = useState<State<T>>({ scope });
  const wanted = key === null ? null : `${tick} ${scope} ${key}`;
  useEffect(() => {
    if (wanted === null) return;
    const ctl = new AbortController();
    load(ctl.signal).then(
      (data) => {
        if (ctl.signal.aborted) return;
        setState({ data, scope, key: wanted });
        say({ at: Date.now(), failed: false });
      },
      (error: Error) => !ctl.signal.aborted && setState((s) => ({ data: visibleData(s, scope), scope, key: wanted, error })),
    );
    return () => ctl.abort();
    // `wanted` names everything the loader reads.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted]);
  const latest = useRef({ wanted, scope, load, still, settled: false, held: false });
  useEffect(() => {
    latest.current = { wanted, scope, load, still, settled: wanted !== null && state.key === wanted, held: visibleData(state, scope) !== undefined };
  });
  useEffect(() => {
    let ctl: AbortController | undefined;
    const again: Again = (byItself) => {
      const { wanted, scope, load, still, settled, held } = latest.current;
      if (wanted === null || !settled || (byItself && still)) return null;
      const own = (ctl = new AbortController());
      const mine = () => !own.signal.aborted && latest.current.wanted === wanted;
      return new Promise<boolean>((done) => {
        own.signal.addEventListener('abort', () => done(true));
        load(own.signal).then(
          (data) => {
            if (mine()) setState({ data, scope, key: wanted });
            done(true);
          },
          (error: Error) => {
            if (!mine()) return done(true);
            // The old figures stay; the status line says the reload failed.
            if (!held) setState({ scope, key: wanted, error });
            done(!held);
          },
        );
      });
    };
    loaders.add(again);
    return () => {
      loaders.delete(again);
      ctl?.abort();
    };
  }, []);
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
