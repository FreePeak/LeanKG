// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { View } from '@/view';
import { Search } from './search';

let answers: ((names: string[]) => void)[] = [];
const go = vi.fn();
const view: View = { url: { page: 'map', project: 'demo' } as View['url'], go, href: () => '#', runs: { error: '', post: async () => undefined }, addProject: () => {}, reloadCaps: () => {} };

beforeEach(() => {
  vi.useFakeTimers();
  answers = [];
  go.mockClear();
  vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>((done) => {
    answers.push((names) => done(new Response(JSON.stringify({ success: true, data: names.map((n) => ({ id: n, name: n, kind: 'function', path: 'a.go', line: 1 })) }))));
  })));
});
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); });

const wait = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const answer = async (...names: string[]) => { answers.shift()!(names); await wait(1); };
const type = (text: string) => fireEvent.change(screen.getByRole('textbox'), { target: { value: text } });
const press = (key: string) => fireEvent.keyDown(screen.getByRole('textbox'), { key });
const open = () => { render(<Search view={view} />); };

describe('the find field', () => {
  it('opens the first result of an Enter pressed before it arrived', async () => {
    open();
    type('parse');
    press('Enter');
    await wait(200);
    expect(go).not.toHaveBeenCalled();
    await answer('parseOrder', 'parseLine');
    expect(go).toHaveBeenCalledExactlyOnceWith({ page: 'map', symbol: 'parseOrder', file: undefined });
    expect(screen.getByRole<HTMLInputElement>('textbox').value).toBe('');
  });

  it('does not open a result of an earlier text', async () => {
    open();
    type('par');
    await wait(200);
    await answer('parent');
    type('parse');
    press('Enter');
    await wait(1);
    expect(go).not.toHaveBeenCalled();
    await answer('parseOrder');
    expect(go).toHaveBeenCalledExactlyOnceWith({ page: 'map', symbol: 'parseOrder', file: undefined });
  });

  it.each([['typing more', () => type('parser')], ['Escape', () => press('Escape')]])('forgets the Enter on %s', async (_, cancel) => {
    open();
    type('parse');
    press('Enter');
    await wait();
    cancel();
    await wait(200);
    while (answers.length) await answer('parseOrder');
    expect(go).not.toHaveBeenCalled();
  });
});
