import type { Content } from '../types';
import { useCustomization } from './customize';
import { contentLinkFor } from './permalinks';

/**
 * 区块 / 搜索 / 通知里生成文章链接的统一入口。
 *
 * 日期和名称型和月份和名称型改用日期 + 文章名（slug），朴素结构改用随机
 * public_id（?p=），数字型改用随机 numeric_id（/archives/）；其他固定链接
 * 结构保留调用方原有的 /a/:id 与 /p/:id 链接。
 */
export function useContentUrl(): (item: Content) => string {
  const { customization } = useCustomization();
  const permalinks = customization.seo.permalinks;
  return (item: Content) => contentLinkFor(item, permalinks);
}
