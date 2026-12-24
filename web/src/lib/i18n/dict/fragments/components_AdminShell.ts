import type { Dictionary } from '../../plural';

/** 来源：`web/src/components/AdminShell.tsx` */
const fragment: Dictionary = {
  // 左侧导航分组
  概览: 'Overview',
  内容: 'Content',
  用户: 'Users',
  支付与订单: 'Payments & orders',
  站点: 'Site',
  系统: 'System',

  // 导航项
  仪表盘: 'Dashboard',
  内容库: 'Content library',
  页面: 'Pages',
  分类与标签: 'Categories & tags',
  审核队列: 'Review queue',
  评论与审核: 'Comments & review',
  媒体库: 'Media library',
  用户管理: 'Users',
  用户组: 'Groups',
  主题设置: 'Theme settings',
  外观: 'Appearance',
  扩展: 'Extensions',
  站点设置: 'Site settings',
  登录设置: 'Sign-in settings',
  网站日志: 'Site log',
  调用接口: 'API access',
  支付概览: 'Payments overview',

  // 站点设置二级导航
  基础设置: 'Basic settings',
  访问与域名: 'Access & domains',
  人机验证: 'Bot protection',
  性能优化: 'Performance',
  储存与媒体: 'Storage and media',

  // 顶栏标题（面包屑右侧的页面名）
  管理后台: 'Admin',
  新建内容: 'New content',
  编辑内容: 'Edit content',
  新建页面: 'New page',
  编辑页面: 'Edit page',
  加载动画: 'Loading animation',
  页面编排: 'Page layout',

  // 侧栏与顶栏按钮
  收起侧边栏: 'Collapse sidebar',
  展开侧边栏: 'Expand sidebar',
  退出登录: 'Sign out',
  写新稿: 'Write a post',
  查看站点: 'View site',
  查看账户资料: 'View account profile',
  '当前管理员：{name}': 'Current administrator: {name}',
  最高管理员: 'Super admin',

  // 后台明暗模式
  后台明暗模式: 'Admin color mode',
  亮色: 'Light',
  暗色: 'Dark',
  亮色模式: 'Light mode',
  暗色模式: 'Dark mode',
  '暗色模式（Shift+D）': 'Dark mode (Shift+D)',

  // 侧栏上的说明
  后台导航: 'Admin navigation',
  站点设置导航: 'Site settings navigation',
  '演示数据（浏览器本地）': 'Demo data (browser local)',
  '展开「{group}」': 'Expand “{group}”',
  '收起「{group}」': 'Collapse “{group}”',
  // Beta 1.2: the permanent link and traffic insight entries.
  永久链接: 'Permalinks',
  访问洞察: 'Traffic insights',

  // 顶栏功能搜索与命令面板（AdminShell.tsx / AdminCommandPalette.tsx）
  '搜索功能…': 'Search features…',
  搜索功能: 'Search features',
  '搜索功能（{shortcut}）': 'Search features ({shortcut})',
  快捷操作: 'Quick actions',
  功能与页面: 'Features and pages',
  '没有找到与「{query}」匹配的功能。': 'No matching feature for “{query}”.',
  '↑/↓ 选择 · Enter 打开 · Esc 关闭': '↑/↓ to select · Enter to open · Esc to close',
};

export default fragment;
