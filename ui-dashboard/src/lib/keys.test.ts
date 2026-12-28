import { describe, expect, it } from 'vitest';
import { keyAction } from './keys';

const press = (key: string, more: object = {}, tagName = 'BODY') => ({ key, metaKey: false, ctrlKey: false, altKey: false, target: { tagName }, ...more });

describe('keys', () => {
  it('opens pages with 1 to 6 and the search with /', () => {
    expect(['1', '2', '3', '4', '5', '6', '/', '7', '0', 'a'].map((k) => keyAction(press(k))))
      .toEqual(['overview', 'sessions', 'failures', 'map', 'knowledge', 'measurements', 'find', null, null, null]);
  });

  it('never fires while typing or with a modifier held', () => {
    for (const tag of ['INPUT', 'TEXTAREA', 'SELECT']) expect(keyAction(press('1', {}, tag))).toBeNull();
    expect(keyAction(press('1', { target: { tagName: 'DIV', isContentEditable: true } }))).toBeNull();
    for (const m of ['metaKey', 'ctrlKey', 'altKey']) expect(keyAction(press('1', { [m]: true }))).toBeNull();
  });
});

describe('the reload key', () => {
  const press = (key: string, tagName = 'BODY') => keyAction({ key, metaKey: false, ctrlKey: false, altKey: false, target: { tagName } });
  it('reloads with r, but never while typing', () => {
    expect(['BODY', 'INPUT', 'SELECT', 'TEXTAREA'].map((t) => press('r', t))).toEqual(['reload', null, null, null]);
    expect(keyAction({ key: 'r', metaKey: true, ctrlKey: false, altKey: false, target: null })).toBeNull();
  });
});
