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

## Stripe 订阅（Stripe Billing）

订阅套餐（Basic / Standard / Pro × 月付 / 年付）与一次性充值共用同一个 Stripe 账号、同一个 webhook 地址和同一个 `stripe_webhook_secret`。扣款和计费周期以 Stripe 为准，平台只在账单已付（`invoice.paid`）时发放订阅算力。

### 1. 创建价格并录入后台

1. 在 Stripe Dashboard 为每个套餐创建 Product，并为每个币种、计费周期各创建一个**循环计费（Recurring）** Price：
   - JPY 价格建议设为**含税**（Tax behavior: Inclusive），USD 价格设为**不含税**（Exclusive）。税务行为只能在 Stripe 设置，平台不计算税费。
   - 年付套餐的 Price 计费周期选 Yearly，月付选 Monthly。
2. 后台「订阅套餐」新增套餐：填写编码、名称、档位（数字越大档位越高，用于区分升级和降级）、计费周期、每月发放算力，以及 JPY / USD 的 Price ID。
3. 保存时平台会向 Stripe 校验：Price 存在且启用、是循环计费、币种和计费周期与套餐一致，并读回金额用于前台展示。不符合会直接报错，不会保存。
4. 调价：在 Stripe 新建 Price，再把新的 Price ID 填回同一个套餐。新购买使用新价格；老订阅继续按原价格续费，续费账单仍能对应到这个套餐并照常发放算力。
5. 修改每月算力只影响之后的发放，已经发出的算力不变。下架套餐后不能再被新购买，已订阅用户照常续费。

### 2. 配置 webhook 事件

在原有 endpoint（`https://你的API域名/api/payment/webhooks/stripe`）上**追加**以下事件：

```text
checkout.session.completed
checkout.session.async_payment_succeeded
checkout.session.expired
invoice.paid
invoice.payment_failed
customer.subscription.updated
customer.subscription.deleted
charge.dispute.created
```

平台按事件 ID 去重：同一事件重复投递不会重复发放；处理失败会返回 500，由 Stripe 自动重试。后台「订阅管理」的详情里可以看到每个事件的处理结果。

### 3. 配置 Customer Portal

在 Stripe Dashboard → Settings → Billing → Customer portal：

- **开启**：更新支付方式、查看账单历史。
- **关闭**：取消订阅、切换套餐（升级、降级）。订阅的取消和变更必须在平台「我的订阅」页操作，这样升级补发算力等规则才会执行。
- 退款不在 Portal 中开放。确有退款时由运营在 Stripe 后台操作，再用后台「调余额」人工处理算力（平台不会因退款或拒付自动收回算力；收到拒付通知时只在订阅上打标记）。

### 4. 配置自动重试与站点地址

- Settings → Billing → Subscriptions and emails → **Smart Retries**：按运营需要设置重试次数和最终动作（建议最终取消订阅）。续费扣款失败时平台会立即停用订阅、不发放新一期算力；之后重试成功会自动恢复并发放当期算力；最终取消后订阅结束，剩余订阅算力作废。
- API 的环境变量 `BASE_URL` 必须设为前台站点地址（例如 `https://starai.example.com`），用于生成 Stripe 结账和 Portal 的返回地址（`/app/subscription`、`/app/plans`）。未配置时会退回使用请求来源地址，正式环境请务必配置。
- API 进程每小时自动核对一次：发放年付订阅到期的月度算力、补发因 webhook 丢失而漏发的算力、清理超时未支付的结账。后台订阅详情的「重新同步」可以手动触发单个订阅的核对，不会重复发放。

### 5. 测试模式验收（Test Clocks）

上线前请在 Stripe 测试模式完整走一遍（使用 `sk_test_...` 和测试 endpoint 的 `whsec_...`）：

1. 后台录入 Basic、Standard（月付）和一个年付套餐，确认能保存并显示从 Stripe 读回的金额。
2. 在 Stripe Dashboard → Billing → Test clocks 新建时钟，并在该时钟下新建一个 Customer（Stripe 只允许在创建 Customer 时绑定时钟）。在这个测试用户首次订阅前，把它的 `users.stripe_customer_id` 设为该 Customer ID，平台就会复用这个 Customer，之后推进时钟即可模拟续费。
3. 前台「订阅套餐」用测试卡 `4242 4242 4242 4242` 订阅 Basic 月付：确认页内容完整；支付后「我的订阅」显示生效中，钱包出现一笔订阅算力，到期时间为当期结束。
4. 推进时钟一个月：续费成功，发放新一期算力，上期剩余算力按原有效期过期。
5. 在「我的订阅」升级到 Standard：立即生效、补收差价，并补发两档算力差额。
6. 降级回 Basic：显示「下期变更」；推进时钟后按 Basic 收费和发放；也可在生效前撤销。
7. 把支付方式换成失败卡 `4000 0000 0000 0341` 后推进时钟：订阅变为已停用、不发放新算力；换回正常卡后重试成功，订阅恢复并发放当期算力。
8. 取消订阅：显示「将于某日结束」；推进到期末后订阅结束，剩余订阅算力作废。
9. 年付套餐：订阅后只发放第 1 个月；推进一个月后由每小时核对任务发放第 2 个月。
10. 每一步后台「订阅管理」详情中的发放记录和 Stripe 事件都应与上述一致，用户钱包的算力批次明细与余额一致。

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
- 退款、拒付和争议当前只记录在支付商侧（订阅的拒付会在后台「订阅管理」标记），正式运营前应继续接入平台退款与对账流程。
- 订阅：`BASE_URL` 已配置；webhook 已追加订阅事件；Customer Portal 已关闭取消和套餐切换；已按上文完成 Test Clocks 验收。

官方参考：[Stripe Checkout Sessions](https://docs.stripe.com/api/checkout/sessions)、[Stripe Billing 订阅](https://docs.stripe.com/billing/subscriptions/overview)、[Subscription Schedules](https://docs.stripe.com/billing/subscriptions/subscription-schedules)、[Test clocks](https://docs.stripe.com/billing/testing/test-clocks)、[Stripe webhook 签名](https://docs.stripe.com/webhooks/signature)、[PayPal Orders v2](https://developer.paypal.com/docs/api/orders/v2/)、[PayPal webhook 验证](https://developer.paypal.com/api/rest/webhooks/rest/)。
