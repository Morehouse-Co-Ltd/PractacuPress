import { useMemo } from 'react';
import type { Asset } from '../types';
import { useBackend } from '../lib/backend';
import { useAsync } from '../lib/hooks';
import { useT } from '../lib/i18n';
import { Badge, Callout, Spinner } from './ui';

/**
 * 选择文章附件。只列出 purpose=attachment 的素材；上传入口仍在媒体库，上传时
 * 选择“附件”用途。顺序按勾选顺序保存，未勾选的不会进入付费下载列表。
 */
export function AttachmentPicker({
  value,
  onChange,
}: {
  value: string[];
  onChange: (next: string[]) => void;
}) {
  const t = useT();
  const backend = useBackend();
  const assets = useAsync<Asset[]>(() => backend.listAssets(), [backend]);
  const attachments = useMemo(
    () => (assets.data ?? []).filter((asset) => asset.purpose === 'attachment'),
    [assets.data],
  );

  if (assets.loading) return <Spinner />;
  if (assets.error) {
    return <Callout tone="warn" icon="alert">{t('无法读取附件素材。')}</Callout>;
  }
  if (!attachments.length) {
    return (
      <Callout tone="info" icon="info">
        {t('媒体库里还没有附件。请先在「媒体库」上传用途为“附件”的文件。')}
      </Callout>
    );
  }
  return (
    <div className="form-stack">
      {attachments.map((asset) => {
        const checked = value.includes(asset.id);
        return (
          <label className="pay-attachment-option" key={asset.id}>
            <input
              type="checkbox"
              checked={checked}
              onChange={(event) =>
                onChange(
                  event.target.checked
                    ? [...value.filter((id) => id !== asset.id), asset.id]
                    : value.filter((id) => id !== asset.id),
                )
              }
            />
            <span>{asset.file_name || asset.storage_key}</span>
            <Badge tone="muted">{asset.mime_type}</Badge>
          </label>
        );
      })}
    </div>
  );
}
