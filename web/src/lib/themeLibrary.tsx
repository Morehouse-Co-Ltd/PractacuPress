import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import type { InstalledTheme, SiteTheme, ThemeSettingsSchema } from '../types';
import { useBackend, isDemo } from './backend';
import { useCustomization } from './customize';
import { t } from './i18n';
import { useAuth } from './session';
import { normalizeThemeSettings } from './theme';
import { themeLibrary } from './themes';

/**
 * 文件主题库。
 *
 * 内置主题写在代码里；服务器提供的主题包在 `<data>/themes`，由 `GET /themes` 返回。
 * 两者合并成同一份 `SiteTheme[]`，现有页面（选择主题、主题设置、编排台）按 id 查找，
 * 不需要知道一套主题是内置的还是磁盘包。
 *
 * 主题定义不再写进 `customization.themes`：站点设计文档只保存选中的 id、设置值与页面
 * 覆盖。因此「查找不到」是正常状态（访客没有请求目录、主题刚被删除），调用方要回退
 * 默认令牌，而不是把 id 改掉。
 */

/** 内置主题在前，旧版 JSON 主题其次，磁盘主题在后。 */
export function mergeThemeLibrary(
  installed: InstalledTheme[] | null | undefined,
  legacy: SiteTheme[] = [],
): SiteTheme[] {
  const disk = (installed ?? [])
    .filter((theme) => theme && theme.state !== 'failed')
    .map(installedThemeToBundle);
  // A disk package wins over a legacy JSON theme that happens to reuse the id;
  // the installed package is the authoritative definition.
  const seen = new Set(disk.map((theme) => theme.id));
  const legacyUnique = legacy.filter((theme) => !seen.has(theme.id));
  return themeLibrary([...disk, ...legacyUnique]);
}

/** 把服务端目录条目投影成前端已有的 `SiteTheme` 形状。 */
export function installedThemeToBundle(theme: InstalledTheme): SiteTheme {
  // 主题只写主配色时，用它替换强调色；完整令牌来自可选的 tokens。没有令牌的磁盘
  // 主题不能把整站的配色重置成默认：只改强调色，其余保持站点当前设置。
  const tokens = theme.tokens && typeof theme.tokens === 'object'
    ? normalizeThemeSettings(theme.tokens)
    : undefined;
  const primary = /^#[0-9a-fA-F]{6}$/.test(theme.primary_color ?? '') ? theme.primary_color : '';
  return {
    id: theme.id,
    name: theme.name,
    note: theme.description ?? '',
    ...(theme.variant ? { variant: theme.variant } : {}),
    ...(tokens ? { theme: tokens } : {}),
    ...(!tokens && primary ? { primaryColor: primary } : {}),
    ...(theme.settings?.length ? { settings: settingsSchemaOf(theme) } : {}),
    ...(theme.preview ? { preview: theme.preview } : {}),
  };
}

/** 主题清单的 `settings[]` 与站点设计里的 `ThemeSettingsSchema` 同构。 */
export function settingsSchemaOf(theme: InstalledTheme): ThemeSettingsSchema {
  return {
    tabs: (theme.settings ?? []).map((tab) => ({
      id: tab.id,
      label: tab.label,
      ...(tab.description ? { description: tab.description } : {}),
      fields: tab.fields ?? [],
    })),
    // 主题自己声明了设置，就用它取代内置配色/排版微调。
    replace_default: true,
  };
}

export interface ThemeLibraryValue {
  /** 内置 + 旧版 + 磁盘主题的合并列表。 */
  themes: SiteTheme[];
  /** 服务端原始条目（含能力、组件、后台页、后端声明）。 */
  installed: InstalledTheme[];
  loading: boolean;
  error: string;
  /** 重新读取服务器目录（导入 / 删除 / 升级之后调用）。 */
  refresh: () => Promise<void>;
  /** 按 id 找服务端条目；内置主题返回 undefined。 */
  installedById: (id: string | undefined) => InstalledTheme | undefined;
  /** 导入 / 升级一个主题 zip，成功后刷新目录。 */
  importTheme: (file: File) => Promise<InstalledTheme>;
  /** 删除一个主题包，成功后刷新目录。 */
  deleteTheme: (id: string) => Promise<void>;
  /** 下载主题包的原始 zip。 */
  downloadTheme: (id: string) => Promise<{ blob: Blob; filename: string }>;
}

