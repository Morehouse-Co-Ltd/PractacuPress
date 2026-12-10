import type { AdminUi } from '../types';

/**
 * 管理后台界面风格：经典与现代。
 *
 * 这是站点级设置——存在站点配置文档的 `admin_ui` 里，由服务端投影给每个管理员，
 * 所以"全站统一"：换设备、换浏览器看到的都是同一套。
 *
 * 与明暗模式的职责边界：
 * - 风格（本文件）：经典 / 现代，决定圆角、导航形态、按钮形状这类结构性外观；
 * - 明暗（`lib/adminTheme.ts`）：亮 / 暗，每台浏览器各自一份，只换令牌不换结构。
 *
 * 两者在 DOM 上是两个独立属性：`html[data-admin-ui]` 与 `html[data-admin-theme]`，
 * 因此 2 × 2 四种组合都能各自成立，样式表只需要按属性追加覆盖，不必写组合矩阵。
 */

/** 缺省风格：升级前所有后台都是纸白工作台，不主动切换的人不应看到变化。 */
export const DEFAULT_ADMIN_UI: AdminUi = 'classic';

/** 设置页卡片的展示顺序。 */
export const ADMIN_UI_OPTIONS: AdminUi[] = ['classic', 'modern'];

/**
 * 归一化服务端或本地存下来的值。
 *
 * 非法值（旧文档、手改过的 JSON、后端未来新增的风格）统一退回经典：宁可少一层
 * 视觉覆盖，也不要让后台落到"两套样式都不匹配"的中间态。
 */
export function readAdminUi(value: unknown): AdminUi {
  return value === 'modern' ? 'modern' : DEFAULT_ADMIN_UI;
}
