import { useState } from 'react';
import { apiGet, apiPost } from '@/api/client';
import type { ConsentRequest, Settings } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { clientName } from '@/lib/format';
import { Loading } from './ui';

const LEVELS = [
  ['off', 'Off', 'Nothing is recorded. No telemetry ledger is written.'],
  ['metadata', 'Metadata', 'Records each LeanKG call: tool, action, outcome, rung, latency, and token counts. Arguments and response bodies are not stored.'],
  ['bodies', 'Bodies', 'Also stores call arguments and response bodies, cut to the maximum body size per field.'],
] as const;

export const granted = (s: Settings) => s.clients.filter((c) => c.granted).map((c) => c.client);

export async function saveConsent(req: ConsentRequest, csrf?: string) {
  const token = csrf ?? (await apiGet<Settings>('consent')).csrf_token;
  await apiPost('consent', req, token);
}

/** Sets the capture level. Transcript grants stay, except that Off removes them, as revoking does. */
export async function setCapture(capture: Settings['capture']) {
  const s = await apiGet<Settings>('consent');
  await saveConsent({ capture, sessions: capture === 'off' ? [] : granted(s), purge: false }, s.csrf_token);
}

/** One button per consent step: the level, each client's transcript grant, and revoking. */
export function Consent({ onSaved }: { onSaved: () => void }) {
  const state = useLoad('consent', '', (signal) => apiGet<Settings>('consent', undefined, signal));
  const [error, setError] = useState('');
  const [revoking, setRevoking] = useState(false);
  const [purge, setPurge] = useState(false);
  const send = async (req: ConsentRequest, csrf: string) => {
    setError('');
    try {
      await saveConsent(req, csrf);
      setRevoking(false);
      state.reload();
      onSaved();
    } catch (e) {
      setError(`The choice was not saved. ${(e as Error).message}. Reload the page and try again.`);
    }
  };
  return (
    <Loading state={state} what="the recording settings">
      {(s) => (
        <div className="consent">
          <h3>Capture level</h3>
          <p className="dim">Everything stays on this machine. Pick the least you need.</p>
          <ul>
            {LEVELS.map(([v, label, detail]) => (
              <li key={v}>
                <span><b>{label}:</b> {detail}</span>
                {s.capture === v ? <b>In use</b> : v === 'off' ? null : (
                  <button type="button" className="t" onClick={() => send({ capture: v, sessions: granted(s), purge: false }, s.csrf_token)}>Record {label.toLowerCase()}</button>
                )}
              </li>
            ))}
          </ul>
          <p className="dim">Data is kept for {s.retention_days} days. Bodies are cut to {s.max_body_bytes.toLocaleString('en')} bytes per field.</p>
          <h3>Session transcripts</h3>
          <p className="dim">Reading an agent's own session file lets the dashboard show full replays and context-use signals. It is read-only and granted per client. Without it, replays show only the captured LeanKG calls.</p>
          {s.capture === 'off' ? <p className="dim">Choose a capture level other than Off to grant transcript reading.</p> : null}
          <ul>
            {s.clients.map((c) => (
              <li key={c.client}>
                <span><b>{clientName(c.client)}</b> {c.found ? <code>{c.roots.join(', ')}</code> : <span className="dim">Not found</span>}</span>
                <button type="button" className="t" disabled={!c.found || s.capture === 'off'}
                  onClick={() => send({ capture: s.capture, sessions: c.granted ? granted(s).filter((x) => x !== c.client) : [...granted(s), c.client], purge: false }, s.csrf_token)}>
                  {c.granted ? 'Stop reading' : 'Allow reading'}<span className="sr"> {clientName(c.client)} sessions</span>
                </button>
              </li>
            ))}
          </ul>
          {error ? <p className="problem" role="alert">{error}</p> : null}
          {revoking ? (
            <div className="ask">
              <span>Capture turns off and transcript reading is removed. Recorded data stays unless you also delete the ledger.</span>
              <label><input type="checkbox" checked={purge} onChange={(e) => setPurge(e.target.checked)} /> Also delete the telemetry ledger. This cannot be undone.</label>
              <span className="acts">
                <button type="button" className="t" onClick={() => setRevoking(false)}>Cancel</button>
                <button type="button" className="btn k" onClick={() => send({ capture: 'off', sessions: [], purge }, s.csrf_token)}>{purge ? 'Revoke and delete' : 'Revoke'}</button>
              </span>
            </div>
          ) : (
            <button type="button" className="t" disabled={s.capture === 'off'} onClick={() => setRevoking(true)}>Revoke consent</button>
          )}
          <p className="dim">Config: <code>{s.config_path}</code></p>
        </div>
      )}
    </Loading>
  );
}
