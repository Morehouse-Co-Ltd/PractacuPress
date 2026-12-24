import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { IconName } from '../../components/Icon';
import type {
  PaymentInterfaceRecord,
  PaymentProviderId,
  PaymentProviderSettings,
  PaymentSettings,
} from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useTitle } from '../../lib/hooks';
import { useToast } from '../../lib/toast';
import { useMediaSrc } from '../../lib/assetUrl';
import { errorText, useT } from '../../lib/i18n';
import { providerIcon, providerLabel } from '../../lib/payments';
import {
  Badge,
  Button,
  Callout,
  EmptyState,
  Field,
  Input,
  Modal,
  PageLoading,
  Select,
  Textarea,
  Toggle,
} from '../../components/ui';
import { Icon } from '../../components/Icon';
import { RoleGate } from '../../components/Guards';
import {
  EMPTY_SETTINGS,
  normalizePaymentSettings,
  PROVIDER_HINT,
  PROVIDER_ORDER,
  SECRET_FIELDS,
  SECRET_LABELS,
} from './paymentAdminShared';

type ChoiceField = 'wechat_scene' | 'alipay_scene' | 'card_type';

type InterfaceChoice = { value: string; label: string };

type InterfaceChoiceConfig = {
  field: ChoiceField;
  choices: InterfaceChoice[];
};

const INTERFACE_CHOICES: Partial<Record<PaymentProviderId, InterfaceChoiceConfig>> = {
  wechat: {
    field: 'wechat_scene',
    choices: [
      { value: 'jsapi', label: 'JSAPI' },
      { value: 'h5', label: 'H5支付' },
      { value: 'native', label: 'Native支付' },
    ],
  },
  alipay: {
    field: 'alipay_scene',
    choices: [
      { value: 'jsapi', label: 'JSAPI支付' },
      { value: 'wap', label: '手机网站支付' },
      { value: 'page', label: '电脑网站支付' },
      { value: 'face', label: '当面付' },
    ],
  },
  epay: {
    field: 'card_type',
    choices: [
      { value: 'wxpay', label: '微信支付' },
      { value: 'alipay', label: '支付宝' },
      { value: 'qqpay', label: 'QQ钱包' },
    ],
  },
};

// Fields the backend checks before an enabled interface can be offered at checkout.
const PROVIDER_FIELDS: Record<PaymentProviderId, string[]> = {
  stripe: [],
  paypal: ['client_id'],
  wechat: ['app_id', 'mchid', 'serial_no'],
  alipay: ['app_id'],
  epay: ['gateway_url', 'pid'],
};

const PROVIDER_REQUIRED_SECRETS: Record<PaymentProviderId, string[]> = {
  stripe: ['secret_key'],
  paypal: ['client_secret'],
  wechat: ['private_key', 'api_v3_key', 'platform_public_key'],
  alipay: ['private_key', 'public_key'],
  epay: ['key'],
};

function interfaceAdded(id: PaymentProviderId, settings: PaymentSettings, configured: Record<string, boolean>): boolean {
  const provider = settings.providers[id];
  if (!provider) return false;
  if (provider.enabled) return true;
  // A disabled interface remains listed after credentials were saved, so its
  // configuration is not lost when the operator turns it off for a while.
  return (SECRET_FIELDS[id] ?? []).some((field) => Boolean(configured[`${id}.${field}`]));
}

function interfaceReady(
  record: PaymentInterfaceRecord,
  settings: PaymentSettings,
  configured: Record<string, boolean>,
): boolean {
  const id = record.provider;
  const provider = settings.providers[id];
  if (!provider?.enabled) return false;
  for (const field of PROVIDER_FIELDS[id] ?? []) {
    const value = (provider as unknown as Record<string, unknown>)[field];
    if (typeof value !== 'string' || value.trim() === '') return false;
  }
  const requiredSecrets = id === 'epay'
    ? (interfaceAlgorithmValue(record.algorithm) === 'v2'
      ? ['merchant_private_key', 'platform_public_key']
      : ['key'])
    : PROVIDER_REQUIRED_SECRETS[id] ?? [];
  for (const field of requiredSecrets) {
    if (!configured[`${id}.${field}`]) return false;
  }
  // OpenID is only required for the JSAPI flow. Keep this in sync with resolvePayer.
  if (id === 'wechat' && record.option === 'jsapi' && !configured[`${id}.app_secret`]) {
    return false;
  }
  // H5支付链接只能从商户平台已配置的 H5 支付域名页面跳转，域名未填写时不视为可用。
  if (id === 'wechat' && record.option === 'h5' && !provider.wechat_h5_domain?.trim()) {
    return false;
  }
  return true;
}

function interfaceAlgorithmValue(value: string | undefined): 'v1' | 'v2' {
  return value === 'v2' ? 'v2' : 'v1';
}

function epaySecretFields(algorithm: 'v1' | 'v2'): string[] {
  return algorithm === 'v2'
    ? ['merchant_public_key', 'merchant_private_key', 'platform_public_key']
    : ['key'];
}

function selectedChoiceValue(id: PaymentProviderId, provider: PaymentProviderSettings): string {
  const config = INTERFACE_CHOICES[id];
  if (!config) return '';
  const raw = String((provider as unknown as Record<string, unknown>)[config.field] ?? '');
  if (config.choices.some((choice) => choice.value === raw)) return raw;
  return config.choices[0]?.value ?? '';
}

/** Epay v1/v2 支持同时勾选多个支付方式；旧记录只有单个 option，仍按一个方式读取。 */
function epayOptionsOfRecord(record?: PaymentInterfaceRecord): string[] {
  if (!record) return [];
  const selected = record.options?.length ? record.options : record.option ? [record.option] : [];
  return INTERFACE_CHOICES.epay?.choices.map((choice) => choice.value).filter((value) => selected.includes(value)) ?? [];
}

function withEpayOptions(
  provider: PaymentProviderSettings,
  options: string[],
): PaymentProviderSettings {
  return {
    ...provider,
    // One explicit method keeps Epay's direct channel; multiple methods omit type
    // so the aggregated Epay cashier lets the buyer choose among them.
    card_type: options.length === 1 ? options[0] : '',
  };
}

function withInterfaceOption(
  id: PaymentProviderId,
  provider: PaymentProviderSettings,
  option: string,
): PaymentProviderSettings {
  const config = INTERFACE_CHOICES[id];
  if (!config) return { ...provider };
  const next = { ...provider } as Record<string, unknown>;
  next[config.field] = option;
  if (id === 'wechat') {
    next.wechat_jsapi_disabled = option !== 'jsapi';
    next.wechat_h5_disabled = option !== 'h5';
  }
  return next as unknown as PaymentProviderSettings;
}

