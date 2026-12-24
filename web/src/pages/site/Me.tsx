import { useCallback, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import type {
  FollowEntry,
  InteractionEntry,
  PaymentOptions,
  PaymentOrder,
  PaymentProviderId,
  PaymentWalletEntry,
  Page,
  PublicProfile,
  ReadingHistoryEntry,
  WalletSummary,
} from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useAsync, useTitle } from '../../lib/hooks';
import { formatDate } from '../../lib/format';
import { useToast } from '../../lib/toast';
import { useT } from '../../lib/i18n';
import { Avatar, Badge, Button, EmptyState, Field, Input, PageLoading, Select, Tabs } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { PaymentCheckout } from '../../components/PaymentCheckout';
import {
  alipayScene,
  formatMoney,
  formatPoints,
  isAlipayOAuthRequired,
  isWeChatOAuthRequired,
  parseMoneyInput,
  providerLabel,
  startAlipayOAuth,
  startWeChatOAuth,
  vipPlanName,
  walletEntryLabel,
  weChatScene,
} from '../../lib/payments';
import { errorText } from '../../lib/i18n';

/** 个人中心的五个视图；路由参数直接使用同一组键。 */
type MeTab = 'bookmarks' | 'likes' | 'history' | 'following' | 'followers' | 'members' | 'wallet';

const TABS: MeTab[] = ['bookmarks', 'likes', 'history', 'following', 'followers', 'members', 'wallet'];

function isTab(value: string | undefined): value is MeTab {
  return !!value && (TABS as string[]).includes(value);
}

function contentPath(entry: { target_id: string; kind?: string; target_type: string }): string {
  const kind = entry.kind ?? entry.target_type;
  return `/${kind === 'post' ? 'p' : 'a'}/${entry.target_id}`;
}

/** 我的收藏 / 我的点赞 / 阅读历史共用一个卡片列表。 */
function InteractionPanel({ tab }: { tab: 'bookmarks' | 'likes' | 'history' }) {
  const t = useT();
  const backend = useBackend();
  const toast = useToast();
  const [busyId, setBusyId] = useState('');
  const page = useAsync<Page<InteractionEntry> | Page<ReadingHistoryEntry>>(async () => {
    if (tab === 'bookmarks') return backend.bookmarks({ limit: 50 });
    if (tab === 'likes') return backend.likes({ limit: 50 });
    return backend.readingHistory({ limit: 50 });
  }, [backend, tab]);

  const remove = useCallback(
    async (entry: InteractionEntry) => {
      setBusyId(entry.target_id);
      try {
        if (tab === 'bookmarks') {
          await backend.toggleBookmark(
            entry.target_type === 'post' ? 'post' : 'article',
            entry.target_id,
            false,
          );
          toast.push('ok', t('已取消收藏'));
        } else {
          await backend.toggleReaction(
            entry.target_type === 'post' ? 'post' : 'article',
            entry.target_id,
            'like',
            false,
          );
          toast.push('ok', t('已取消点赞'));
        }
        page.reload();
      } catch (err) {
        toast.push('error', t('操作失败'), err instanceof Error ? err.message : undefined);
      } finally {
        setBusyId('');
      }
    },
    [backend, page, t, tab, toast],
  );

  if (page.loading) return <PageLoading label={t('正在载入')} />;
  if (page.error) {
    return (
      <EmptyState
        icon="alert"
        title={t('无法载入')}
        body={page.error instanceof Error ? page.error.message : t('请稍后重试。')}
      />
    );
  }

  const items = page.data?.items ?? [];
  if (!items.length) {
    return (
      <EmptyState
        icon={tab === 'history' ? 'clock' : tab === 'likes' ? 'thumb' : 'bookmark'}
        title={
          tab === 'history'
            ? t('还没有阅读记录')
            : tab === 'likes'
              ? t('还没有点赞')
              : t('还没有收藏')
        }
        body={t('浏览内容时产生的记录会出现在这里。')}
        action={
          <Link to="/articles" className="btn btn-secondary btn-sm">
            {t('去看看文章')}
          </Link>
        }
      />
    );
  }

  return (
    <div className="archive-list">
      {items.map((entry) => {
        const reading = 'last_viewed_at' in entry;
        return (
          <article className="archive-item" key={`${entry.target_type}:${entry.target_id}`}>
            <span className="archive-date">
              {formatDate(reading ? entry.last_viewed_at : entry.created_at)}
            </span>
            <div>
              <div className="row gap-8 mb-8" style={{ flexWrap: 'wrap' }}>
                <span className="chip">{entry.kind === 'post' ? t('帖子') : t('文章')}</span>
                {reading ? (
                  <span className="tiny faint">
                    {t('读过 {count} 次', { count: entry.view_count })}
                  </span>
                ) : null}
                {!entry.available ? <span className="chip">{t('已不可见')}</span> : null}
              </div>
              <h2>
                {entry.available ? (
                  <Link to={contentPath(entry)}>{entry.title || entry.target_id}</Link>
                ) : (
                  entry.title || entry.target_id
                )}
              </h2>
              {entry.summary ? <p>{entry.summary}</p> : null}
              {entry.author_name ? <span className="tiny faint">{entry.author_name}</span> : null}
            </div>
            {tab !== 'history' ? (
              <Button
                variant="quiet"
                size="sm"
                loading={busyId === entry.target_id}
                onClick={() => void remove(entry as InteractionEntry)}
              >
                {tab === 'bookmarks' ? t('取消收藏') : t('取消点赞')}
              </Button>
            ) : (
              <span className="archive-author" aria-hidden="true">
                <Icon name="arrow-up-right" size={13} />
              </span>
            )}
          </article>
        );
      })}
    </div>
  );
}

