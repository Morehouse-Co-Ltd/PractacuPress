import { beforeEach, describe, expect, it } from 'vitest';
import {
  REMEMBERED_LOGIN_KEY,
  REMEMBERED_LOGIN_SECRET_KEY,
  canRememberLogin,
  clearRememberedLogin,
  readRememberedLogin,
  saveRememberedLogin,
} from './rememberedLogin';

/**
 * 「记住密码」的存储层：只要它保证两件事就够——勾选时能原样读回，坏掉/取消时
 * 什么也不留下。界面层的自动填充由 Auth 页自己的测试覆盖。
 */

function memoryStorage(initial: Record<string, string> = {}) {
  const data = new Map(Object.entries(initial));
  return {
    data,
    getItem(key: string): string | null {
      return data.has(key) ? (data.get(key) as string) : null;
    },
    setItem(key: string, value: string): void {
      data.set(key, value);
    },
    removeItem(key: string): void {
      data.delete(key);
    },
  };
}

const ENTRY = { identifier: 'admin@example.com', password: 'correct horse battery staple' };

beforeEach(() => {
  localStorage.clear();
});

describe('记住密码：本机加密保存', () => {
  it('saves and reads back the same credentials', async () => {
    const storage = memoryStorage();
    expect(canRememberLogin(storage)).toBe(true);

    await expect(saveRememberedLogin(ENTRY, storage)).resolves.toBe(true);
    await expect(readRememberedLogin(storage)).resolves.toEqual(ENTRY);
  });

  it('never stores the password as readable text', async () => {
    const storage = memoryStorage();
    await saveRememberedLogin(ENTRY, storage);

    const dump = [...storage.data.values()].join('\n');
    expect(dump).not.toContain('correct horse');
    expect(dump).not.toContain('admin@example.com');
    expect(storage.data.has(REMEMBERED_LOGIN_KEY)).toBe(true);
    expect(storage.data.has(REMEMBERED_LOGIN_SECRET_KEY)).toBe(true);
  });

  it('clears both halves on request', async () => {
    const storage = memoryStorage();
    await saveRememberedLogin(ENTRY, storage);
    clearRememberedLogin(storage);

    expect(storage.data.size).toBe(0);
    await expect(readRememberedLogin(storage)).resolves.toBeNull();
  });

  it('drops a record whose key no longer matches instead of failing forever', async () => {
    const storage = memoryStorage();
    await saveRememberedLogin(ENTRY, storage);
    storage.setItem(REMEMBERED_LOGIN_SECRET_KEY, btoa(String.fromCharCode(...new Uint8Array(32))));

    await expect(readRememberedLogin(storage)).resolves.toBeNull();
    expect(storage.data.has(REMEMBERED_LOGIN_KEY)).toBe(false);
    expect(storage.data.has(REMEMBERED_LOGIN_SECRET_KEY)).toBe(false);
  });

  it('treats a half-written state as empty and removes it', async () => {
    const storage = memoryStorage({ [REMEMBERED_LOGIN_KEY]: JSON.stringify({ v: 1, iv: '', data: '' }) });

    await expect(readRememberedLogin(storage)).resolves.toBeNull();
    expect(storage.data.size).toBe(0);
  });

  it('reports failure instead of falling back to plaintext when storage refuses', async () => {
    const storage = memoryStorage();
    storage.setItem = () => {
      throw new Error('QuotaExceededError');
    };

    await expect(saveRememberedLogin(ENTRY, storage)).resolves.toBe(false);
  });

  it('refuses empty credentials', async () => {
    const storage = memoryStorage();

    await expect(saveRememberedLogin({ identifier: '  ', password: 'x' }, storage)).resolves.toBe(false);
    await expect(saveRememberedLogin({ identifier: 'a@b.c', password: '' }, storage)).resolves.toBe(false);
    expect(storage.data.size).toBe(0);
  });

  it('round-trips Chinese identifiers and symbols unchanged', async () => {
    const storage = memoryStorage();
    const entry = { identifier: '站长@例子.中国', password: 'p@ss"word\\ß漢字🔑' };

    await saveRememberedLogin(entry, storage);
    await expect(readRememberedLogin(storage)).resolves.toEqual(entry);
  });
});
