/**
 * 登录页的「记住密码」：在本机浏览器里保存一次登录凭据，下次打开登录页自动填充。
 *
 * 安全边界（写清楚，免得以后有人以为它是保险箱）：
 * - 密文与密钥都留在**同一个 origin 的 localStorage** 里。同源的脚本（包括 XSS）
 *   两样都能读到，所以这层加密挡的是「随手翻 localStorage、同步盘或浏览器备份里
 *   明文出现密码」，挡不住注入脚本。真正保护账户的是服务端：Argon2id、HttpOnly
 *   刷新 Cookie，以及这里的「只在用户勾选时保存」。
 * - 因此它不是默认行为：勾选才写，取消勾选当场删除；公用电脑的提示放在表单上。
 * - `crypto.subtle` 只在安全上下文（https 或 localhost）可用。局域网 http 下保存
 *   直接失败（返回 false），界面退回「不保存」，绝不退化成明文。
 * - 端口变化时 `runtime.ts` 会把 `pp.*` 键搬到新地址；这两把键不在搬运范围内，见
 *   那里的排除列表：把凭据复制到另一个 origin 应当是用户重新决定的事。
 */

/** 密文记录：`{ v, iv, data }`，后两者是 base64。 */
export const REMEMBERED_LOGIN_KEY = 'pp.web.rememberedLogin.v1';
/** AES-GCM 的 256 位密钥（base64）。与密文分开存放，便于单独清除。 */
export const REMEMBERED_LOGIN_SECRET_KEY = 'pp.web.rememberedLogin.key.v1';

export interface RememberedLogin {
  identifier: string;
  password: string;
}

/** 只依赖三个方法：测试与无痕模式都用得上，不必拖整个 Storage 接口。 */
export interface RememberedLoginStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

function defaultStorage(): RememberedLoginStorage | null {
  try {
    if (typeof localStorage === 'undefined') return null;
    return localStorage;
  } catch {
    // 无痕模式或站点设置里禁用了存储：当作没有，登录照常可用。
    return null;
  }
}

function webCrypto(): Crypto | null {
  const candidate = globalThis.crypto as Crypto | undefined;
  if (!candidate || !candidate.subtle || typeof candidate.getRandomValues !== 'function') {
    return null;
  }
  return candidate;
}

/** 能不能保存：安全上下文 + WebCrypto + 可写存储。界面据此决定是否渲染这个选项。 */
export function canRememberLogin(
  storage: RememberedLoginStorage | null = defaultStorage(),
): boolean {
  return storage !== null && webCrypto() !== null;
}

function bytesToBase64(bytes: Uint8Array): string {
  let binary = '';
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary);
}

function base64ToBytes(value: string): Uint8Array<ArrayBuffer> {
  const binary = atob(value);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i += 1) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

function importKey(crypto: Crypto, raw: Uint8Array<ArrayBuffer>): Promise<CryptoKey> {
  return crypto.subtle.importKey('raw', raw, { name: 'AES-GCM' }, false, ['encrypt', 'decrypt']);
}

/**
 * 读回保存的凭据。
 *
 * 没有、损坏、密钥对不上或者环境不支持时一律返回 null，并顺手清掉残片：留下
 * 无法解密的密文只会让下一个人以为「明明存过」。
 */
export async function readRememberedLogin(
  storage: RememberedLoginStorage | null = defaultStorage(),
): Promise<RememberedLogin | null> {
  const crypto = webCrypto();
  if (!storage || !crypto) return null;
  const rawRecord = storage.getItem(REMEMBERED_LOGIN_KEY);
  const rawSecret = storage.getItem(REMEMBERED_LOGIN_SECRET_KEY);
  if (!rawRecord || !rawSecret) {
    // 只剩一半的状态（例如上一次写到一半）也要清掉。
    if (rawRecord || rawSecret) clearRememberedLogin(storage);
    return null;
  }
  try {
    const record = JSON.parse(rawRecord) as { v?: unknown; iv?: unknown; data?: unknown };
    if (record.v !== 1 || typeof record.iv !== 'string' || typeof record.data !== 'string') {
      clearRememberedLogin(storage);
      return null;
    }
    const keyRaw = base64ToBytes(rawSecret);
    if (keyRaw.length !== 32) {
      clearRememberedLogin(storage);
      return null;
    }
    const key = await importKey(crypto, keyRaw);
    const plaintext = await crypto.subtle.decrypt(
      { name: 'AES-GCM', iv: base64ToBytes(record.iv) },
      key,
      base64ToBytes(record.data),
    );
    const parsed = JSON.parse(new TextDecoder().decode(plaintext)) as Partial<RememberedLogin>;
    if (
      typeof parsed.identifier !== 'string' ||
      typeof parsed.password !== 'string' ||
      !parsed.identifier.trim() ||
      !parsed.password
    ) {
      clearRememberedLogin(storage);
      return null;
    }
    return { identifier: parsed.identifier, password: parsed.password };
  } catch {
    // 密钥被换过（另一个标签页刚保存过）、存储被手工改过、或解密失败：
    // 残留密文已经没有用处，清掉比留着更好排查。
    clearRememberedLogin(storage);
    return null;
  }
}

/**
 * 保存一次凭据。
 *
 * 返回 false 表示这次没存成（不安全上下文、无痕模式、配额满）。调用方不应当把
 * 它当成登录失败——记住密码是附加便利，不是登录的前置条件。
 */
export async function saveRememberedLogin(
  entry: RememberedLogin,
  storage: RememberedLoginStorage | null = defaultStorage(),
): Promise<boolean> {
  const crypto = webCrypto();
  if (!storage || !crypto) return false;
  if (!entry.identifier.trim() || !entry.password) return false;
  try {
    const keyRaw = crypto.getRandomValues(new Uint8Array(32));
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const key = await importKey(crypto, keyRaw);
    const plaintext = new TextEncoder().encode(
      JSON.stringify({ identifier: entry.identifier, password: entry.password }),
    );
    const ciphertext = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plaintext);
    // 先写密钥再写密文：反过来会有一瞬间「密文在、密钥不在」的窗口，
    // 那被读到就是一次自毁式清除。
    storage.setItem(REMEMBERED_LOGIN_SECRET_KEY, bytesToBase64(keyRaw));
    try {
      storage.setItem(
        REMEMBERED_LOGIN_KEY,
        JSON.stringify({
          v: 1,
          iv: bytesToBase64(iv),
          data: bytesToBase64(new Uint8Array(ciphertext)),
        }),
      );
    } catch (error) {
      // 密文没写进去，密钥留着也没有意义。
      storage.removeItem(REMEMBERED_LOGIN_SECRET_KEY);
      throw error;
    }
    return true;
  } catch {
    return false;
  }
}

/** 删除本机保存的凭据。取消勾选、认证失败、用户主动清除都走这里。 */
export function clearRememberedLogin(
  storage: RememberedLoginStorage | null = defaultStorage(),
): void {
  if (!storage) return;
  try {
    storage.removeItem(REMEMBERED_LOGIN_KEY);
    storage.removeItem(REMEMBERED_LOGIN_SECRET_KEY);
  } catch {
    /* 存储不可写时没什么可清的 */
  }
}
