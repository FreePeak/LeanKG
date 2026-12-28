import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, apiGet, codeGet, setToken } from './client';
import { visibleData } from './use-load';

const reply = (status: number, body: unknown) => vi.fn(async (_u: string, _i?: RequestInit) => new Response(JSON.stringify(body), { status }));
afterEach(() => { vi.unstubAllGlobals(); setToken(''); });

describe('api client', () => {
  it('builds the query and leaves empty values out', async () => {
    const f = reply(200, []);
    vi.stubGlobal('fetch', f);
    await apiGet('sessions', { days: 7, project: 'a b', client: undefined });
    expect(f.mock.calls[0][0]).toBe('/api/dashboard/v1/sessions?days=7&project=a+b');
  });

  it('unwraps the code envelope and reports its error', async () => {
    vi.stubGlobal('fetch', reply(200, { success: true, data: [1], error: null }));
    expect(await codeGet('search', { q: 'x' })).toEqual([1]);
    vi.stubGlobal('fetch', reply(200, { success: false, data: null, error: 'no such project' }));
    await expect(codeGet('search')).rejects.toThrow('no such project');
  });

  it('keeps the status and the server message of a failure, and sends the token', async () => {
    setToken('t0k');
    const f = reply(401, { error: 'unauthorized' });
    vi.stubGlobal('fetch', f);
    const err = await apiGet('overview').catch((e: ApiError) => e);
    expect(err).toMatchObject({ status: 401, message: 'unauthorized' });
    expect((f.mock.calls[0][1]?.headers as Record<string, string>).Authorization).toBe('Bearer t0k');
  });
});

describe('a request with no answer', () => {
  // Like fetch, the stand-ins end only when their signal says so.
  const ended = (signal: AbortSignal) => new Promise<never>((_, no) => signal.addEventListener('abort', () => no(new DOMException('aborted', 'AbortError'))));
  const silent = vi.fn((_u: string, init?: RequestInit) => ended(init!.signal!));
  const headOnly = vi.fn(async (_u: string, init?: RequestInit) => ({ ok: true, status: 200, text: () => ended(init!.signal!) }));
  afterEach(() => vi.useRealTimers());

  it.each([['no answer at all', silent], ['an answer that never ends', headOnly]])('gives up after 30 seconds on %s', async (_, fetch) => {
    vi.useFakeTimers();
    vi.stubGlobal('fetch', fetch);
    const said = apiGet('overview').catch((e: ApiError) => e);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(await said).toMatchObject({ name: 'ApiError', status: 0, message: 'The LeanKG server did not answer within 30 seconds' });
  });

  it('still ends as an abort when the caller stops waiting', async () => {
    vi.stubGlobal('fetch', silent);
    const ctl = new AbortController();
    const said = apiGet('overview', {}, ctl.signal).catch((e: Error) => e);
    ctl.abort();
    expect(await said).toMatchObject({ name: 'AbortError' });
  });
});

describe('visible data', () => {
  it('never returns data of another project', () => {
    expect(visibleData({ data: 1, scope: 'a' }, 'a')).toBe(1);
    expect(visibleData({ data: 1, scope: 'a' }, 'b')).toBeUndefined();
  });
});