/** 关注与粉丝列表：关注列表可以就地取消关注。 */
function FollowPanel({ mode }: { mode: 'following' | 'followers' }) {
  const t = useT();
  const backend = useBackend();
  const toast = useToast();
  const [busyId, setBusyId] = useState('');
  const page = useAsync<Page<FollowEntry>>(
    () =>
      mode === 'following'
        ? backend.following({ limit: 50 })
        : backend.followers({ limit: 50 }),
    [backend, mode],
  );

  const unfollow = async (userId: string) => {
    setBusyId(userId);
    try {
      await backend.toggleFollow(userId, false);
      toast.push('ok', t('已取消关注'));
      page.reload();
    } catch (err) {
      toast.push('error', t('操作失败'), err instanceof Error ? err.message : undefined);
    } finally {
      setBusyId('');
    }
  };

  if (page.loading) return <PageLoading label={t('正在载入')} />;
  if (page.error) {
    return (
      <EmptyState
        icon="alert"
        title={t('无法载入')}
        body={page.error instanceof Error ? page.error.message : t('请稍后重试。')}
      />
    );
  }

  const items = page.data?.items ?? [];
  if (!items.length) {
    return (
      <EmptyState
        icon="user"
        title={mode === 'following' ? t('还没有关注任何人') : t('还没有粉丝')}
        body={
          mode === 'following'
            ? t('在作者主页点“关注”，这里会列出来。')
            : t('当其他成员关注你时，他们会出现在这里。')
        }
        action={
          <Link to="/me/members" className="btn btn-secondary btn-sm">
            {t('发现成员')}
          </Link>
        }
      />
    );
  }

  return (
    <div className="archive-list">
      {items.map((entry) => (
        <article className="archive-item" key={entry.user_id}>
          <Avatar name={entry.display_name} size={38} />
          <div>
            <h2>
              <Link to={`/u/${entry.user_id}`}>{entry.display_name}</Link>
            </h2>
            {entry.bio ? <p>{entry.bio}</p> : null}
            <span className="tiny faint">{t('自 {date}', { date: formatDate(entry.since) })}</span>
          </div>
          {mode === 'following' ? (
            <Button
              variant="quiet"
              size="sm"
              loading={busyId === entry.user_id}
              onClick={() => void unfollow(entry.user_id)}
            >
              {t('取消关注')}
            </Button>
          ) : (
            <Link to={`/u/${entry.user_id}`} className="archive-author">
              <Icon name="arrow-up-right" size={13} />
            </Link>
          )}
        </article>
      ))}
    </div>
  );
}

