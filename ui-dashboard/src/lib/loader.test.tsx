// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { refresh, useAutoRefresh, useFreshness, useLoad } from '@/api/use-load';

let shown: DocumentVisibilityState = 'visible';
const turn = (to: DocumentVisibilityState) => {
  shown = to;
  document.dispatchEvent(new Event('visibilitychange'));
};
const wait = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-01-15T21:50:00Z') });
  shown = 'visible';
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => shown });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const page = (load: () => Promise<number>, on = true, still = false) =>
  renderHook((recording: boolean) => {
    useAutoRefresh(recording);
    return { data: useLoad('figures', '', load, { still }), fresh: useFreshness() };
  }, { initialProps: on });

const counting = () => {
  let n = 0;
  return vi.fn(async () => (n += 1));
};

describe('the shared loader', () => {
  it('reloads without showing a loading state, and says when the figures are from', async () => {
    const load = counting();
    const seen: boolean[] = [];
    const { result } = renderHook(() => {
      const data = useLoad('figures', '', load);
      seen.push(data.loading);
      return { data, fresh: useFreshness() };
    });
    await wait();
    const first = result.current.fresh.at!;
    seen.length = 0;
    await wait(60_000);
    await act(() => refresh());
    expect([result.current.data.data, seen.includes(true), result.current.fresh.at! - first]).toEqual([2, false, 60_000]);
  });

  it('keeps the old figures and their time when a reload fails', async () => {
    const load = vi.fn<() => Promise<number>>().mockResolvedValueOnce(1).mockRejectedValue(new Error('down'));
    const { result } = page(load);
    await wait();
    const first = result.current.fresh.at;
    await act(() => refresh());
    expect([result.current.data.data, result.current.data.error, result.current.fresh.failed, result.current.fresh.at]).toEqual([1, undefined, true, first]);
  });

  it('refreshes every 30 seconds while recording is on and the tab is visible', async () => {
    const load = counting();
    const { rerender } = page(load);
    await wait(30_000);
    expect(load).toHaveBeenCalledTimes(2);
    await wait(30_000);
    expect(load).toHaveBeenCalledTimes(3);
    act(() => turn('hidden'));
    expect(vi.getTimerCount()).toBe(0);
    await wait(120_000);
    expect(load).toHaveBeenCalledTimes(3);
    act(() => turn('visible'));
    await wait();
    expect(load).toHaveBeenCalledTimes(4);
    rerender(false);
    expect(vi.getTimerCount()).toBe(0);
  });

  it('does nothing by itself when recording is off', async () => {
    const load = counting();
    page(load, false);
    await wait(120_000);
    act(() => turn('hidden'));
    act(() => turn('visible'));
    await wait();
    expect([load.mock.calls.length, vi.getTimerCount()]).toEqual([1, 0]);
  });

  it('never has two requests of one loader on the way', async () => {
    let answer: (n: number) => void = () => {};
    const load = vi.fn(() => new Promise<number>((done) => { answer = done; }));
    page(load);
    await wait(90_000);
    expect(load).toHaveBeenCalledTimes(1);
    await act(async () => answer(1));
    await wait(90_000);
    act(() => { void refresh(); void refresh(); });
    expect(load).toHaveBeenCalledTimes(2);
  });

  it('leaves a costly loader to the reload button', async () => {
    const load = counting();
    page(load, true, true);
    await wait(60_000);
    expect(load).toHaveBeenCalledTimes(1);
    await act(() => refresh());
    expect(load).toHaveBeenCalledTimes(2);
  });
});
