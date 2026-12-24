import type { WebConfig } from '../types';
import { isAdminHref } from './adminAccess';
import { isPersonalSite } from './site';
import { adminPathOf } from './siteConfig';

/**
 * 当前是不是「后台登录界面」。
 *
 * 后台不单独维护一套登录路由：未登录访问后台时，RequireAuth / AdminGate 会带着
 * `?next=/admin...` 跳到站点登录页。只有这类登录页（以及个人博客的管理员登录页）
 * 属于后台界面，亮暗要跟随后台自己的偏好；读者从页头点进来的普通 `/login` 仍按
 * 站点主题显示。
 */
export function isAdminLoginRoute(
  pathname: string,
  search: string,
  config: Pick<WebConfig, 'admin_path' | 'site_kind'>,
): boolean {
  if (pathname.replace(/\/+$/, '') !== '/login') return false;
  if (isPersonalSite(config)) return true;
  const next = new URLSearchParams(search).get('next') ?? '';
  if (!next) return false;
  // 默认入口与自定义入口都识别：历史记录改写后 next 通常已经是 /admin，
  // 站长手动拼的链接也可能带自定义后的入口（如 /manage）。
  return isAdminHref(next) || isAdminHref(next, adminPathOf(config));
}