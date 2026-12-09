# Stripe 与 PayPal 真实支付接入

平台支持在后台选择 `stripe`、`paypal` 或原有的 `generic` 通用网关。所有真实支付渠道默认关闭；请先在测试环境完成下单、支付、重复回调和金额校验，再开启 `payment_enabled`。

## 公共配置

- `payment_currency`：三位 ISO 币种代码，例如 `USD`、`EUR`、`JPY`。
- `payment_product_name`：支付商收银台显示的商品名称。
- `payment_success_url`：支付成功后的完整返回地址，可包含 `{order_no}`。
- `payment_cancel_url`：取消支付后的完整返回地址。
- `payment_order_expire_minutes`：本地订单有效期；Stripe 最低按 30 分钟处理，PayPal 最低按 6 小时处理。
- `payment_min_amount` / `payment_max_amount`：单笔充值范围。

返回地址只用于用户体验，不能作为到账依据。钱包入账只由通过官方验证的服务端 webhook 触发。

在线充值到账的算力是一个独立的"充值包"批次，默认 180 天有效；各入账来源（注册赠送、充值包、卡密、签到、推荐奖励）的有效天数在系统配置 `credit_lot_expiry_days` 中设置，修改只影响之后的入账。

## Stripe Checkout

1. 在 Stripe 测试模式获取 `sk_test_...` Secret Key。
2. 后台支付渠道选择 `stripe`，填写 `stripe_secret_key`。
3. 在 Stripe Workbench 创建 webhook endpoint：

```text
https://你的API域名/api/payment/webhooks/stripe
```

4. 订阅事件：

```text
checkout.session.completed
checkout.session.async_payment_succeeded
```

5. 将 endpoint 对应的 `whsec_...` 填入 `stripe_webhook_secret`。
6. 测试成功后再换成 Live Secret Key 和 Live endpoint secret，最后开启在线支付。

平台创建一次性 Checkout Session，使用平台订单号作为 Stripe 幂等键和 `client_reference_id`。回调会校验原始请求体、`Stripe-Signature`、五分钟时间窗口、Session ID、金额和币种。

## 包月套餐

包月套餐（Basic / Standard / Pro，月付或年付）走上面同一套一次性支付：使用已配置的支付渠道（Stripe、PayPal 或通用支付）和平台支付币种 `payment_currency`，不需要在 Stripe 创建 Price，也不需要额外的 webhook 事件或 Customer Portal。套餐不自动续费。

### 1. 在后台配置套餐

后台「包月套餐」新增套餐：编码、名称、档位（数字越大越高，用户只能升级到更高档位）、每月发放算力、月付价格、年付价格（留空表示不提供年付）、上下架和排序。

- 价格使用平台支付币种，小数位要符合币种要求（日元为整数）。前台会显示年付相对按月购买 12 个月节省的比例。
- 修改价格或每月算力只影响之后的购买；已经买了的月份（包括年付还没发放的月份）按购买时的算力发放。
- 修改平台支付币种后，需要同时检查并调整套餐价格。

### 2. 购买和升级规则

- 有生效中的套餐时不能再次购买：前台不显示购买和续费按钮，下单接口也会拒绝，只能升级到更高档位。套餐到期后可以重新购买任意套餐，包括换成低档套餐或改为年付。
- 付款成功后立即生效，第 1 个月算力立即到账。例外：购买前打开的两个付款页面先后付款时，已付款的订单不能拒绝，后付款的那笔顺延到前一笔结束后开始，开始前不发放算力，也不计入用户的可用算力。
- 年付一次付 12 个月。付款时没有发放的月份（年付的第 2–12 个月、顺延购买的所有月份）由 API 进程每分钟检查一次，在每月开始后发放。每个月的算力当月有效，不结转。月份按 UTC 计算，按开始日对齐，当月没有这一天时取当月最后一天。
- 升级立即生效：费用 =（新套餐价格 − 原套餐价格）× 剩余月数（含当月）÷ 购买月数，月付按月付价格、年付按年付价格计算；当月立即补发两档的算力差额，这次购买剩余的月份改按新套餐发放，已排队的其他购买不变。不提供降级，换低档套餐需要等当前套餐到期后购买。
- 到期前 3 天发送站内提醒，提示到期后可以重新购买；有排队中的购买时不提醒。
- 套餐订单不计入充值推荐奖励。退款需在支付渠道处理后，用后台「调余额」人工处理算力。

### 3. 返回地址

Stripe 和 PayPal 的套餐订单付款后返回 `/app/subscription?order_no=...`，取消时返回 `/app/plans`；页面会轮询订单状态并刷新。站点地址优先使用 API 的环境变量 `BASE_URL`，未配置时使用发起请求的页面地址，正式环境请配置 `BASE_URL`。通用支付沿用自己的返回页。

### 4. 验收

- **本地**：开发环境（`APP_ENV=development`）在支付渠道没有完整配置时使用模拟支付。在后台「系统配置」开启在线支付后，前台「包月套餐」确认后立即生效，不会真实扣款。依次验证：月付购买 → 有效期内包月套餐页只显示升级 → 升级 → 换一个账号年付购买，并在后台「套餐购买记录」查看每月发放情况。
- **Stripe 测试模式**：用测试卡 `4242 4242 4242 4242` 购买一个套餐，确认 `checkout.session.completed` 到达后，「我的套餐」显示生效中，钱包出现一笔套餐算力批次。

## PayPal Checkout

1. 在 PayPal Developer Dashboard 创建 REST App，先使用 Sandbox Client ID 和 Secret。
2. 后台支付渠道选择 `paypal`，环境选择 `sandbox`，填写 Client ID、Client Secret。
3. 为该 App 创建 webhook：

```text
https://你的API域名/api/payment/webhooks/paypal
```

4. 至少订阅：

```text
CHECKOUT.ORDER.APPROVED
PAYMENT.CAPTURE.COMPLETED
```

5. 将创建后显示的 Webhook ID 填入 `paypal_webhook_id`。注意它不是 webhook URL。
6. Sandbox 完整测试后切换 `live` 并换成正式 App 凭据和正式 Webhook ID。

平台使用 OAuth2 Client Credentials 创建 Orders v2 订单。收到批准事件后，以平台订单号作为 `PayPal-Request-Id` 调用 capture；所有 webhook 都会回传至 PayPal 官方验签接口，只有 `SUCCESS` 才允许原子入账。重复批准、重复 capture 和重复 webhook 不会重复增加余额。

## 上线前检查

- API 必须使用公网 HTTPS，服务器时间需保持同步。
- Stripe Test 与 Live 的 webhook secret 不可混用。
- PayPal Sandbox 与 Live 的 Client、Secret、Webhook ID 不可混用。
- 支付币种必须受商户账户支持；修改币种后只能影响新订单。
- 不要通过成功返回页面直接增加余额。
- 在支付商后台确认一次付款只对应一条平台钱包流水。
- 退款、拒付和争议当前只记录在支付商侧，正式运营前应继续接入平台退款与对账流程。
- 包月套餐：`BASE_URL` 已配置；后台已录入套餐和价格；已按上文在测试模式完成一次购买。

官方参考：[Stripe Checkout Sessions](https://docs.stripe.com/api/checkout/sessions)、[Stripe webhook 签名](https://docs.stripe.com/webhooks/signature)、[PayPal Orders v2](https://developer.paypal.com/docs/api/orders/v2/)、[PayPal webhook 验证](https://developer.paypal.com/api/rest/webhooks/rest/)。