const unsupported = async (): Promise<never> => {
  throw new Error('theme backend is not available');
};

const EMPTY: ThemeLibraryValue = {
  themes: mergeThemeLibrary([]),
  installed: [],
  loading: false,
  error: '',
  refresh: async () => undefined,
  installedById: () => undefined,
  importTheme: unsupported,
  deleteTheme: unsupported,
  downloadTheme: unsupported,
};

const ThemeLibraryContext = createContext<ThemeLibraryValue>(EMPTY);

export function ThemeLibraryProvider({ children }: { children: ReactNode }) {
  const backend = useBackend();
  const { status } = useAuth();
  const { customization } = useCustomization();
  const demo = isDemo(backend);
  const [installed, setInstalled] = useState<InstalledTheme[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const refresh = useCallback(async () => {
    if (!backend.listThemes || demo) {
      setInstalled([]);
      setError('');
      return;
    }
    setLoading(true);
    try {
      const items = await backend.listThemes();
      setInstalled(items);
      setError('');
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setLoading(false);
    }
  }, [backend, demo]);

  useEffect(() => {
    // 匿名访客不需要目录：设计文档里已经带着激活主题的令牌，后台页面只在登录后出现。
    if (status !== 'ready') return;
    void refresh();
  }, [status, refresh]);

  // 登录后回到前台、切回标签页时刷新一次：另一个会话可能刚装了新主题。
  useEffect(() => {
    if (status !== 'ready') return;
    const onFocus = () => void refresh();
    window.addEventListener('focus', onFocus);
    return () => window.removeEventListener('focus', onFocus);
  }, [status, refresh]);

  const themes = useMemo(
    () => mergeThemeLibrary(installed, customization.themes ?? []),
    [installed, customization.themes],
  );
  const installedById = useCallback(
    (id: string | undefined) => (id ? installed.find((theme) => theme.id === id) : undefined),
    [installed],
  );

  const importTheme = useCallback(
    async (file: File): Promise<InstalledTheme> => {
      if (!backend.importTheme) throw new Error(t('当前后端不支持导入主题包。'));
      const theme = await backend.importTheme(file);
      setInstalled((current) => {
        const next = current.filter((item) => item.id !== theme.id);
        return [...next, theme].sort((a, b) => a.name.localeCompare(b.name));
      });
      return theme;
    },
    [backend],
  );

  const deleteTheme = useCallback(
    async (id: string): Promise<void> => {
      if (!backend.deleteTheme) throw new Error(t('当前后端不支持删除主题包。'));
      await backend.deleteTheme(id);
      setInstalled((current) => current.filter((item) => item.id !== id));
    },
    [backend],
  );

  const downloadTheme = useCallback(
    async (id: string): Promise<{ blob: Blob; filename: string }> => {
      if (!backend.downloadTheme) throw new Error(t('当前后端不支持下载主题包。'));
      return backend.downloadTheme(id);
    },
    [backend],
  );

  const value = useMemo<ThemeLibraryValue>(
    () => ({
      themes,
      installed,
      loading,
      error,
      refresh,
      installedById,
      importTheme,
      deleteTheme,
      downloadTheme,
    }),
    [themes, installed, loading, error, refresh, installedById, importTheme, deleteTheme, downloadTheme],
  );
  return <ThemeLibraryContext.Provider value={value}>{children}</ThemeLibraryContext.Provider>;
}

/** 读取主题库；没有 Provider 时返回内置主题（测试与独立组件安全）。 */
export function useThemeLibrary(): ThemeLibraryValue {
  return useContext(ThemeLibraryContext);
}

/** 按 id 在读合并库里找主题（内置或磁盘）。 */
export function findLibraryTheme(themes: SiteTheme[], id: string | undefined): SiteTheme | null {
  if (!id) return null;
  return themes.find((theme) => theme.id === id) ?? null;
}
