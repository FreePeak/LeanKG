// One fetch path for both APIs: the usage API (/api/dashboard/v1) and the code API (/api).
export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

const TOKEN_KEY = 'leankg-token';
let token = '';
try {
  token = window.sessionStorage.getItem(TOKEN_KEY) ?? '';
} catch {
  /* storage blocked or no window: the token stays in memory */
}

export function setToken(value: string) {
  token = value;
  try {
    window.sessionStorage.setItem(TOKEN_KEY, value);
  } catch {
    /* storage blocked */
  }
}

export type Params = Record<string, string | number | undefined>;

function url(path: string, params: Params = {}) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '') q.set(k, String(v));
  const s = q.toString();
  return s ? `${path}?${s}` : path;
}

const LIMIT_MS = 30_000;

async function request<T>(to: string, init: RequestInit = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json', ...(init.headers as Record<string, string>) };
  if (token) headers.Authorization = `Bearer ${token}`;
  // One signal for the caller's abort and for the time limit.
  const ctl = new AbortController();
  const stop = () => ctl.abort();
  init.signal?.addEventListener('abort', stop);
  if (init.signal?.aborted) stop();
  let late = false;
  const timer = setTimeout(() => { late = true; stop(); }, LIMIT_MS);
  const tooLate = () => new ApiError(0, `The LeanKG server did not answer within ${LIMIT_MS / 1000} seconds`);
  let res: Response;
  let text: string;
  try {
    res = await fetch(to, { ...init, headers, signal: ctl.signal });
    text = await res.text().catch(() => '');
    if (late) throw tooLate();
  } catch (err) {
    if (late) throw tooLate();
    if ((err as Error).name === 'AbortError') throw err;
    throw new ApiError(0, 'The LeanKG server cannot be reached. Check that it is still running');
  } finally {
    clearTimeout(timer);
    init.signal?.removeEventListener('abort', stop);
  }
  let body: unknown;
  try {
    body = text.trim() ? JSON.parse(text) : null;
  } catch {
    if (res.ok) throw new ApiError(res.status, 'The server sent an answer that is not JSON');
  }
  if (!res.ok) {
    const message = (body as { error?: unknown } | null)?.error;
    throw new ApiError(res.status, typeof message === 'string' && message ? message : `The server answered ${res.status}`);
  }
  return body as T;
}

interface Envelope<T> { success: boolean; data: T; error: string | null }
async function envelope<T>(to: string, init?: RequestInit): Promise<T> {
  const env = await request<Envelope<T>>(to, init);
  if (!env?.success) throw new ApiError(200, env?.error || 'The code API gave no answer');
  return env.data;
}

export const apiGet = <T>(path: string, params?: Params, signal?: AbortSignal) => request<T>(url(`/api/dashboard/v1/${path}`, params), { signal });
export const apiPost = <T>(path: string, body: unknown, csrf: string) =>
  request<T>(`/api/dashboard/v1/${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf }, body: JSON.stringify(body) });
export const codeGet = <T>(path: string, params?: Params, signal?: AbortSignal) => envelope<T>(url(`/api/${path}`, params), { signal });
