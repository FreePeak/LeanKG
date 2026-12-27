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

describe('visible data', () => {
  it('never returns data of another project', () => {
    expect(visibleData({ data: 1, scope: 'a' }, 'a')).toBe(1);
    expect(visibleData({ data: 1, scope: 'a' }, 'b')).toBeUndefined();
  });
});