/** 成员目录：私信页的“新会话”也从同一个端点取候选成员。 */
function MembersPanel() {
  const t = useT();
  const backend = useBackend();
  const { me } = useAuth();
  const [query, setQuery] = useState('');
  const page = useAsync<PublicProfile[]>(
    () => backend.memberDirectory({ query: query.trim(), limit: 100 }),
    [backend, query],
  );
  const items = (page.data ?? []).filter((user) => user.user_id !== me?.user.id);

  return (
    <div>
      <div className="row gap-8 mb-16">
        <input
          className="input"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder={t('搜索成员昵称')}
          maxLength={120}
          aria-label={t('搜索成员昵称')}
        />
      </div>
      {page.loading ? (
        <PageLoading label={t('正在载入')} />
      ) : !items.length ? (
        <EmptyState icon="user" title={t('没有找到成员')} body={t('换个关键词再试一次。')} />
      ) : (
        <div className="archive-list">
          {items.map((user) => (
            <article className="archive-item" key={user.user_id}>
              <Avatar name={user.display_name} size={38} />
              <div>
                <h2>
                  <Link to={`/u/${user.user_id}`}>{user.display_name}</Link>
                </h2>
                {user.bio ? <p>{user.bio}</p> : null}
              </div>
              <Link to={`/u/${user.user_id}`} className="btn btn-secondary btn-sm">
                {t('查看主页')}
              </Link>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}

/** 余额、积分、会员与充值。 */
function WalletPanel() {
  const t = useT();
  const backend = useBackend();
  const toast = useToast();
  const [amount, setAmount] = useState('10');
  const [provider, setProvider] = useState<PaymentProviderId | ''>('');
  const [busy, setBusy] = useState(false);
  const [checkout, setCheckout] = useState<PaymentOrder | null>(null);
  const options = useAsync<PaymentOptions | null>(
    () => (backend.paymentOptions ? backend.paymentOptions() : Promise.resolve(null)),
    [backend],
  );
  const wallet = useAsync<WalletSummary | null>(
    () => (backend.myWallet ? backend.myWallet() : Promise.resolve(null)),
    [backend],
  );
  const entries = useAsync<{ items: PaymentWalletEntry[]; next_cursor?: string }>(
    () =>
      backend.walletEntries
        ? backend.walletEntries({ limit: 20 })
        : Promise.resolve({ items: [] }),
    [backend],
  );

  const reload = () => {
    wallet.reload();
    entries.reload();
  };

  const recharge = async () => {
    if (!backend.createRecharge || !options.data) return;
    const minor = parseMoneyInput(amount, options.data.currency);
    if (minor === null || minor <= 0) {
      toast.push('error', t('请输入正确的金额'));
      return;
    }
    const selected: PaymentProviderId | undefined = provider || options.data.providers[0]?.id;
    if (!selected) {
      toast.push('error', t('当前没有可用的支付渠道'));
      return;
    }
    setBusy(true);
    try {
      const order = await backend.createRecharge({
        amount_minor: minor,
        provider: selected,
        scene: selected === 'wechat'
          ? weChatScene(undefined, options.data?.wechat_scenes ?? options.data?.wechat_scene)
          : selected === 'alipay'
            ? alipayScene(undefined, options.data?.alipay_scenes)
            : undefined,
      });
      setCheckout(order);
    } catch (err) {
      if (isWeChatOAuthRequired(err)) {
        try {
          if (await startWeChatOAuth(backend, window.location.pathname + window.location.search)) return;
        } catch (oauthErr) {
          toast.push('error', t('微信授权启动失败'), errorText(oauthErr));
          return;
        }
      }
      if (isAlipayOAuthRequired(err)) {
        try {
          if (await startAlipayOAuth(backend, window.location.pathname + window.location.search)) return;
        } catch (oauthErr) {
          toast.push('error', t('支付宝授权启动失败'), errorText(oauthErr));
          return;
        }
      }
      toast.push('error', t('创建充值订单失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  if (wallet.loading || options.loading) return <PageLoading label={t('正在载入钱包')} />;
  if (wallet.error) {
    return <EmptyState icon="wallet" title={t('无法载入钱包')} body={errorText(wallet.error)} />;
  }
  const summary = wallet.data;
  if (!summary) {
    return <EmptyState icon="wallet" title={t('钱包暂不可用')} body={t('该后端尚未启用支付模块。')} />;
  }
  const currency = summary.currency;
  return (
    <div className="form-stack">
      <div className="pay-stat-grid">
        <div className="panel pay-stat">
          <span className="faint tiny">{t('余额')}</span>
          <strong>{formatMoney(summary.balance_minor, currency)}</strong>
          {!summary.wallet_enabled ? <span className="tiny faint">{t('本站当前不存储余额')}</span> : null}
        </div>
        <div className="panel pay-stat">
          <span className="faint tiny">{t('积分')}</span>
          <strong>{formatPoints(summary.points)}</strong>
          <span className="tiny faint">
            {summary.points_enabled
              ? t('每 1 单位支付获得 {rate} 积分', { rate: summary.points_per_unit })
              : t('积分制未开启')}
          </span>
        </div>
        <div className="panel pay-stat">
          <span className="faint tiny">{t('会员')}</span>
          <strong>
            {summary.vip.active ? vipPlanName(summary.vip.plan) : t('未开通')}
          </strong>
          {summary.vip.expires_at ? (
            <span className="tiny faint">{formatDate(summary.vip.expires_at)}</span>
          ) : (
            <Link to="/vip" className="tiny">
              {t('查看会员方案')}
            </Link>
          )}
        </div>
      </div>

      {summary.wallet_enabled && (options.data?.providers.length ?? 0) > 0 ? (
        <section className="panel">
          <div className="panel-head">
            <h3>{t('充值')}</h3>
          </div>
          <div className="panel-body">
            <div className="form-grid">
              <Field label={t('金额')}>
                <Input value={amount} onChange={(event) => setAmount(event.target.value)} inputMode="decimal" />
              </Field>
              <Field label={t('支付渠道')}>
              <Select
                value={provider}
                onChange={(event) => setProvider(event.target.value as PaymentProviderId | '')}
              >
                  {options.data?.providers.map((item) => (
                    <option key={item.id} value={item.id}>
                      {providerLabel(item.id)}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <div className="row gap-8 mt-8">
              <Button loading={busy} onClick={() => void recharge()}>
                {t('创建充值订单')}
              </Button>
              <span className="tiny faint">
                {t('单次 {min} – {max}', {
                  min: formatMoney(options.data?.recharge_min_minor ?? 0, currency),
                  max: formatMoney(options.data?.recharge_max_minor ?? 0, currency),
                })}
              </span>
            </div>
          </div>
        </section>
      ) : null}

      <section className="panel">
        <div className="panel-head">
          <h3>{t('流水')}</h3>
        </div>
        <div className="panel-body">
          {(entries.data?.items.length ?? 0) > 0 ? (
            <div className="archive-list">
              {entries.data!.items.map((entry) => (
                <article className="archive-item" key={entry.id}>
                  <span className="archive-date">{formatDate(entry.created_at)}</span>
                  <div>
                    <h2>{walletEntryLabel(entry.kind)}</h2>
                    <p className="tiny faint">{entry.note}</p>
                  </div>
                  <div className="row gap-8">
                    {entry.balance_delta_minor ? (
                      <Badge tone={entry.balance_delta_minor > 0 ? 'ok' : 'neutral'}>
                        {entry.balance_delta_minor > 0 ? '+' : ''}
                        {formatMoney(entry.balance_delta_minor, currency)}
                      </Badge>
                    ) : null}
                    {entry.points_delta ? (
                      <Badge tone="accent">
                        {entry.points_delta > 0 ? '+' : ''}
                        {formatPoints(entry.points_delta)}
                      </Badge>
                    ) : null}
                  </div>
                </article>
              ))}
            </div>
          ) : (
            <EmptyState icon="wallet" title={t('还没有流水')} body={t('充值或解锁内容后会出现在这里。')} />
          )}
        </div>
      </section>

      <PaymentCheckout
        order={checkout}
        onClose={() => setCheckout(null)}
        onPaid={() => {
          setCheckout(null);
          reload();
        }}
      />
    </div>
  );
}

export function MePage() {
  const t = useT();
  const { tab: rawTab } = useParams();
  const navigate = useNavigate();
  useTitle(t('我的互动'));
  const tab: MeTab = isTab(rawTab) ? rawTab : 'bookmarks';

  const labels: Record<MeTab, string> = {
    bookmarks: t('我的收藏'),
    likes: t('我的点赞'),
    history: t('阅读历史'),
    following: t('关注'),
    followers: t('粉丝'),
    members: t('成员目录'),
    wallet: t('余额与积分'),
  };

  return (
    <div className="shell shell-narrow">
      <header className="page-head">
        <p className="eyebrow">Me</p>
        <h1>{t('我的互动')}</h1>
        <p>{t('收藏、点赞、阅读历史，以及你关注的人和关注你的人。只有本人能看到这些列表。')}</p>
        <div className="page-head-row">
          <Tabs<MeTab>
            value={tab}
            onChange={(next) => navigate(`/me/${next}`)}
            items={TABS.map((key) => ({ key, label: labels[key] }))}
          />
          <Link to="/messages" className="btn btn-secondary btn-sm">
            {t('私信')}
          </Link>
        </div>
      </header>

      {tab === 'bookmarks' || tab === 'likes' || tab === 'history' ? (
        <InteractionPanel tab={tab} />
      ) : tab === 'following' || tab === 'followers' ? (
        <FollowPanel mode={tab} />
      ) : tab === 'members' ? (
        <MembersPanel />
      ) : (
        <WalletPanel />
      )}
    </div>
  );
}
