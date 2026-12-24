import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import type { AuthProviderId, MailSettings } from '../../types';
import { useAuth } from '../../lib/session';
import { useBackend, isDemo } from '../../lib/backend';
import { useAsync, useTitle } from '../../lib/hooks';
import { useT } from '../../lib/i18n';
import {
  AUTH_PROVIDER_IDS,
  PROVIDER_BY_ID,
  readAuthSettings,
} from '../../lib/authProviders';
import { readMailSettings } from '../../lib/mail';
import { AuthProvidersEditor } from '../../components/AuthProviders';
import { MailSettingsEditor } from '../../components/MailSettings';
import { Badge, Button, Callout, Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { RoleGate } from '../../components/Guards';

type LoginMethod = 'email' | AuthProviderId;

/**
 * 登录设置：七种登录方式以带图标、说明与状态徽章的卡片展示。
 *
 * 点击卡片会打开对应方式的配置弹窗（邮箱与密码、手机验证码、Google、GitHub、
 * 微信、QQ、身份验证器）；各方式的开关、参数、邮件通知与密钥填写逻辑保持不变。
 */
export function LoginSettingsPage() {
  const t = useT();
  const { config, updateConfig } = useAuth();
  const backend = useBackend();
  const demo = isDemo(backend);
  const [secrets, setSecrets] = useState<Partial<Record<AuthProviderId, string>>>({});
  const [mailPassword, setMailPassword] = useState('');
  const [editing, setEditing] = useState<LoginMethod | null>(null);
  const lastTriggerRef = useRef<HTMLButtonElement | null>(null);
  const auth = readAuthSettings(config);
  const mailSettings = readMailSettings(config);
  const policy = useAsync(async () => backend.passwordResetPolicy(), [backend]);
  useTitle(t('登录设置'));

  const editingProvider = editing && editing !== 'email' ? PROVIDER_BY_ID[editing] : null;

  // 关闭弹窗后把焦点还给刚才打开它的方法卡片，键盘用户不会掉回页面顶端。
  useEffect(() => {
    if (editing === null) lastTriggerRef.current?.focus({ preventScroll: true });
  }, [editing]);

  const openEditor = (method: LoginMethod, trigger: HTMLButtonElement) => {
    lastTriggerRef.current = trigger;
    setEditing(method);
  };

  const closeEditor = () => setEditing(null);

  return (
    <RoleGate capability="manage_site" need={t('站点管理员')}>
      <div className="admin-page-head">
        <div>
          <h1>{t('登录设置')}</h1>
          <p>
            {t(
              '点击登录方式卡片，在弹窗中配置对应参数。开关自动保存到站点服务端，登录页对所有访客显示同一组方式。',
            )}
          </p>
        </div>
        <div className="admin-page-actions">
          <Link to="/admin/settings" className="btn btn-secondary btn-sm">
            <Icon name="arrow-left" size={14} /> {t('返回站点设置')}
          </Link>
        </div>
      </div>

      <div className="login-summary" role="group" aria-label={t('登录方式')}>
        <button
          type="button"
          data-login-method="email"
          aria-haspopup="dialog"
          className={`login-summary-card is-md is-on${editing === 'email' ? ' is-active' : ''}`}
          onClick={(event) => openEditor('email', event.currentTarget)}
        >
          <span className="login-summary-head">
            <span className="login-summary-icon">
              <Icon name="mail" size={20} />
            </span>
            <Badge tone="ok" dot>
              {t('已启用')}
            </Badge>
          </span>
          <span className="login-summary-copy">
            <strong>{t('邮箱与密码')}</strong>
            <p>{t('基础登录方式，含邮件通知与找回密码。')}</p>
          </span>
          <span className="login-summary-foot" aria-hidden="true">
            <span>{t('设置')}</span>
            <span className="login-summary-arrow">
              <Icon name="arrow-right" size={14} />
            </span>
          </span>
        </button>
        {AUTH_PROVIDER_IDS.map((id) => {
          const meta = PROVIDER_BY_ID[id];
          return (
            <button
              key={id}
              type="button"
              data-login-method={id}
              aria-haspopup="dialog"
              className={`login-summary-card is-md${auth[id].enabled ? ' is-on' : ''}${
                editing === id ? ' is-active' : ''
              }`}
              onClick={(event) => openEditor(id, event.currentTarget)}
            >
              <span className="login-summary-head">
                <span className="login-summary-icon">
                  <Icon name={meta.icon} size={20} />
                </span>
                <Badge tone={auth[id].enabled ? 'accent' : 'muted'} dot={auth[id].enabled}>
                  {auth[id].enabled ? t('已启用') : t('关闭')}
                </Badge>
              </span>
              <span className="login-summary-copy">
                <strong>{meta.name}</strong>
                <p>{meta.summary}</p>
              </span>
              <span className="login-summary-foot" aria-hidden="true">
                <span>{t('设置')}</span>
                <span className="login-summary-arrow">
                  <Icon name="arrow-right" size={14} />
                </span>
              </span>
            </button>
          );
        })}
      </div>

      <Modal
        open={editing !== null}
        title={editing === 'email' ? t('邮箱与密码') : editingProvider?.name ?? ''}
        description={
          editing === 'email'
            ? t('基础登录方式，含邮件通知与找回密码。')
            : editingProvider?.detail
        }
        onClose={closeEditor}
        width={editing === 'email' ? 840 : 720}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" onClick={closeEditor}>
              {t('完成')}
            </Button>
          </div>
        }
      >
        {editing === 'email' ? (
          <div className="form-stack">
            <div className="login-config-block">
              <div className="login-config-block-head">
                <div>
                  <h4>{t('邮件通知')}</h4>
                  <p>{t('找回密码靠邮件发出一次性链接；没有 SMTP 就没有找回密码。')}</p>
                </div>
                <Badge
                  tone={demo ? 'accent' : policy.data?.enabled ? 'ok' : 'muted'}
                  dot={!demo && !!policy.data?.enabled}
                >
                  {demo
                    ? t('演示模式')
                    : policy.data?.enabled
                      ? t('服务端已连通')
                      : t('服务端未配置')}
                </Badge>
              </div>
              <MailSettingsEditor
                value={mailSettings}
                onChange={(mail: MailSettings) => updateConfig({ mail })}
                password={mailPassword}
                onPasswordChange={setMailPassword}
                idPrefix="login-settings-mail"
                demo={demo}
                policy={policy.data ?? null}
                showStatus={false}
                showEnv={false}
              />
            </div>
          </div>
        ) : editingProvider ? (
          <div className="form-stack">
            <AuthProvidersEditor
              value={auth}
              onChange={(next) => updateConfig({ auth: next })}
              secrets={secrets}
              onSecretChange={(id, secret) => setSecrets((prev) => ({ ...prev, [id]: secret }))}
              idPrefix="login-settings"
              demo={demo}
              only={editingProvider.id}
              showEnv={false}
            />
            <Callout tone="info" icon="info">
              {t('登录页只显示必填项完整的方式。连接真实后端时，对应端点需要由服务端实现；演示模式可以直接模拟授权。')}
            </Callout>
          </div>
        ) : null}
      </Modal>

    </RoleGate>
  );
}
