import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { expect, test } from '@playwright/test';

// The real binary with its embedded app, on an invented project and invented
// usage, in a HOME of its own. No contract fixtures.
const repo = fileURLToPath(new URL('../..', import.meta.url));
let root = '';
let server: ChildProcess | undefined;
let base = '';

const FILES: Record<string, string> = {
  '.git/HEAD': 'ref: refs/heads/main\n',
  'go.mod': 'module example.com/shop\n\ngo 1.25\n',
  'orders/parse.go': 'package orders\n\n// ParseOrder reads one order line.\nfunc ParseOrder(s string) string { return s }\n',
  'orders/handler.go': 'package orders\n\n// Create makes an order.\nfunc Create(s string) string { return ParseOrder(s) }\n',
  'harness.yaml': 'version: 1\nentries:\n  - {kind: instruction, from: AGENTS.md, to: [claude-code]}\n',
  'AGENTS.md': '# Invented rules\n',
};

async function stop(child: ChildProcess) {
  if (child.exitCode !== null || child.signalCode !== null) return;
  const gone = once(child, 'exit');
  child.kill('SIGTERM');
  const force = setTimeout(() => child.kill('SIGKILL'), 10_000);
  await gone;
  clearTimeout(force);
}

/** Look-ups made over MCP stdio, the way an agent makes them. */
async function recordUsage(bin: string, cwd: string, env: NodeJS.ProcessEnv) {
  const mcp = spawn(bin, ['serve', '--stdio', '--project', '.'], { cwd, env, stdio: ['pipe', 'pipe', 'ignore'] });
  try {
    const answers = createInterface({ input: mcp.stdout! })[Symbol.asyncIterator]();
    let id = 0;
    const send = (method: string, params: object, reply = true) => {
      mcp.stdin!.write(`${JSON.stringify({ jsonrpc: '2.0', ...(reply ? { id: ++id } : {}), method, params })}\n`);
      return reply ? answers.next() : undefined;
    };
    await send('initialize', { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'claude-code', version: '1' } });
    send('notifications/initialized', {}, false);
    for (const args of [{ action: 'search', query: 'ParseOrder' }, { action: 'search', query: 'Create' }, { action: 'no_such_action', query: 'x' }]) {
      await send('tools/call', { name: 'query', arguments: args });
    }
    const gone = once(mcp, 'exit');
    mcp.stdin!.end();
    await gone;
  } finally {
    await stop(mcp);
  }
}

test.beforeAll(async () => {
  test.setTimeout(600_000);
  root = mkdtempSync(join(tmpdir(), 'leankg-real-'));
  const bin = join(root, 'leankg');
  const project = join(root, 'shop');
  // go keeps the caller's HOME and build cache; only the binary gets the temporary ones.
  execFileSync('go', ['build', '-o', bin, './cmd/leankg'], { cwd: repo, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0', GOFLAGS: '-p=1', GOMEMLIMIT: '2GiB' } });
  for (const [name, body] of Object.entries(FILES)) {
    mkdirSync(dirname(join(project, name)), { recursive: true });
    writeFileSync(join(project, name), body);
  }
  mkdirSync(join(root, 'home'));
  const env = { PATH: process.env.PATH, HOME: join(root, 'home'), LEANKG_HOME: join(root, 'leankg-home') };
  const run = (...args: string[]) => execFileSync(bin, args, { cwd: project, env, stdio: 'pipe' });
  run('index', '.', '--no-embed');
  // With the questions kept, the sessions page can compare a look-up; without
  // them its compare request answers 422.
  run('telemetry', 'enable', '--yes', '--bodies');
  await recordUsage(bin, project, env);

  server = spawn(bin, ['dashboard', '--addr', '127.0.0.1:0', '--no-open'], { cwd: project, env, stdio: ['ignore', 'pipe', 'inherit'] });
  for await (const line of createInterface({ input: server.stdout! })) {
    base = /http:\/\/127\.0\.0\.1:\d+\//.exec(line)?.[0] ?? '';
    if (base) break;
  }
  expect(base, 'the dashboard printed no address').not.toBe('');
});

test.afterAll(async () => {
  if (server) await stop(server);
  if (root) rmSync(root, { recursive: true, force: true });
});

test('the real binary: all six pages show their main figure, with no error', async ({ page }) => {
  const problems: string[] = [];
  page.on('pageerror', (e) => problems.push(e.message));
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('requestfailed', (r) => problems.push(`${r.url()} ${r.failure()?.errorText}`));
  page.on('response', (r) => r.status() >= 400 && problems.push(`${r.url()} ${r.status()}`));
  const pages: [string, RegExp][] = [
    ['overview', /(judged look-ups? (was|were) answered in full|No look-up can be judged yet)/],
    ['sessions', /^Sessions\./],
    ['map?symbol=orders%2Fparse.go%3A%3AParseOrder', /^Changing ParseOrder reaches [1-9]/],
    ['failures', /^1 look-up failed\./],
    ['knowledge', /Claude Code has none of them yet\.$/],
    ['measurements', /^Measurements\./],
  ];
  for (const [hash, figure] of pages) {
    // A fresh load each time, so networkidle means this page's requests are done.
    await page.goto('about:blank');
    await page.goto(`${base}#/${hash}`);
    await expect(page.getByRole('heading', { level: 1 }), hash).toHaveText(figure);
    await page.waitForLoadState('networkidle');
  }
  expect(problems).toEqual([]);
});

test('the real binary: without recorded questions the sessions page asks for no comparison', async ({ page }) => {
  const env = { PATH: process.env.PATH, HOME: join(root, 'home'), LEANKG_HOME: join(root, 'leankg-home') };
  const run = (...args: string[]) => execFileSync(join(root, 'leankg'), args, { cwd: join(root, 'shop'), env, stdio: 'pipe' });
  run('telemetry', 'purge', '--all');
  run('telemetry', 'enable', '--yes');
  await recordUsage(join(root, 'leankg'), join(root, 'shop'), env);
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('request', (r) => r.url().includes('/compare') && problems.push(r.url()));
  await page.goto(`${base}#/sessions`);
  await expect(page.getByText('No question was recorded for this look-up')).toBeVisible();
  await page.waitForLoadState('networkidle');
  expect(problems).toEqual([]);
});
