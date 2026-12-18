import type { Dictionary } from '../../plural';

/**
 * 支付、余额、积分与会员（内置功能）的英文文案。
 *
 * 中文原文是键；这里按功能分组，页面与服务层共用的渠道/状态文案也放在一起，
 * 避免运行时 `t(常量)` 查不到英文而回退中文。
 */
const fragment: Dictionary = {
  // 通用 / 渠道 / 状态
  支付与会员: 'Payments and membership',
  支付: 'Payment',
  余额: 'Balance',
  积分: 'Points',
  会员: 'Member',
  订单: 'Orders',
  渠道: 'Provider',
  金额: 'Amount',
  订单号: 'Order number',
  充值: 'Top up',
  流水: 'Activity',
  '银行卡（Stripe）': 'Card (Stripe)',
  PayPal: 'PayPal',
  微信支付: 'WeChat Pay',
  支付宝: 'Alipay',
  易支付: 'Epay',
  易支付银行卡: 'Epay card',
  待支付: 'Pending payment',
  已支付: 'Paid',
  失败: 'Failed',
  已过期: 'Expired',
  待人工确认: 'Awaiting manual review',
  已取消: 'Cancelled',
  支付获得积分: 'Points earned',
  解锁文章: 'Article unlock',
  购买会员: 'Membership purchase',
  管理员调整: 'Administrator adjustment',
  '可免费阅读 {percent}%': 'Free preview: {percent}%',

  // 内置后台页 / 导航
  支付设置: 'Payment settings',
  会员方案: 'Membership plan',
  支付订单: 'Payment orders',
  会员资产: 'Member balances',

  // 附件选择与支付弹窗
  '无法读取附件素材。': 'Could not load attachment assets.',
  '媒体库里还没有附件。请先在「媒体库」上传用途为“附件”的文件。':
    'There are no attachments in the media library yet. Upload a file with the attachment purpose first.',
  '订单已结束，请重新发起支付。': 'This order has ended. Start a new payment.',
  '订单已过期，请重新发起支付。': 'This order has expired. Start a new payment.',
  '支付 {amount}': 'Pay {amount}',
  稍后支付: 'Pay later',
  我已完成支付: 'I have paid',
  余额支付: 'Paid from balance',
  扫码支付: 'Scan to pay',
  '请使用手机扫码完成支付；本页会自动确认。':
    'Scan with your phone to pay. This page confirms automatically.',
  '即将跳转到支付渠道完成付款。': 'You will be redirected to the payment provider.',
  前往支付: 'Continue to payment',
  '订单已创建，请刷新订单状态或重新发起支付。':
    'The order was created. Refresh its status or start a new payment.',

  // 头部入口
  余额与积分: 'Balance and points',
  会员中心: 'Membership',

  // 编辑器付费阅读
  '付费阅读只能用于公开访问的文章。': 'Paid reading is only available for public articles.',
  '付费文章需要填写正确的价格。': 'A paid article needs a valid price.',
  '免费预览比例必须在 0 到 95 之间。': 'The free preview must be between 0 and 95.',
  付费阅读与附件: 'Paid reading and attachments',
  '未购买者只看到按比例截断的正文；解锁后永久可读。':
    'Readers without a purchase see a proportional preview; an unlock is permanent.',
  付费: 'Paid',
  免费: 'Free',
  启用付费阅读: 'Enable paid reading',
  '价格使用站点收款币种；解锁后永久有效。':
    'The price uses the site currency. An unlock never expires.',
  '密码或仅登录内容不能同时启用付费阅读。':
    'Password and members-only content cannot also be paid.',
  '站点尚未启用支付；读者仍会看到预览，但无法完成购买。':
    'Payments are not enabled on this site. Readers still see the preview but cannot buy.',
  '价格（{currency}）': 'Price ({currency})',
  免费预览比例: 'Free preview percentage',
  '0–95；0 表示只展示标题和摘要。': '0-95. 0 shows only the title and summary.',
  附件随文章解锁: 'Attachments unlock with the article',
  '关闭后附件对所有人可下载（仍只允许已发布文章的附件）。':
    'When off, attachments are downloadable by everyone, but only from published articles.',
  文章附件: 'Article attachments',
  '顺序即前台展示顺序。': 'The order here is the order shown on the site.',

  // 后台设置与订单
  '当前后端未启用支付模块。': 'The current backend has not enabled the payment module.',
  无法读取订单: 'Could not load orders',
  无法读取会员资产: 'Could not load member balances',
  支付设置已保存: 'Payment settings saved',
  请填写人工确认备注: 'Add a note for the manual confirmation',
  订单已人工确认: 'Order manually confirmed',
  已重新查询渠道: 'Provider queried again',
  查询失败: 'Query failed',
  余额格式不正确: 'The balance amount is invalid',
  积分必须是整数: 'Points must be a whole number',
  请填写调整备注: 'Add a note for the adjustment',
  资产调整已保存: 'Adjustment saved',
  调整失败: 'Adjustment failed',
  正在载入支付设置: 'Loading payment settings',
  支付模块不可用: 'Payment module unavailable',
  '银行卡、PayPal、微信支付、支付宝与易支付；余额、积分、会员和付费文章都在这里配置。':
    'Card, PayPal, WeChat Pay, Alipay and Epay. Configure balance, points, membership and paid articles here.',
  总开关与币种: 'Master switch and currency',
  '币种是站点级的；存在余额或历史订单时不能修改。':
    'The currency is site-wide. It cannot change while balances or orders exist.',
  启用支付功能: 'Enable payments',
  '关闭后付费文章仍然锁定，但不会展示支付按钮。':
    'Paid articles stay locked after disabling payments, but no payment button is shown.',
  收款币种: 'Settlement currency',
  回调基础地址: 'Callback base URL',
  '例如 https://example.com；留空时按请求地址推导。':
    'For example https://example.com. Leave empty to use the request origin.',
  '余额、积分与预览': 'Balance, points and preview',
  存储余额: 'Store balance',
  '关闭后禁止充值，文章与会员改为单次渠道支付。':
    'Disabling this stops top-ups; articles and membership use one-off payments.',
  开启积分制: 'Enable points',
  '支付成功时按每 1 货币单位发放积分；余额消费不返积分。':
    'Points are awarded per unit paid to a provider; spending stored balance earns none.',
  付费文章的附件需要解锁: 'Paid article attachments require an unlock',
  '关闭后附件不随文章收费。': 'When off, attachments are not charged with the article.',
  每单位积分: 'Points per unit',
  默认免费预览比例: 'Default free preview',
  '0–95，仅作为编辑器默认值。': '0-95. Only pre-fills the editor.',
  单次充值最小金额: 'Minimum top-up',
  单次充值最大金额: 'Maximum top-up',
  '单一套餐；有效期内免费阅读付费文章并下载附件。':
    'One plan. While active it includes paid articles and their attachments.',
  启用会员方案: 'Enable the membership plan',
  '时长（天）': 'Duration (days)',
  中文名称: 'Chinese name',
  英文名称: 'English name',
  '图标名，例如 sparkle、credit-card。': 'An icon name such as sparkle or credit-card.',
  字体颜色: 'Text color',
  '{days} 天': '{days} days',
  支付渠道: 'Payment providers',
  '留空密钥表示保持不变；勾选“清除”后保存会删除已存储的密钥。':
    'Leave a secret empty to keep it. Checking Clear deletes the stored value on save.',
  网关地址: 'Gateway URL',
  '商户号 PID': 'Merchant PID',
  '银行卡通道 type': 'Card channel type',
  测试模式: 'Test mode',
  '使用 sk_test_ 密钥时自动进入测试模式。':
    'A sk_test_ key automatically uses test mode.',
  'Client ID': 'Client ID',
  沙箱: 'Sandbox',
  沙箱环境: 'Sandbox environment',
  '应用 App ID': 'Alipay app ID',
  '商户号 mchid': 'Merchant mchid',
  商户证书序列号: 'Merchant certificate serial',
  '密钥 {field}': 'Secret {field}',
  '已配置；留空保持不变。': 'Configured. Leave empty to keep it.',
  '尚未配置。': 'Not configured.',
  '密钥只写不读；保存后生效。': 'Secrets are write-only and take effect after saving.',
  保存支付设置: 'Save payment settings',
  '回调地址示例：{base}/api/v1/payments/callbacks/{provider}/{site}':
    'Callback example: {base}/api/v1/payments/callbacks/{provider}/{site}',
  站点域名: 'site domain',
  'Epay 没有可靠查单接口，未到账的订单可以人工确认。':
    'Epay has no reliable query API; unconfirmed orders can be confirmed manually.',
  人工确认: 'Confirm manually',
  重查: 'Query again',
  还没有订单: 'No orders yet',
  '用户充值或购买后会出现在这里。': 'Top-ups and purchases appear here.',
  '余额与积分调整会写入流水和审计日志。':
    'Balance and points adjustments are written to the ledger and audit log.',
  调整: 'Adjust',
  还没有成员: 'No members yet',
  '成员加入后会出现在这里。': 'Members appear here after they join.',
  人工确认订单: 'Manually confirm order',
  确认已收款: 'Confirm payment received',
  '只在渠道后台已确认到账时使用。备注会写入审计日志。':
    'Use only after the provider dashboard shows the payment. The note is audited.',
  调整会员资产: 'Adjust member balance',
  保存调整: 'Save adjustment',
  '余额变化（可负）': 'Balance change (may be negative)',
  '积分变化（可负）': 'Points change (may be negative)',
  已支付订单: 'Paid orders',
  平台收入: 'Revenue',
  有效会员: 'Active members',
  余额负债: 'Balance liability',
  未消费积分: 'Outstanding points',
  待确认订单: 'Orders awaiting review',
  '支付功能：': 'Payments: ',
  '余额：': 'Balance: ',
  存储: 'Stored',
  单次支付: 'One-off payments',
  '积分：': 'Points: ',
  '已配置密钥：{count}': 'Configured secrets: {count}',
  '会员方案：{name} · {price} / {days} 天':
    'Membership: {name} · {price} / {days} days',
  '会员方案尚未启用。': 'The membership plan is not enabled.',

  // 文章付费墙
  付费阅读: 'Paid reading',
  已解锁: 'Unlocked',
  '价格：{price}': 'Price: {price}',
  '继续阅读需要解锁全文；解锁后永久有效，文章附件同时开放。':
    'Unlock the full text to continue. The unlock is permanent and also opens the attachments.',
  支付功能未启用: 'Payments are not enabled',
  登录后解锁: 'Sign in to unlock',
  去充值: 'Top up',
  '你已拥有这篇内容的阅读权限。': 'You already have access to this content.',
  解锁后可下载: 'Unlock to download',

  // 钱包
  '请输入正确的金额': 'Enter a valid amount',
  '当前没有可用的支付渠道': 'No payment provider is available',
  创建充值订单失败: 'Could not create the top-up order',
  正在载入钱包: 'Loading wallet',
  无法载入钱包: 'Could not load the wallet',
  钱包暂不可用: 'Wallet unavailable',
  '该后端尚未启用支付模块。': 'This backend has not enabled the payment module.',
  本站当前不存储余额: 'This site does not store a balance.',
  '每 1 单位支付获得 {rate} 积分': 'Earn {rate} points per unit paid',
  积分制未开启: 'Points are disabled',
  未开通: 'Not active',
  查看会员方案: 'View membership',
  创建充值订单: 'Create top-up order',
  '单次 {min} – {max}': 'Per top-up: {min} - {max}',
  还没有流水: 'No activity yet',
  '充值或解锁内容后会出现在这里。': 'Top-ups and unlocks appear here.',

  // 支付结果
  支付结果: 'Payment result',
  '缺少订单信息。': 'Order information is missing.',
  正在确认支付: 'Confirming payment',
  支付成功: 'Payment successful',
  '已到账 {amount}。': '{amount} was credited.',
  查看余额: 'View balance',
  支付结果待确认: 'Payment still pending',
  '渠道尚未确认到账（当前状态：{status}）。稍后刷新即可，不要重复支付。':
    'The provider has not confirmed the payment yet (status: {status}). Refresh later and do not pay twice.',
  再查一次: 'Check again',
  无法确认支付结果: 'Could not confirm the payment',
  返回余额: 'Back to balance',
  '订单状态以服务端为准；渠道回跳参数不会被当作支付依据。':
    'The server is authoritative. Provider return parameters are never treated as proof of payment.',

  // 会员页
  正在载入会员方案: 'Loading membership plans',
  会员方案暂不可用: 'Membership plans are unavailable',
  本站还没有开放会员: 'This site has not opened membership yet',
  '站长可以在后台「支付与会员」里配置价格、时长和展示名称。':
    'The site owner can configure price, duration and display name in Payments and membership.',
  '会员有效期内可以免费阅读全部付费文章，并下载文章附件。':
    'While active, membership includes all paid articles and their attachments.',
  '你已经是会员。': 'You are already a member.',
  '到期时间：{date}': 'Expires: {date}',
  会员生效中: 'Membership active',
  会员未开通: 'Membership inactive',
  '余额：{value}': 'Balance: {value}',
  续费会员: 'Renew membership',
  开通会员: 'Get membership',
  登录后开通: 'Sign in to join',

  // 退款、拒付与微信 H5/JSAPI
  已退款: 'Refunded',
  部分退款: 'Partially refunded',
  拒付处理中: 'Disputed',
  退款: 'Refund',
  拒付: 'Dispute',
  退款与拒付: 'Refunds and disputes',
  无法读取退款与拒付记录: 'Could not load refunds and disputes',
  请填写退款原因: 'Enter a refund reason',
  退款金额必须不超过可退余额: 'The refund amount must not exceed the refundable balance',
  文章和会员订单只能全额退款: 'Article and membership orders can only be refunded in full',
  退款已完成: 'Refund completed',
  退款失败: 'Refund failed',
  请填写拒付原因: 'Enter a dispute reason',
  '拒付已登记，相关权益已自动回滚': 'Dispute recorded; related benefits were reversed',
  拒付登记失败: 'Could not record the dispute',
  拒付状态已更新: 'Dispute status updated',
  'H5 支付': 'H5 payment',
  '手机浏览器跳转微信 H5 收银台。': 'Mobile browsers redirect to the WeChat H5 checkout.',
  '启用 H5 支付': 'Enable H5 payment',
  '公众号 JSAPI': 'Official account JSAPI',
  '需公众号 AppSecret、网页授权域名与商户 JSAPI 权限。':
    'Requires the official account AppSecret, an authorized web domain and merchant JSAPI permission.',
  '启用 JSAPI 支付': 'Enable JSAPI payment',
  '已退 {amount}': 'Refunded {amount}',
  登记拒付: 'Record dispute',
  退款记录: 'Refund records',
  '渠道退款成功后会自动回滚余额、积分和对应权益。':
    'A successful gateway refund reverses balance, points and the corresponding benefits.',
  退款金额: 'Refund amount',
  还没有退款记录: 'No refunds yet',
  '订单退款后会出现在这里。': 'Order refunds appear here.',
  拒付记录: 'Dispute records',
  'Stripe / PayPal 拒付通知会自动登记；其他渠道可人工登记。登记时即撤销对应权益。':
    'Stripe and PayPal dispute notifications are recorded automatically; other providers can be recorded manually. Recording a dispute revokes the corresponding benefits.',
  更新状态: 'Update status',
  还没有拒付记录: 'No disputes yet',
  '渠道拒付通知或人工登记的拒付会出现在这里。':
    'Provider dispute notifications and manually recorded disputes appear here.',
  订单退款: 'Refund order',
  确认退款: 'Confirm refund',
  '退款会先请求支付渠道，成功后自动扣回充值余额和积分，或撤销文章/会员权益。扣回后余额可能为负数。':
    'The gateway is asked first; on success the top-up balance and points are reversed, or the article/membership benefit is revoked. The balance may become negative.',
  '退款金额（留空为全额）': 'Refund amount (blank means the full amount)',
  退款原因: 'Refund reason',
  内部备注: 'Internal note',
  确认登记: 'Record dispute',
  '登记拒付会立即标记订单为拒付，并回滚该订单的余额、积分与文章/会员权益。请仅在收到银行或渠道拒付通知后操作。':
    'Recording a dispute immediately marks the order as disputed and reverses its balance, points and article/membership benefits. Only do this after a bank or provider chargeback notice.',
  拒付原因: 'Dispute reason',
  更新拒付状态: 'Update dispute status',
  保存状态: 'Save status',
  '“胜诉”只更新拒付状态，不会自动恢复权益或余额；如渠道已返还资金，请通过会员资产调整补回。':
    '"Won" only updates the dispute status; it does not automatically restore benefits or balance. If the provider returned the funds, use the member asset adjustment to credit them.',
  累计退款: 'Total refunded',
  处理中拒付: 'Open disputes',
  微信授权启动失败: 'Could not start WeChat authorization',
  '请在微信中打开本页后再使用微信支付。': 'Open this page inside WeChat to use WeChat Pay.',
  '已取消支付。': 'Payment cancelled.',
  '微信支付未完成，请重试。': 'WeChat Pay did not complete. Please try again.',
  '在微信内调起支付后请回到本页确认结果。':
    'Complete the payment in WeChat, then return to this page to confirm the result.',
  重新调起微信支付: 'Invoke WeChat Pay again',

  // 自动保存、多平台配置与多会员方案
  重试: 'Retry',
  删除: 'Delete',
  新增方案: 'Add plan',
  未命名方案: 'Untitled plan',
  '新会员方案 {n}': 'New membership plan {n}',
  至少保留一个会员方案: 'Keep at least one membership plan',
  '最多设置 12 个会员方案': 'At most 12 membership plans are allowed',
  '可以设置多个会员方案；有效期内免费阅读付费文章并下载附件，用户可自行选择方案。':
    'Configure multiple membership plans. Each active plan unlocks paid articles and attachments; members choose the plan they want.',
  '正在自动保存…': 'Saving…',
  已自动保存: 'Saved automatically',
  '有改动，即将自动保存': 'Changed — saving soon',
  自动保存失败: 'Auto-save failed',
  自动保存已开启: 'Auto-save is on',
  '自动保存失败：{message}': 'Auto-save failed: {message}',
  '每个平台独立配置；密钥留空表示保持不变，输入后离开输入框会自动保存。':
    'Configure each provider separately. Leave a secret blank to keep it; editing a secret saves it when the field loses focus.',
  'Secret Key': 'Secret Key',
  'Webhook Secret': 'Webhook Secret',
  'Client Secret': 'Client Secret',
  'Webhook ID': 'Webhook ID',
  商户私钥: 'Merchant private key',
  'APIv3 密钥': 'APIv3 key',
  微信支付公钥: 'WeChat Pay public key',
  '公众号 AppSecret': 'Official account AppSecret',
  支付宝公钥: 'Alipay public key',
  商户密钥: 'Merchant key',
  'Stripe Checkout 银行卡支付，填写 Secret Key 与 Webhook Secret。':
    'Stripe Checkout card payments. Enter the Secret Key and Webhook Secret.',
  '易支付银行卡通道，填写网关地址、PID 和商户密钥。':
    'Epay card channel. Enter the gateway URL, PID and merchant key.',
  'PayPal Checkout，填写 Client ID 与 Client Secret。':
    'PayPal Checkout. Enter the Client ID and Client Secret.',
  '微信支付 Native / H5 / 公众号 JSAPI，填写商户号与证书。':
    'WeChat Pay Native, H5 and Official Account JSAPI. Enter the merchant ID and certificates.',
  '支付宝电脑网站支付，填写应用 App ID 与 RSA2 密钥。':
    'Alipay web payment. Enter the App ID and RSA2 keys.',
  '彩虹易支付聚合收银台，填写网关地址、PID 和商户密钥。':
    'Epay aggregator checkout. Enter the gateway URL, PID and merchant key.',
  选择会员方案: 'Choose a membership plan',
  '不同方案对应不同价格和有效期，请选择适合你的方案。':
    'Each plan has its own price and duration. Choose the one that suits you.',
  已选择: 'Selected',
  '当前方案：{name}': 'Current plan: {name}',
  '站长可以在后台「站点设置 → 支付设置」里配置多个会员方案。':
    'The site owner can configure multiple membership plans under Site settings → Payment settings.',
};

export default fragment;
