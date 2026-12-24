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
  支付与订单: 'Payments & orders',
  支付概览: 'Payments overview',
  全部方案: 'All plans',
  '管理会员方案的价格、时长、名称与展示样式。':
    'Manage membership plan pricing, duration, names and presentation.',
  '会员价格使用站点收款币种（{currency}）；支付总开关、收款币种与支付渠道可在「支付与订单 → 支付设置」中配置。':
    'Membership prices use the site currency ({currency}). The payment master switch, settlement currency and payment providers can be configured under Payments & orders → Payment settings.',
  '查看支付收入、订单与会员资产的整体情况。':
    'Review payment revenue, orders, and member balances at a glance.',
  正在载入支付概览: 'Loading payments overview',
  订单状态: 'Order status',
  正在载入订单: 'Loading orders',
  '查看退款记录与拒付处理进度。': 'Review refund records and dispute progress.',
  正在载入退款与拒付记录: 'Loading refunds and disputes',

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
  '请使用微信“扫一扫”扫码完成支付（不支持长按识别或从相册识别二维码）；本页会自动确认。':
    'Scan with WeChat “Scan” to pay (long-press or recognizing the QR image from the album is not supported). This page confirms automatically.',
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
  '在这里配置支付总开关、币种、余额、积分与付费文章；支付接口请前往“支付接口”页面管理。':
    'Configure payment switches, currency, balance, points and paid articles here. Manage payment interfaces on the Payment interfaces page.',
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
  订单操作: 'Order action',
  选择操作: 'Choose an action',
  取消订单: 'Cancel order',
  '你确定执行该操作吗？': 'Are you sure you want to perform this action?',
  订单已取消: 'Order cancelled',
  取消失败: 'Cancellation failed',
  当前后端不支持取消订单: 'This backend does not support cancelling orders',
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
  支付方式: 'Payment method',
  'JSAPI支付': 'JSAPI payment',
  'H5支付': 'H5 payment',
  'Native支付': 'Native payment',
  '公众号 AppID': 'Official account AppID',
  '微信支付公钥 ID': 'WeChat Pay public key ID',
  '使用微信支付公钥验签时填写公钥详情页中的 PUB_KEY_ID_… 公钥 ID；平台证书模式验签时可留空。用于应答与回调验签。':
    'With WeChat Pay public key verification, enter the PUB_KEY_ID_… public key ID from the public key page. Leave it empty for platform certificate verification. Used to verify responses and callbacks.',
  '商户 API 证书私钥（apiclient_key.pem），支持 PKCS#8 / PKCS#1 PEM 或纯 Base64，用于 APIv3 请求签名。':
    'Merchant API certificate private key (apiclient_key.pem), in PKCS#8 / PKCS#1 PEM or bare Base64, used to sign APIv3 requests.',
  '商户平台设置的 32 位 APIv3 密钥，用于解密支付成功回调通知。':
    'The 32-character APIv3 key set on the merchant platform, used to decrypt payment success notifications.',
  '推荐粘贴微信支付公钥（BEGIN PUBLIC KEY）；平台证书模式可粘贴平台证书（BEGIN CERTIFICATE）。用于应答与回调验签。':
    'Paste the WeChat Pay public key (BEGIN PUBLIC KEY) as recommended, or a platform certificate (BEGIN CERTIFICATE) for platform certificate mode. Used to verify responses and callbacks.',
  '公众号 AppSecret，用于网页授权获取付款用户 OpenID，仅 JSAPI 支付需要。':
    'The Official Account AppSecret used by OAuth to obtain the payer OpenID; required only for JSAPI payment.',
  '32 位字母数字组合': '32 letters and digits',
  'JSAPI 支付授权目录': 'JSAPI payment authorization directory',
  '商户平台配置的支付授权目录；支付页面须位于该目录下，并以 / 结尾。':
    'The payment authorization directory configured on the merchant platform; the payment page must be under it and the directory must end with /.',
  'JSAPI 网页授权域名': 'JSAPI OAuth domain',
  '公众平台配置的网页授权域名，用于 OAuth 获取付款用户的 OpenID。':
    'The OAuth domain configured on the official accounts platform, used to obtain the paying user’s OpenID.',
  'JSAPI 支付须使用已认证的服务号（或政府、媒体类型的公众号）的 AppID，并先在商户平台完成 AppID 绑定、开通 JSAPI 支付权限。':
    'JSAPI payment must use the AppID of a verified service account (or a government/media-type official account). Bind that AppID and enable JSAPI payment permission on the merchant platform first.',
  '须为已认证的服务号或政府/媒体类型公众号 AppID，并已与商户号绑定。':
    'Use the AppID of a verified service account or government/media-type official account that is bound to the merchant ID.',
  '须已开通 JSAPI 支付权限，并与上面的公众号 AppID 完成绑定。':
    'Enable JSAPI payment permission and bind it to the Official Account AppID above.',
  '商户平台“产品中心 → 开发配置 → 支付授权目录”中的配置，须以 / 结尾且与当前支付页面的协议、域名和目录一致；最多 5 个，不支持 IP。':
    'Configure this on the merchant platform under Product Center → Development Configuration → Payment authorization directory. It must end with / and match the protocol, domain and directory of the actual payment page; at most five are allowed and IP addresses are not supported.',
  '公众平台“设置与开发 → 公众号设置 → 功能设置 → 网页授权域名”中的配置，用于获取付款用户 OpenID；与支付授权目录分开配置。':
    'Configure this on the Official Accounts Platform under Settings and Development → Official Account Settings → Function Settings → Web authorization domain. It is used to obtain the payer OpenID and is separate from the payment authorization directory.',
  '支付结果待确认，请稍候或点击“我已完成支付”重新确认。':
    'Payment confirmation is pending. Please wait or click “I have completed payment” to check again.',
  'H5支付域名': 'H5 payment domain',
  '商户平台配置的 H5 支付域名；填写不带协议和路径的完整域名。':
    'The H5 payment domain configured on the merchant platform; enter the full hostname without protocol or path.',
  'H5 支付仅支持在手机浏览器（非微信客户端）中使用，不支持在 App 内使用；微信内请使用 JSAPI 支付。请先在商户平台开通 H5 支付权限、完成 AppID 绑定并配置 H5 支付域名。':
    'H5 payment works only in a mobile browser outside WeChat and is not supported inside apps. Use JSAPI payment inside WeChat. Enable H5 payment permission, bind the AppID and configure the H5 payment domain on the merchant platform first.',
  '可使用已认证的服务号、政府/媒体类型公众号、小程序或移动应用的 AppID，并须与商户号完成绑定。':
    'Use the AppID of a verified service account, government/media-type official account, mini program or mobile app, and bind it to the merchant ID.',
  '须已开通 H5 支付权限，并与上面的 AppID 完成绑定。':
    'Enable H5 payment permission and bind it to the AppID above.',
  '商户平台“产品中心 → 开发配置 → H5支付”中的域名，不含 http://、https:// 或路径；须与支付发起页及 redirect_url 的域名完全一致（区分大小写，最多 5 个）。':
    'Configure this on the merchant platform under Product Center → Development Configuration → H5 payment. Enter only the hostname without http://, https:// or a path. It must exactly match the domain of both the payment page and redirect_url (case-sensitive, at most five domains).',
  'Native 支付为商户提供在 PC 端网页浏览器中使用微信支付收款的能力。支持的主体类型：个体工商户、企业、事业单位、政府机关、社会组织；应用须为已认证的服务号、政府或媒体类型的公众号、小程序或移动应用。请先在商户平台开通 Native 支付权限并完成 AppID 授权绑定。':
    'Native payment lets merchants accept WeChat Pay in PC web browsers. Supported entity types: individual businesses, enterprises, public institutions, government agencies and social organizations. The app must be a verified service account, a verified government/media official account, a verified mini program or a verified mobile app. Enable Native payment permission and complete the AppID authorization binding on the merchant platform first.',
  '须已开通 Native 支付权限，并与上面的 AppID 完成绑定。':
    'Enable Native payment permission and bind it to the AppID above.',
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
  商户公钥: 'Merchant public key',
  平台公钥: 'Platform public key',
  算法: 'Algorithm',
  'Stripe Checkout 银行卡支付，填写 Secret Key 与 Webhook Secret。':
    'Stripe Checkout card payments. Enter the Secret Key and Webhook Secret.',
  '银行卡支付（Stripe）：支持中国银联、Visa、Mastercard、JCB、American Express 的借记卡与信用卡。':
    'Card payment (Stripe): supports debit and credit cards from China UnionPay, Visa, Mastercard, JCB and American Express.',
  '借记卡与信用卡已合并为同一接口，支持中国银联、Visa、Mastercard、JCB、American Express；Stripe 会根据卡号自动识别卡组织，无需另行选择。':
    'Debit and credit cards are merged into one interface and support China UnionPay, Visa, Mastercard, JCB and American Express. Stripe detects the card network from the card number, so no separate selection is required.',
  '银行卡支付已添加，无需重复添加。': 'Card payment has already been added; no duplicate is needed.',
  '易支付银行卡通道，填写网关地址、PID 和商户密钥。':
    'Epay card channel. Enter the gateway URL, PID and merchant key.',
  'PayPal Checkout，填写 Client ID 与 Client Secret。':
    'PayPal Checkout. Enter the Client ID and Client Secret.',
  '微信支付 Native / H5 / 公众号 JSAPI，填写商户号与证书。':
    'WeChat Pay Native, H5 and Official Account JSAPI. Enter the merchant ID and certificates.',
  '微信支付：选择 JSAPI支付、H5支付或 Native支付，并填写对应的商户参数与密钥。':
    'WeChat Pay: choose JSAPI, H5 or Native payment and enter the matching merchant parameters and credentials.',
  '支付宝电脑网站支付，填写应用 App ID 与 RSA2 密钥。':
    'Alipay web payment. Enter the App ID and RSA2 keys.',
  '彩虹易支付聚合收银台，填写网关地址、PID 和商户密钥。':
    'Epay aggregator checkout. Enter the gateway URL, PID and merchant key.',
  '彩虹易支付 v1（MD5）或 v2（RSA）聚合收银台，填写网关、商户号及对应算法配置。':
    'Rainbow Epay v1 (MD5) or v2 (RSA) checkout. Enter the gateway, merchant ID and credentials for the selected algorithm.',
  选择会员方案: 'Choose a membership plan',
  '不同方案对应不同价格和有效期，请选择适合你的方案。':
    'Each plan has its own price and duration. Choose the one that suits you.',
  已选择: 'Selected',
  '当前方案：{name}': 'Current plan: {name}',
  '站长可以在后台「用户 → 会员方案」里配置多个会员方案。':
    'The site owner can configure multiple membership plans under Users → Membership plans.',
  支付接口: 'Payment interfaces',
  '当前后端不支持保存支付设置。': 'This backend does not support saving payment settings.',
  支付接口已添加: 'Payment interface added',
  正在载入支付接口: 'Loading payment interfaces',
  无法读取支付接口: 'Could not load payment interfaces',
  '管理站点使用的支付接口；添加后可前往支付设置填写对应的商户参数与密钥。':
    'Manage the payment interfaces used by this site. After adding one, open payment settings to enter its merchant parameters and credentials.',
  '管理站点使用的支付接口；可以编辑接口图片、支付方式和对应的配置参数。':
    'Manage the payment interfaces used by this site. Edit each interface image, payment method and related configuration here.',
  添加支付接口: 'Add payment interface',
  已添加的支付接口: 'Added payment interfaces',
  '共 {count} 个': '{count} total',
  接入方式: 'Access method',
  配置完整: 'Fully configured',
  '请前往支付设置完善该接口配置。': 'Open payment settings to finish configuring this interface.',
  配置接口: 'Configure interface',
  完善配置: 'Complete setup',
  还没有添加支付接口: 'No payment interfaces added yet',
  '点击“添加支付接口”选择并启用支付渠道，然后到支付设置填写必要的参数。':
    'Click “Add payment interface” to choose and enable a payment channel, then fill in the required credentials in payment settings.',
  确认添加: 'Add interface',
  接口类型: 'Interface type',
  '添加后请在“支付设置”中填写该接口的商户参数和密钥；配置完成后接口才会在结账时出现。':
    'After adding it, fill in the merchant parameters and credentials under Payment settings. The interface will appear at checkout only after it is fully configured.',
  '所有可用支付接口均已添加。': 'All available payment interfaces have been added.',
  自动分流: 'Automatic routing',
  已添加: 'Added',
  '当前后端不支持图片上传。': 'This backend does not support image uploads.',
  图片已上传: 'Image uploaded',
  '支付宝 JSAPI 授权域名': 'Alipay JSAPI authorized domain',
  手机网站支付域名: 'Mobile website payment domain',
  电脑网站支付域名: 'Website payment domain',
  当面付门店编号: 'Face-to-face payment store ID',
  '请完善该接口的配置。': 'Complete the configuration for this interface.',
  编辑配置: 'Edit configuration',
  删除配置: 'Delete configuration',
  '确认要删除这个支付配置吗': 'Delete this payment configuration?',
  再想想: 'Keep it',
  确认删除: 'Confirm delete',
  支付配置已删除: 'Payment configuration deleted',
  '删除后，该支付方式卡片将从页面移除，渠道下的其他支付方式不受影响。':
    'This payment-method card will be removed from the page. Other payment methods for this provider are not affected.',
  '删除后，该接口的卡片、已填写的配置和密钥将一并移除，且无法恢复。':
    'This card, its saved settings and credentials will be removed permanently.',
  '点击“添加支付接口”选择并启用支付渠道，然后填写必要的参数。':
    'Click “Add payment interface” to choose and enable a payment channel, then fill in the required credentials.',
  编辑支付接口: 'Edit payment interface',
  保存配置: 'Save configuration',
  接口图片: 'Interface image',
  '支持 PNG、JPG、WebP、GIF；上传后显示在支付接口卡片上。':
    'Supports PNG, JPG, WebP and GIF. The uploaded image is shown on the payment interface card.',
  上传接口图片: 'Upload interface image',
  移除图片: 'Remove image',
  JSAPI: 'JSAPI',
  手机网页支付: 'Mobile web payment',
  电脑网页支付: 'Desktop web payment',
  当面付: 'Face-to-face payment',
  借记卡: 'Debit card',
  信用卡: 'Credit card',
  QQ钱包: 'QQ Wallet',
  '微信支付的 JSAPI、H5支付、Native支付配置已迁移到支付接口页面。':
    'The JSAPI, H5 and Native configuration for WeChat Pay has moved to Payment interfaces.',
  '易支付的 v1/v2 配置已迁移到支付接口页面。':
    'Epay v1/v2 configuration has moved to Payment interfaces.',
  前往支付接口配置: 'Go to payment interface settings',
  '该支付方式已添加，请选择其他支付方式。':
    'This payment method has already been added. Choose another payment method.',
  '该接口类型的全部支付方式均已添加。':
    'All payment methods for this interface type have already been added.',
  'v1、v2 算法均可同时选择多个支付方式；选择多个时进入易支付聚合收银台，只选一个时直接进入对应支付方式。':
    'Both v1 and v2 allow selecting multiple payment methods. Multiple selections open the Epay aggregate cashier; a single selection goes directly to that payment method.',

  // 支付宝四种支付方式与对应配置
  '支付宝：选择 JSAPI支付、手机网站支付、电脑网站支付或当面付，并填写对应的应用参数与密钥。':
    'Alipay: choose JSAPI, mobile web, desktop web or face-to-face payment and enter the matching app parameters and keys.',
  手机网站支付: 'Mobile website payment',
  电脑网站支付: 'Desktop website payment',
  '卖家支付宝用户 ID': 'Seller Alipay user ID',
  '选填；收款支付宝账号的 2088 开头用户 ID，留空则收款到签约账号。':
    'Optional. The 2088… user ID of the receiving Alipay account; leave empty to use the account that signed the product.',
  '小程序 AppID': 'Mini program AppID',
  'JSAPI 支付使用的 op_app_id，填写实际唤起支付宝收银台的小程序 AppID；留空时使用应用 AppID。':
    'The Alipay mini program AppID (op_app_id) that opens the cashier for JSAPI payment. Leave empty to use the application AppID.',
  '支付宝开放平台配置的授权回调域名，用于网页授权获取买家 user_id。':
    'The authorized redirect domain configured on the Alipay open platform, used to obtain the buyer user_id by web authorization.',
  '支付宝开放平台配置的手机网站支付域名；填写不带协议和路径的完整域名。':
    'The mobile website payment domain configured on the Alipay open platform; enter the full hostname without protocol or path.',
  '支付宝开放平台配置的电脑网站支付域名；填写不带协议和路径的完整域名。':
    'The desktop website payment domain configured on the Alipay open platform; enter the full hostname without protocol or path.',
  '选填；当面付门店编号 store_id，会随付款码支付请求传给支付宝。':
    'Optional. The face-to-face store ID (store_id) sent with the payment-code payment request.',
  '当面付为付款码支付：顾客在手机上打开支付宝出示付款码，收银员用扫码枪扫描或输入付款码数字后提交。请先在支付宝开放平台签约当面付并配置线下门店、终端。':
    'Face-to-face payment uses a payment code: the cashier scans the code shown by the customer in Alipay, or enters its digits, and submits it. Sign the face-to-face product on the Alipay Open Platform and configure the offline store and terminal first.',
  当面付终端号: 'Face-to-face terminal ID',
  '选填；机具终端编号 terminal_id。': 'Optional. The terminal ID (terminal_id) of the device.',
  '支付宝授权启动失败': 'Could not start Alipay authorization',
  '请在支付宝小程序中打开本页后再使用 JSAPI 支付。': 'Open this page inside the Alipay mini program to use JSAPI payment.',
  '支付宝支付未完成，请重试。': 'Alipay payment did not complete. Please try again.',
  '在支付宝小程序内调起支付后请回到本页确认结果。':
    'Complete the payment in the Alipay mini program, then return to this page to confirm the result.',
  重新调起支付宝支付: 'Invoke Alipay payment again',

  // 支付宝签名固定为 RSA2，界面只保留多行密钥文本框。
  '粘贴应用私钥，使用 RSA2（SHA256WithRSA）；支持 PKCS8（BEGIN PRIVATE KEY）与 PKCS1（BEGIN RSA PRIVATE KEY）格式。':
    'Paste the application private key. RSA2 (SHA256WithRSA) is used; PKCS8 (BEGIN PRIVATE KEY) and PKCS1 (BEGIN RSA PRIVATE KEY) are both accepted.',
  '粘贴支付宝公钥，支持 PEM 或纯 Base64（BEGIN PUBLIC KEY）。':
    'Paste the Alipay public key as PEM or plain Base64 (BEGIN PUBLIC KEY).',
  '请输入支付宝付款码。': 'Enter the Alipay payment code.',
  '当前后端不支持支付宝当面付。': 'This backend does not support Alipay face-to-face payments.',
  '请顾客打开支付宝出示付款码，由收银员使用扫码枪扫描，或手动输入付款码数字。':
    'Ask the customer to open Alipay and show the payment code. Scan it with the cashier scanner or enter the digits manually.',
  支付宝付款码: 'Alipay payment code',
  '付款码仅限单次使用并会自动刷新，请让顾客在手机上完成密码确认。':
    'The payment code is single-use and refreshes automatically. Ask the customer to confirm the payment password on the phone.',
  '扫码或输入支付宝付款码': 'Scan or enter the Alipay payment code',
  提交付款码: 'Submit payment code',
  等待付款结果: 'Waiting for payment result',
  '付款码已提交，请在手机上完成付款；系统正在查询支付结果。':
    'The payment code was submitted. Please complete the payment on the phone; the system is checking the result.',
  '支付结果暂时无法确认，请稍后点击“我已完成支付”重新查询。':
    'The payment result is not confirmed yet. Click “I have completed payment” again shortly to recheck.',
  '付款超时，本次付款已撤销，请重新发起支付。':
    'The payment timed out and this payment was cancelled. Please start a new payment.',
};

export default fragment;
