import type { InstalledTheme } from '../types';

/**
 * 主题后台页的静态地址。
 *
 * 目录由服务端在清单里给出（`admin_page_base`），文件是主题声明的相对路径。两段都用
 * 绝对路径拼接；文件路径在导入时已经过安全校验，这里只防重复斜杠。
 */
export function themeAdminPageUrl(theme: InstalledTheme, file: string): string {
  const base = (theme.admin_page_base ?? '').trim();
  if (!base) return '';
  const relative = file.replace(/^\/+/, '');
  if (!relative || relative.includes('..')) return '';
  return `${base.replace(/\/+$/, '')}/${relative}`;
}