function interfaceOptionLabel(id: PaymentProviderId, option: string | undefined): string {
  if (!option) return '';
  const config = INTERFACE_CHOICES[id];
  if (!config) return '';
  return config.choices.find((choice) => choice.value === option)?.label ?? '';
}

function newInterfaceID(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  return `interface-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

function PaymentInterfaceImage({ url, id }: { url?: string; id: PaymentProviderId }) {
  const media = useMediaSrc(url);
  if (url && media.src && !media.failed) {
    return <img className="pay-interface-image" src={media.src} alt="" />;
  }
  return <Icon name={providerIcon(id) as IconName} size={17} />;
}

/**
 * 「支付与订单 → 支付接口」：用现有支付设置中的 provider 记录作为接口清单。
 * 弹窗同时负责图片、接口类型、产品选项以及所选产品对应的配置。
 */
export function PaymentsInterfacesPage() {
  return (
    <RoleGate capability="manage_site" need="站点管理员">
      <PaymentInterfacesInner />
    </RoleGate>
  );
}

function PaymentInterfacesInner() {
  const t = useT();
  useTitle(t('支付接口'));
  const backend = useBackend();
  const toast = useToast();
  const { me } = useAuth();
  const siteId = me?.site_id ?? '';
  const [settings, setSettings] = useState<PaymentSettings>(EMPTY_SETTINGS);
  const [configured, setConfigured] = useState<Record<string, boolean>>({});
  const [revision, setRevision] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [modalOpen, setModalOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [draftProvider, setDraftProvider] = useState<PaymentProviderId>('stripe');
  const [draft, setDraft] = useState<PaymentProviderSettings>({ enabled: false });
  const [draftOption, setDraftOption] = useState('');
  const [draftEpayOptions, setDraftEpayOptions] = useState<string[]>([]);
  const [draftImageUrl, setDraftImageUrl] = useState('');
  const [draftAlgorithm, setDraftAlgorithm] = useState<'v1' | 'v2'>('v1');
  const [secretDrafts, setSecretDrafts] = useState<Record<string, string>>({});
  const [clearSecrets, setClearSecrets] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState('');
  const [saveError, setSaveError] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<PaymentInterfaceRecord | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState('');
  const imageInputRef = useRef<HTMLInputElement>(null);

  const load = useCallback(async () => {
    if (!siteId || typeof backend.adminPaymentSettings !== 'function') {
      setError(t('当前后端未启用支付模块。'));
      setLoading(false);
      return;
    }
    setLoading(true);
    setError('');
    try {
      const saved = await backend.adminPaymentSettings(siteId);
      setSettings(normalizePaymentSettings(saved.settings));
      setConfigured(saved.secrets_configured ?? {});
      setRevision(saved.revision);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setLoading(false);
    }
  }, [backend, siteId, t]);

  useEffect(() => {
    void load();
  }, [load]);

  const paymentInterfaces = useMemo<PaymentInterfaceRecord[]>(() => {
    const stored = settings.payment_interfaces ?? [];
    const covered = new Set(stored.map((item) => item.provider));
    const derived = PROVIDER_ORDER
      .filter((id) => !covered.has(id) && interfaceAdded(id, settings, configured))
      .map((id) => {
        const provider = settings.providers[id] ?? { enabled: false };
        const option = selectedChoiceValue(id, provider);
        const algorithm = id === 'epay' ? interfaceAlgorithmValue(provider.epay_algorithm) : undefined;
        return {
          id: `legacy-${id}`,
          provider: id,
          option: option || undefined,
          ...(id === 'epay' && option ? { options: [option] } : {}),
          image_url: provider.image_url || undefined,
          ...(algorithm ? { algorithm } : {}),
        } as PaymentInterfaceRecord;
      });
    return [...stored, ...derived];
  }, [configured, settings]);

  const optionTaken = (
    id: PaymentProviderId,
    option: string,
    exceptId: string | null = null,
  ): boolean => paymentInterfaces.some(
    (item) => item.provider === id && item.id !== exceptId && (
      id === 'epay' ? epayOptionsOfRecord(item).includes(option) : (item.option ?? '') === option
    ),
  );

  const firstFreeOption = (id: PaymentProviderId): string => {
    const config = INTERFACE_CHOICES[id];
    if (!config) return '';
    return config.choices.find((choice) => !optionTaken(id, choice.value))?.value ?? '';
  };

  const secretFields = useMemo(
    () => {
      if (draftProvider === 'epay') return epaySecretFields(draftAlgorithm);
      return (SECRET_FIELDS[draftProvider] ?? []).filter(
        (field) => !(draftProvider === 'wechat' && field === 'app_secret' && draftOption !== 'jsapi'),
      );
    },
    [draftAlgorithm, draftOption, draftProvider],
  );

  const resetDraftState = (id: PaymentProviderId, record?: PaymentInterfaceRecord) => {
    setSecretDrafts({});
    setClearSecrets([]);
    setSaveError('');
    setUploadError('');
    setDraftProvider(id);
    const nextAlgorithm = id === 'epay'
      ? interfaceAlgorithmValue(record?.algorithm ?? settings.providers[id]?.epay_algorithm)
      : 'v1';
    setDraftAlgorithm(nextAlgorithm);
    const providerDraft = { ...(settings.providers[id] ?? { enabled: false }) };
    if (id === 'epay') providerDraft.epay_algorithm = nextAlgorithm;
    setDraft(providerDraft);
    const nextOption = record ? record.option ?? '' : firstFreeOption(id);
    setDraftOption(id === 'epay' ? '' : nextOption);
    setDraftEpayOptions(id === 'epay' ? epayOptionsOfRecord(record) : []);
    if (id === 'epay' && !record && nextOption) setDraftEpayOptions([nextOption]);
    setDraftImageUrl(record ? record.image_url ?? '' : settings.providers[id]?.image_url ?? '');
  };

  const openAdd = () => {
    const first = PROVIDER_ORDER.find((id) => {
      if (id === 'stripe') return !paymentInterfaces.some((item) => item.provider === 'stripe');
      const config = INTERFACE_CHOICES[id];
      return !config || config.choices.some((choice) => !optionTaken(id, choice.value));
    }) ?? PROVIDER_ORDER[0];
    setEditingId(null);
    resetDraftState(first);
    setModalOpen(true);
  };

  const openEdit = (record: PaymentInterfaceRecord) => {
    setEditingId(record.id);
    resetDraftState(record.provider, record);
    setModalOpen(true);
  };

  const closeModal = () => {
    if (saving || uploading) return;
    setModalOpen(false);
  };

  const updateDraft = (patch: Partial<PaymentProviderSettings>) => {
    setDraft((previous) => ({ ...previous, ...patch }));
  };

  const selectProvider = (id: PaymentProviderId) => {
    if (editingId) return;
    resetDraftState(id);
  };

  const selectOption = (value: string) => {
    if (draftProvider === 'epay') {
      if (optionTaken('epay', value, editingId)) return;
      setDraftEpayOptions((previous) => (
        previous.includes(value) ? previous.filter((item) => item !== value) : [...previous, value]
      ));
      return;
    }
    if (optionTaken(draftProvider, value, editingId)) return;
    const config = INTERFACE_CHOICES[draftProvider];
    if (!config) return;
    setDraftOption(value);
    setDraft((previous) => {
      const next: Record<string, unknown> = { ...previous };
      next[config.field] = value;
      if (draftProvider === 'wechat') {
        next.wechat_jsapi_disabled = value !== 'jsapi';
        next.wechat_h5_disabled = value !== 'h5';
      }
      return next as unknown as PaymentProviderSettings;
    });
  };

  const selectAlgorithm = (value: 'v1' | 'v2') => {
    setDraftAlgorithm(value);
    setDraft((previous) => ({ ...previous, epay_algorithm: value }));
  };

  const updateSecret = (key: string, value: string) => {
    setSecretDrafts((previous) => ({ ...previous, [key]: value }));
    if (value.trim()) {
      setClearSecrets((previous) => previous.filter((item) => item !== key));
    }
  };

  const toggleClearSecret = (key: string, checked: boolean) => {
    setClearSecrets((previous) => (
      checked ? Array.from(new Set([...previous, key])) : previous.filter((item) => item !== key)
    ));
    if (checked) {
      setSecretDrafts((previous) => ({ ...previous, [key]: '' }));
    }
  };

  const uploadImage = async (file: File) => {
    setUploadError('');
    if (!file.type.startsWith('image/')) {
      setUploadError(t('请选择图片文件（PNG / JPEG / WebP / GIF）。'));
      return;
    }
    if (typeof backend.upload !== 'function') {
      setUploadError(t('当前后端不支持图片上传。'));
      return;
    }
    setUploading(true);
    try {
      const asset = await backend.upload(file, 'site');
      if (!asset.url) throw new Error(t('服务端没有返回图片地址。'));
      setDraftImageUrl(asset.url);
      toast.push('ok', t('图片已上传'));
    } catch (err) {
      setUploadError(errorText(err));
    } finally {
      setUploading(false);
      if (imageInputRef.current) imageInputRef.current.value = '';
    }
  };

  const saveInterface = async () => {
    if (!siteId || saving || uploading) return;
    if (typeof backend.savePaymentSettings !== 'function') {
      setSaveError(t('当前后端不支持保存支付设置。'));
      return;
    }
    const choiceConfig = INTERFACE_CHOICES[draftProvider];
    const selectedEpayOptions = INTERFACE_CHOICES.epay?.choices
      .map((choice) => choice.value)
      .filter((value) => draftEpayOptions.includes(value)) ?? [];
    const selectedOptions = draftProvider === 'epay'
      ? selectedEpayOptions
      : (draftOption ? [draftOption] : []);
    if (choiceConfig && (selectedOptions.length === 0 || selectedOptions.some(
      (option) => optionTaken(draftProvider, option, editingId),
    ))) {
      setSaveError(t('该支付方式已添加，请选择其他支付方式。'));
      return;
    }
    if (draftProvider === 'stripe' && editingId === null && paymentInterfaces.some((item) => item.provider === 'stripe')) {
      setSaveError(t('银行卡支付已添加，无需重复添加。'));
      return;
    }
    if (editingId !== null && !paymentInterfaces.some((item) => item.id === editingId)) return;
    setSaving(true);
    setSaveError('');
    let nextProvider = { ...draft };
    if (choiceConfig) {
      nextProvider = draftProvider === 'epay'
        ? withEpayOptions(nextProvider, selectedOptions)
        : withInterfaceOption(draftProvider, nextProvider, draftOption);
    }
    if (draftProvider === 'epay') nextProvider.epay_algorithm = draftAlgorithm;
    if (editingId === null) nextProvider.enabled = true;
    const nextInterfaces: PaymentInterfaceRecord[] = editingId === null
      ? [
          ...paymentInterfaces,
          {
            id: newInterfaceID(),
            provider: draftProvider,
            image_url: draftImageUrl || undefined,
            ...(draftProvider === 'epay'
              ? { options: selectedEpayOptions, algorithm: draftAlgorithm }
              : { option: draftOption || undefined }),
          },
        ]
      : paymentInterfaces.map((item) => item.id === editingId
        ? {
            ...item,
            image_url: draftImageUrl || undefined,
            ...(draftProvider === 'epay'
              ? { option: undefined, options: selectedEpayOptions, algorithm: draftAlgorithm }
              : { option: draftOption || undefined }),
          }
        : item);
    const nextSettings: PaymentSettings = {
      ...settings,
      payment_interfaces: nextInterfaces,
      providers: {
        ...settings.providers,
        [draftProvider]: nextProvider,
      },
    };
    const secrets: Record<string, string> = {};
    for (const field of secretFields) {
      const key = `${draftProvider}.${field}`;
      const value = (secretDrafts[key] ?? '').trim();
      if (value) secrets[key] = value;
    }
    try {
      const saved = await backend.savePaymentSettings(siteId, {
        settings: nextSettings,
        secrets,
        clear_secrets: clearSecrets,
        revision,
      });
      setSettings(normalizePaymentSettings(saved.settings));
      setConfigured(saved.secrets_configured ?? {});
      setRevision(saved.revision);
      setModalOpen(false);
      toast.push('ok', t(editingId === null ? '支付接口已添加' : '支付接口已保存'));
    } catch (err) {
      setSaveError(errorText(err));
    } finally {
      setSaving(false);
    }
  };

  const openDeleteConfirm = (record: PaymentInterfaceRecord) => {
    if (saving || uploading || deleting) return;
    setDeleteError('');
    setDeleteTarget(record);
  };

  const cancelDelete = () => {
    if (deleting) return;
    setDeleteError('');
    setDeleteTarget(null);
  };

  /**
   * 删除一张支付接口卡片。渠道参数和密钥在所有同渠道卡片之间共享，因此只有
   * 最后一张卡片被删除时才清除渠道配置与密钥；还有其它卡片时只移除所选方式，
   * 并把渠道上保存的选中项调整到剩余卡片，避免结账时继续使用被删方式。
   */
  const deleteInterface = async () => {
    if (!deleteTarget || deleting) return;
    if (!siteId || typeof backend.savePaymentSettings !== 'function') {
      setDeleteError(t('当前后端不支持保存支付设置。'));
      return;
    }
    const record = deleteTarget;
    setDeleting(true);
    setDeleteError('');
    const nextInterfaces = paymentInterfaces.filter((item) => item.id !== record.id);
    const remainingForProvider = nextInterfaces.filter((item) => item.provider === record.provider);
    const nextProviders = { ...settings.providers };
    let keysToClear: string[] = [];
    if (remainingForProvider.length === 0) {
      delete nextProviders[record.provider];
      keysToClear = (SECRET_FIELDS[record.provider] ?? []).map((field) => `${record.provider}.${field}`);
    } else {
      const representative = remainingForProvider[remainingForProvider.length - 1];
      let provider = { ...(settings.providers[record.provider] ?? { enabled: false }) };
      if (INTERFACE_CHOICES[record.provider] && record.provider !== 'epay') {
        provider = withInterfaceOption(record.provider, provider, representative.option ?? '');
      }
      if (record.provider === 'epay') {
        provider.epay_algorithm = interfaceAlgorithmValue(
          representative.algorithm ?? provider.epay_algorithm,
        );
        const remainingEpayOptions = INTERFACE_CHOICES.epay?.choices
          .map((choice) => choice.value)
          .filter((value) => remainingForProvider.some((item) => epayOptionsOfRecord(item).includes(value))) ?? [];
        provider = withEpayOptions(provider, remainingEpayOptions);
      }
      if (record.provider === 'wechat') {
        provider.wechat_jsapi_disabled = !remainingForProvider.some((item) => item.option === 'jsapi');
        provider.wechat_h5_disabled = !remainingForProvider.some((item) => item.option === 'h5');
      }
      nextProviders[record.provider] = provider;
    }
    try {
      const saved = await backend.savePaymentSettings(siteId, {
        settings: {
          ...settings,
          payment_interfaces: nextInterfaces,
          providers: nextProviders,
        },
        secrets: {},
        clear_secrets: keysToClear,
        revision,
      });
      setSettings(normalizePaymentSettings(saved.settings));
      setConfigured(saved.secrets_configured ?? {});
      setRevision(saved.revision);
      setDeleteTarget(null);
      toast.push('ok', t('支付配置已删除'));
    } catch (err) {
      setDeleteError(errorText(err));
    } finally {
      setDeleting(false);
    }
  };

  const renderSecretFields = () => secretFields.map((field) => {
    const key = `${draftProvider}.${field}`;
    const isConfigured = Boolean(configured[key]);
    // 需要粘贴 PEM / Base64 证书材料的密钥使用多行文本框；微信的 APIv3 密钥是
    // 32 位字母数字串，必须使用单行文本框，避免粘贴时把换行一起带进密钥。
    const alipayKey = draftProvider === 'alipay' && ['private_key', 'public_key'].includes(field);
    const multiline = (
      alipayKey ||
      (draftProvider === 'wechat' && ['private_key', 'platform_public_key'].includes(field)) ||
      (draftProvider === 'epay' && draftAlgorithm === 'v2' &&
        ['merchant_public_key', 'merchant_private_key', 'platform_public_key'].includes(field))
    );
    const label = draftProvider === 'epay'
      ? ({
          key: t('商户密钥'),
          merchant_public_key: t('商户公钥'),
          merchant_private_key: t('商户私钥'),
          platform_public_key: t('平台公钥'),
        }[field] ?? t(SECRET_LABELS[field] ?? field))
      : t(SECRET_LABELS[field] ?? field);
    const alipayHint = draftProvider === 'alipay'
      ? (field === 'private_key'
        ? t('粘贴应用私钥，使用 RSA2（SHA256WithRSA）；支持 PKCS8（BEGIN PRIVATE KEY）与 PKCS1（BEGIN RSA PRIVATE KEY）格式。')
        : t('粘贴支付宝公钥，支持 PEM 或纯 Base64（BEGIN PUBLIC KEY）。'))
      : '';
    const wechatHint = draftProvider === 'wechat'
      ? ({
          private_key: t('商户 API 证书私钥（apiclient_key.pem），支持 PKCS#8 / PKCS#1 PEM 或纯 Base64，用于 APIv3 请求签名。'),
          api_v3_key: t('商户平台设置的 32 位 APIv3 密钥，用于解密支付成功回调通知。'),
          platform_public_key: t('推荐粘贴微信支付公钥（BEGIN PUBLIC KEY）；平台证书模式可粘贴平台证书（BEGIN CERTIFICATE）。用于应答与回调验签。'),
          app_secret: t('公众号 AppSecret，用于网页授权获取付款用户 OpenID，仅 JSAPI 支付需要。'),
        }[field] ?? '')
      : '';
    const fieldHint = alipayHint || wechatHint;
    const hint = fieldHint
      ? `${fieldHint}${isConfigured ? ` ${t('已配置；留空保持不变。')}` : ''}`
      : (isConfigured ? t('已配置；留空保持不变。') : t('尚未配置。'));
    const placeholder = alipayKey
      ? (isConfigured
        ? '••••••••'
        : field === 'private_key'
          ? '-----BEGIN PRIVATE KEY-----\n...\n-----END PRIVATE KEY-----'
          : '-----BEGIN PUBLIC KEY-----\n...\n-----END PUBLIC KEY-----')
      : (isConfigured ? '••••••••' : draftProvider === 'wechat' && field === 'api_v3_key' ? t('32 位字母数字组合') : '');
    return (
      <Field
        key={field}
        label={label}
        hint={hint}
      >
        <div className={`pay-secret-row${multiline ? ' pay-secret-row-textarea' : ''}`}>
          {multiline ? (
            <Textarea
              rows={alipayKey ? 7 : 4}
              className="pay-secret-textarea"
              value={secretDrafts[key] ?? ''}
              onChange={(event) => updateSecret(key, event.target.value)}
              placeholder={placeholder}
              autoComplete="off"
              spellCheck={false}
            />
          ) : (
            <Input
              type="password"
              value={secretDrafts[key] ?? ''}
              onChange={(event) => updateSecret(key, event.target.value)}
              placeholder={placeholder}
              autoComplete="new-password"
            />
          )}
          {isConfigured ? (
            <label className="pay-clear">
              <input
                type="checkbox"
                checked={clearSecrets.includes(key)}
                onChange={(event) => toggleClearSecret(key, event.target.checked)}
              />
              {t('清除')}
            </label>
          ) : null}
        </div>
      </Field>
    );
  });

  const renderWeChatFields = () => {
    const option = draftOption;
    return (
      <>
        {option === 'jsapi' ? (
          <div style={{ gridColumn: '1 / -1' }}>
            <Callout tone="info" icon="message">
              {t('JSAPI 支付须使用已认证的服务号（或政府、媒体类型的公众号）的 AppID，并先在商户平台完成 AppID 绑定、开通 JSAPI 支付权限。')}
            </Callout>
          </div>
        ) : null}
        {option === 'h5' ? (
          <div style={{ gridColumn: '1 / -1' }}>
            <Callout tone="info" icon="message">
              {t('H5 支付仅支持在手机浏览器（非微信客户端）中使用，不支持在 App 内使用；微信内请使用 JSAPI 支付。请先在商户平台开通 H5 支付权限、完成 AppID 绑定并配置 H5 支付域名。')}
            </Callout>
          </div>
        ) : null}
        {option === 'native' ? (
          <div style={{ gridColumn: '1 / -1' }}>
            <Callout tone="info" icon="message">
              {t('Native 支付为商户提供在 PC 端网页浏览器中使用微信支付收款的能力。支持的主体类型：个体工商户、企业、事业单位、政府机关、社会组织；应用须为已认证的服务号、政府或媒体类型的公众号、小程序或移动应用。请先在商户平台开通 Native 支付权限并完成 AppID 授权绑定。')}
            </Callout>
          </div>
        ) : null}
        <Field
          label={option === 'jsapi' ? t('公众号 AppID') : t('AppID')}
          hint={
            option === 'jsapi'
              ? t('须为已认证的服务号或政府/媒体类型公众号 AppID，并已与商户号绑定。')
              : option === 'h5' || option === 'native'
                ? t('可使用已认证的服务号、政府/媒体类型公众号、小程序或移动应用的 AppID，并须与商户号完成绑定。')
                : undefined
          }
        >
          <Input value={draft.app_id ?? ''} onChange={(event) => updateDraft({ app_id: event.target.value })} />
        </Field>
        <Field
          label={t('商户号 mchid')}
          hint={
            option === 'jsapi'
              ? t('须已开通 JSAPI 支付权限，并与上面的公众号 AppID 完成绑定。')
              : option === 'h5'
                ? t('须已开通 H5 支付权限，并与上面的 AppID 完成绑定。')
                : option === 'native'
                  ? t('须已开通 Native 支付权限，并与上面的 AppID 完成绑定。')
                  : undefined
          }
        >
          <Input value={draft.mchid ?? ''} onChange={(event) => updateDraft({ mchid: event.target.value })} />
        </Field>
        <Field label={t('商户证书序列号')}>
          <Input value={draft.serial_no ?? ''} onChange={(event) => updateDraft({ serial_no: event.target.value })} />
        </Field>
        <Field
          label={t('微信支付公钥 ID')}
          hint={t('使用微信支付公钥验签时填写公钥详情页中的 PUB_KEY_ID_… 公钥 ID；平台证书模式验签时可留空。用于应答与回调验签。')}
        >
          <Input
            value={draft.wechat_public_key_id ?? ''}
            onChange={(event) => updateDraft({ wechat_public_key_id: event.target.value })}
            placeholder="PUB_KEY_ID_..."
            maxLength={200}
          />
        </Field>
        {option === 'jsapi' ? (
          <>
            <Field
              label={t('JSAPI 支付授权目录')}
              hint={t('商户平台“产品中心 → 开发配置 → 支付授权目录”中的配置，须以 / 结尾且与当前支付页面的协议、域名和目录一致；最多 5 个，不支持 IP。')}
            >
              <Input
                value={draft.wechat_jsapi_auth_dir ?? ''}
                onChange={(event) => updateDraft({ wechat_jsapi_auth_dir: event.target.value })}
                placeholder="https://example.com/pay/"
                maxLength={500}
              />
            </Field>
            <Field
              label={t('JSAPI 网页授权域名')}
              hint={t('公众平台“设置与开发 → 公众号设置 → 功能设置 → 网页授权域名”中的配置，用于获取付款用户 OpenID；与支付授权目录分开配置。')}
            >
              <Input
                value={draft.wechat_jsapi_oauth_domain ?? ''}
                onChange={(event) => updateDraft({ wechat_jsapi_oauth_domain: event.target.value })}
                placeholder="example.com"
                maxLength={500}
              />
            </Field>
          </>
        ) : null}
        {option === 'h5' ? (
          <Field
            label={t('H5支付域名')}
            hint={t('商户平台“产品中心 → 开发配置 → H5支付”中的域名，不含 http://、https:// 或路径；须与支付发起页及 redirect_url 的域名完全一致（区分大小写，最多 5 个）。')}
          >
            <Input
              value={draft.wechat_h5_domain ?? ''}
              onChange={(event) => updateDraft({ wechat_h5_domain: event.target.value })}
              placeholder="pay.example.com"
              maxLength={500}
            />
          </Field>
        ) : null}
        {renderSecretFields()}
      </>
    );
  };

  const renderAlipayFields = () => {
    const option = draftOption;
    return (
      <>
        <Field label={t('应用 App ID')}>
          <Input value={draft.app_id ?? ''} onChange={(event) => updateDraft({ app_id: event.target.value })} />
        </Field>
        <Field label={t('沙箱')}>
          <Toggle
            checked={Boolean(draft.sandbox)}
            onChange={(checked) => updateDraft({ sandbox: checked })}
            label={t('沙箱环境')}
          />
        </Field>
        {option === 'jsapi' || option === 'face' ? (
          <Field
            label={t('卖家支付宝用户 ID')}
            hint={t('选填；收款支付宝账号的 2088 开头用户 ID，留空则收款到签约账号。')}
          >
            <Input
              value={draft.alipay_seller_id ?? ''}
              onChange={(event) => updateDraft({ alipay_seller_id: event.target.value })}
              placeholder="2088..."
              maxLength={500}
            />
          </Field>
        ) : null}
        {option === 'jsapi' ? (
          <>
            <Field
              label={t('小程序 AppID')}
              hint={t('JSAPI 支付使用的 op_app_id，填写实际唤起支付宝收银台的小程序 AppID；留空时使用应用 AppID。')}
            >
              <Input
                value={draft.alipay_op_app_id ?? ''}
                onChange={(event) => updateDraft({ alipay_op_app_id: event.target.value })}
                placeholder="2021000000000000"
                maxLength={500}
              />
            </Field>
            <Field
              label={t('支付宝 JSAPI 授权域名')}
              hint={t('支付宝开放平台配置的授权回调域名，用于网页授权获取买家 user_id。')}
            >
              <Input
                value={draft.alipay_jsapi_domain ?? ''}
                onChange={(event) => updateDraft({ alipay_jsapi_domain: event.target.value })}
                placeholder="pay.example.com"
                maxLength={500}
              />
            </Field>
          </>
        ) : null}
        {option === 'wap' ? (
          <Field
            label={t('手机网站支付域名')}
            hint={t('支付宝开放平台配置的手机网站支付域名；填写不带协议和路径的完整域名。')}
          >
            <Input
              value={draft.alipay_wap_domain ?? ''}
              onChange={(event) => updateDraft({ alipay_wap_domain: event.target.value })}
              placeholder="m.example.com"
              maxLength={500}
            />
          </Field>
        ) : null}
        {option === 'page' ? (
          <Field
            label={t('电脑网站支付域名')}
            hint={t('支付宝开放平台配置的电脑网站支付域名；填写不带协议和路径的完整域名。')}
          >
            <Input
              value={draft.alipay_page_domain ?? ''}
              onChange={(event) => updateDraft({ alipay_page_domain: event.target.value })}
              placeholder="example.com"
              maxLength={500}
            />
          </Field>
        ) : null}
        {option === 'face' ? (
          <>
            <div style={{ gridColumn: '1 / -1' }}>
              <Callout tone="info" icon="credit-card">
                {t('当面付为付款码支付：顾客在手机上打开支付宝出示付款码，收银员用扫码枪扫描或输入付款码数字后提交。请先在支付宝开放平台签约当面付并配置线下门店、终端。')}
              </Callout>
            </div>
            <Field
              label={t('当面付门店编号')}
              hint={t('选填；当面付门店编号 store_id，会随付款码支付请求传给支付宝。')}
            >
              <Input
                value={draft.alipay_store_id ?? ''}
                onChange={(event) => updateDraft({ alipay_store_id: event.target.value })}
                maxLength={500}
              />
            </Field>
            <Field label={t('当面付终端号')} hint={t('选填；机具终端编号 terminal_id。')}>
              <Input
                value={draft.alipay_terminal_id ?? ''}
                onChange={(event) => updateDraft({ alipay_terminal_id: event.target.value })}
                maxLength={500}
              />
            </Field>
          </>
        ) : null}
        {renderSecretFields()}
      </>
    );
  };

  const renderCardFields = () => (
    <>
      <div style={{ gridColumn: '1 / -1' }}>
        <Callout tone="info" icon="credit-card">
          {t('借记卡与信用卡已合并为同一接口，支持中国银联、Visa、Mastercard、JCB、American Express；Stripe 会根据卡号自动识别卡组织，无需另行选择。')}
        </Callout>
      </div>
      <Field
        label={t('Secret Key')}
        hint={configured[`${draftProvider}.secret_key`]
          ? t('已配置；留空保持不变。')
          : t('尚未配置。')}
      >
        <div className="pay-secret-row">
          <Input
            type="password"
            value={secretDrafts[`${draftProvider}.secret_key`] ?? ''}
            onChange={(event) => updateSecret(`${draftProvider}.secret_key`, event.target.value)}
            placeholder={configured[`${draftProvider}.secret_key`] ? '••••••••' : ''}
            autoComplete="new-password"
          />
          {configured[`${draftProvider}.secret_key`] ? (
            <label className="pay-clear">
              <input
                type="checkbox"
                checked={clearSecrets.includes(`${draftProvider}.secret_key`)}
                onChange={(event) => toggleClearSecret(`${draftProvider}.secret_key`, event.target.checked)}
              />
              {t('清除')}
            </label>
          ) : null}
        </div>
      </Field>
      <Field
        label={t('Webhook Secret')}
        hint={configured[`${draftProvider}.webhook_secret`]
          ? t('已配置；留空保持不变。')
          : t('尚未配置。')}
      >
        <div className="pay-secret-row">
          <Input
            type="password"
            value={secretDrafts[`${draftProvider}.webhook_secret`] ?? ''}
            onChange={(event) => updateSecret(`${draftProvider}.webhook_secret`, event.target.value)}
            placeholder={configured[`${draftProvider}.webhook_secret`] ? '••••••••' : ''}
            autoComplete="new-password"
          />
          {configured[`${draftProvider}.webhook_secret`] ? (
            <label className="pay-clear">
              <input
                type="checkbox"
                checked={clearSecrets.includes(`${draftProvider}.webhook_secret`)}
                onChange={(event) => toggleClearSecret(`${draftProvider}.webhook_secret`, event.target.checked)}
              />
              {t('清除')}
            </label>
          ) : null}
        </div>
      </Field>
      <Field label={t('测试模式')} hint={t('使用 sk_test_ 密钥时自动进入测试模式。')}>
        <Toggle
          checked={Boolean(draft.sandbox)}
          onChange={(checked) => updateDraft({ sandbox: checked })}
          label={t('测试模式')}
        />
      </Field>
    </>
  );

  const renderPayPalFields = () => (
    <>
      <Field label={t('Client ID')}>
        <Input value={draft.client_id ?? ''} onChange={(event) => updateDraft({ client_id: event.target.value })} />
      </Field>
      <Field label={t('沙箱')}>
        <Toggle
          checked={Boolean(draft.sandbox)}
          onChange={(checked) => updateDraft({ sandbox: checked })}
          label={t('沙箱环境')}
        />
      </Field>
      {renderSecretFields()}
    </>
  );

  const renderEpayFields = () => (
    <>
      <Field label={t('网关地址')}>
        <Input
          value={draft.gateway_url ?? ''}
          onChange={(event) => updateDraft({ gateway_url: event.target.value })}
          placeholder="https://pay.yhdzz.cn"
        />
      </Field>
      <Field label={t('商户号 PID')}>
        <Input value={draft.pid ?? ''} onChange={(event) => updateDraft({ pid: event.target.value })} />
      </Field>
      {renderSecretFields()}
    </>
  );

  const renderProviderFields = () => {
    switch (draftProvider) {
      case 'wechat':
        return renderWeChatFields();
      case 'alipay':
        return renderAlipayFields();
      case 'stripe':
        return renderCardFields();
      case 'paypal':
        return renderPayPalFields();
      case 'epay':
        return renderEpayFields();
      default:
        return null;
    }
  };

  if (loading) return <PageLoading label={t('正在载入支付接口')} />;
  if (error) {
    return (
      <div className="shell shell-narrow">
        <EmptyState icon="credit-card" title={t('无法读取支付接口')} body={error} />
      </div>
    );
  }

  const choiceConfig = INTERFACE_CHOICES[draftProvider];
  const chosenOption = draftOption;
  const stripeAlreadyAdded = draftProvider === 'stripe'
    && editingId === null
    && paymentInterfaces.some((item) => item.provider === 'stripe');
  const canSaveOption = !stripeAlreadyAdded && (!choiceConfig || (
    draftProvider === 'epay'
      ? draftEpayOptions.length > 0 && draftEpayOptions.every(
          (option) => !optionTaken(draftProvider, option, editingId),
        )
      : Boolean(draftOption && !optionTaken(draftProvider, draftOption, editingId))
  ));
  const configDialogClass = [
    'pay-interface-config-modal',
    draftProvider === 'wechat' || draftProvider === 'alipay' || draftProvider === 'epay'
      ? 'is-uniform-height'
      : '',
    draftProvider === 'wechat' || draftProvider === 'alipay' || (draftProvider === 'epay' && draftAlgorithm === 'v2')
      ? 'is-scrolling'
      : '',
  ].filter(Boolean).join(' ');

  return (
    <div className="admin-page payments-page">
      <header className="admin-page-head">
        <div>
          <p className="eyebrow">Payments</p>
          <h1>{t('支付接口')}</h1>
          <p className="muted">{t('管理站点使用的支付接口；可以编辑接口图片、支付方式和对应的配置参数。')}</p>
        </div>
        <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
          <Badge tone={settings.enabled ? 'ok' : 'warn'}>
            {settings.enabled ? t('已启用') : t('已停用')}
          </Badge>
          <Badge tone="accent">{settings.currency}</Badge>
          <Button icon="plus" onClick={openAdd}>
            {t('添加支付接口')}
          </Button>
        </div>
      </header>

      <div className="form-stack">
        <section className="panel">
          <div className="panel-head">
            <h3>{t('已添加的支付接口')}</h3>
            <span className="faint tiny">{t('共 {count} 个', { count: paymentInterfaces.length })}</span>
          </div>
          <div className="panel-body">
            {paymentInterfaces.length ? (
              <div className="pay-interface-grid">
                {paymentInterfaces.map((record) => {
                  const id = record.provider;
                  const provider = settings.providers[id] ?? { enabled: false };
                  const ready = interfaceReady(record, settings, configured);
                  const statusLabel = !provider.enabled ? t('已停用') : ready ? t('已启用') : t('待配置');
                  const statusTone = !provider.enabled ? 'muted' : ready ? 'ok' : 'warn';
                  const choiceLabelValues = id === 'epay'
                    ? epayOptionsOfRecord(record)
                    : (record.option ? [record.option] : []);
                  const choiceLabels = choiceLabelValues
                    .map((option) => t(interfaceOptionLabel(id, option)))
                    .filter(Boolean);
                  return (
                    <article className="pay-interface-card" key={record.id}>
                      <div className="pay-interface-card-head">
                        <span className="pay-provider-icon pay-interface-thumb">
                          <PaymentInterfaceImage url={record.image_url} id={id} />
                        </span>
                        <div className="pay-interface-card-title">
                          <strong>{providerLabel(id)}</strong>
                          <p className="muted tiny">{t(PROVIDER_HINT[id])}</p>
                        </div>
                        <Badge tone={statusTone}>{statusLabel}</Badge>
                      </div>
                      {choiceLabels.length > 0 || id === 'epay' || id === 'alipay' ? (
                        <p className="pay-interface-meta">
                          {choiceLabels.length > 0 ? (
                            <>
                              <span>{t('支付方式')}</span>
                              <strong>{choiceLabels.join('、')}</strong>
                            </>
                          ) : null}
                          {id === 'epay' ? (
                            <span className="pay-interface-meta-algorithm">
                              <span>{t('算法')}</span>
                              <strong>{interfaceAlgorithmValue(record.algorithm ?? provider.epay_algorithm)}</strong>
                            </span>
                          ) : null}
                        </p>
                      ) : null}
                      <div className="pay-interface-card-foot">
                        <span className="faint tiny">{ready ? t('配置完整') : t('请完善该接口的配置。')}</span>
                        <div className="row gap-8">
                          <Button
                            size="sm"
                            variant="quiet"
                            icon="trash"
                            disabled={deleting}
                            onClick={() => openDeleteConfirm(record)}
                          >
                            {t('删除配置')}
                          </Button>
                          <Button size="sm" variant={ready ? 'secondary' : 'primary'} onClick={() => openEdit(record)}>
                            {ready ? t('编辑配置') : t('完善配置')}
                          </Button>
                        </div>
                      </div>
                    </article>
                  );
                })}
              </div>
            ) : (
              <EmptyState
                icon="credit-card"
                title={t('还没有添加支付接口')}
                body={t('点击“添加支付接口”选择并启用支付渠道，然后填写必要的参数。')}
              />
            )}
          </div>
        </section>
      </div>

      <Modal
        open={modalOpen}
        width={760}
        className={configDialogClass}
        title={editingId ? t('编辑支付接口') : t('添加支付接口')}
        onClose={closeModal}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" disabled={saving || uploading} onClick={closeModal}>
              {t('取消')}
            </Button>
            <Button
              loading={saving}
              disabled={uploading || !canSaveOption}
              onClick={() => void saveInterface()}
            >
              {editingId ? t('保存配置') : t('确认添加')}
            </Button>
          </div>
        }
      >
        <div className="form-stack">
          <>
              <Field
                label={t('接口图片')}
                hint={t('支持 PNG、JPG、WebP、GIF；上传后显示在支付接口卡片上。')}
                error={uploadError || undefined}
              >
                <div className="pay-interface-upload">
                  <span className="pay-provider-icon pay-interface-upload-preview">
                    <PaymentInterfaceImage url={draftImageUrl} id={draftProvider} />
                  </span>
                  <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
                    <input
                      ref={imageInputRef}
                      type="file"
                      accept="image/png,image/jpeg,image/webp,image/gif"
                      aria-label={t('上传接口图片')}
                      style={{ display: 'none' }}
                      onChange={(event) => {
                        const file = event.target.files?.[0];
                        if (file) void uploadImage(file);
                      }}
                    />
                    <Button
                      size="sm"
                      variant="secondary"
                      icon="upload"
                      loading={uploading}
                      onClick={() => imageInputRef.current?.click()}
                    >
                      {t('上传图片')}
                    </Button>
                    {draftImageUrl ? (
                      <Button
                        size="sm"
                        variant="quiet"
                        onClick={() => {
                          setUploadError('');
                          setDraftImageUrl('');
                        }}
                      >
                        {t('移除图片')}
                      </Button>
                    ) : null}
                  </div>
                </div>
              </Field>
              <div className="pay-interface-select-row">
                <Field label={t('接口类型')} htmlFor="payment-interface-type">
                  {editingId ? (
                    <Select id="payment-interface-type" value={draftProvider} disabled>
                      <option value={draftProvider}>{providerLabel(draftProvider)}</option>
                    </Select>
                  ) : (
                    <Select
                      id="payment-interface-type"
                      value={draftProvider}
                      onChange={(event) => selectProvider(event.target.value as PaymentProviderId)}
                    >
                      {PROVIDER_ORDER.map((id) => (
                        <option key={id} value={id}>
                          {providerLabel(id)}
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>
              </div>
              {choiceConfig ? (
                <div
                  className={draftProvider === 'alipay'
                    ? 'pay-interface-method-row is-alipay'
                    : draftProvider === 'epay'
                      ? 'pay-interface-method-row'
                      : undefined}
                >
                  <Field
                    label={t('支付方式')}
                    hint={draftProvider === 'epay'
                      ? t('v1、v2 算法均可同时选择多个支付方式；选择多个时进入易支付聚合收银台，只选一个时直接进入对应支付方式。')
                      : undefined}
                  >
                    {draftProvider === 'epay' ? (
                      <div className="pay-interface-choices" role="group" aria-label={t('支付方式')}>
                        {choiceConfig.choices.map((choice) => {
                          const taken = optionTaken(draftProvider, choice.value, editingId);
                          const selected = draftEpayOptions.includes(choice.value);
                          return (
                            <label
                              key={choice.value}
                              className={`pay-interface-choice${selected ? ' is-selected' : ''}${taken ? ' is-taken' : ''}`}
                            >
                              <input
                                type="checkbox"
                                name="payment-interface-options"
                                value={choice.value}
                                checked={selected}
                                disabled={taken}
                                onChange={() => selectOption(choice.value)}
                              />
                              <span>{t(choice.label)}{taken ? ` (${t('已添加')})` : ''}</span>
                            </label>
                          );
                        })}
                      </div>
                    ) : (
                      <div className="pay-interface-choices" role="radiogroup" aria-label={t('支付方式')}>
                        {choiceConfig.choices.map((choice) => {
                          const taken = optionTaken(draftProvider, choice.value, editingId);
                          return (
                            <label
                              key={choice.value}
                              className={`pay-interface-choice${chosenOption === choice.value ? ' is-selected' : ''}${taken ? ' is-taken' : ''}`}
                            >
                              <input
                                type="radio"
                                name="payment-interface-option"
                                value={choice.value}
                                checked={chosenOption === choice.value}
                                disabled={taken}
                                onChange={() => selectOption(choice.value)}
                              />
                              <span>{t(choice.label)}{taken ? ` (${t('已添加')})` : ''}</span>
                            </label>
                          );
                        })}
                      </div>
                    )}
                  </Field>
                  {draftProvider === 'epay' ? (
                    <Field label={t('算法')} htmlFor="payment-interface-algorithm">
                      <Select
                        id="payment-interface-algorithm"
                        value={draftAlgorithm}
                        onChange={(event) => selectAlgorithm(event.target.value as 'v1' | 'v2')}
                      >
                        <option value="v1">v1</option>
                        <option value="v2">v2</option>
                      </Select>
                    </Field>
                  ) : null}
                </div>
              ) : null}
              {stripeAlreadyAdded || (choiceConfig && !choiceConfig.choices.some(
                (choice) => !optionTaken(draftProvider, choice.value, editingId),
              )) ? (
                <Callout tone="info" icon="info">
                  {stripeAlreadyAdded
                    ? t('银行卡支付已添加，无需重复添加。')
                    : t('该接口类型的全部支付方式均已添加。')}
                </Callout>
              ) : null}
              <div className="pay-interface-preview">
                <span className="pay-provider-icon pay-interface-thumb">
                  <PaymentInterfaceImage url={draftImageUrl} id={draftProvider} />
                </span>
                <div>
                  <strong>{providerLabel(draftProvider)}</strong>
                  <p className="muted tiny">{t(PROVIDER_HINT[draftProvider])}</p>
                </div>
              </div>
              <div className="form-grid">
                {renderProviderFields()}
              </div>
              {saveError ? (
                <Callout tone="danger" icon="alert">
                  {saveError}
                </Callout>
              ) : null}
          </>
        </div>
      </Modal>

      <Modal
        open={deleteTarget !== null}
        width={460}
        title={t('确认要删除这个支付配置吗')}
        onClose={cancelDelete}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" disabled={deleting} onClick={cancelDelete}>
              {t('再想想')}
            </Button>
            <Button variant="danger" loading={deleting} onClick={() => void deleteInterface()}>
              {t('确认删除')}
            </Button>
          </div>
        }
      >
        <div className="form-stack">
          {deleteError ? (
            <Callout tone="danger" icon="alert">
              {deleteError}
            </Callout>
          ) : null}
          <p className="muted">
            {deleteTarget && paymentInterfaces.some(
              (item) => item.provider === deleteTarget.provider && item.id !== deleteTarget.id,
            )
              ? t('删除后，该支付方式卡片将从页面移除，渠道下的其他支付方式不受影响。')
              : t('删除后，该接口的卡片、已填写的配置和密钥将一并移除，且无法恢复。')}
          </p>
        </div>
      </Modal>
    </div>
  );
}
