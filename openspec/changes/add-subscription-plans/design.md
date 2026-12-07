# Design：包月套餐

## Context

动机和范围见 `proposal.md`，需求见 `specs/subscription-billing/spec.md`。现状中影响设计的约束：

- **一次性支付**：`PaymentService` 创建订单（`orders`），支持 Stripe（Checkout `mode=payment`，用 `price_data` 直接传金额）、PayPal、通用支付三种渠道。三种渠道的付款通知都进入 `completeOrder`，按订单号加行锁、幂等入账。开发环境（`APP_ENV` 为 development、local、test）可以走模拟支付，订单创建后直接标记已付。
- **币种**：订单使用平台支付币种 `payment_currency`；Stripe 按币种的小数位换算最小单位，金额精度不符时拒绝下单。
- **账本**（`add-credit-lots`）：`billing.GrantTx` 在调用方的事务中入账，支持来源 `subscription`、有效期和发放键（幂等）；批次到期由 Worker 的过期任务处理。
- **站内通知**：`notifications` 表；前端按标题或类型映射到多语言文案，内容原样显示。
- **历史**：本变更最初按 Stripe Billing 自动续费实现。2026-12-07 产品确认改为手动购买（见文末"历史"），相关代码都未推送，可以直接重写。

## Goals / Non-Goals

**Goals：**
- 套餐的购买和升级完全复用现有订单和支付渠道，不引入新的外部配置。
- 付款完成、按月发放、升级都在单个数据库事务内完成；付款通知重复、任务重复运行或多实例同时运行都不会重复发放。

**Non-Goals：**
- 自动续费、周期扣款、取消和退款。
- 多币种。
- 套餐订单触发充值推荐奖励（见 Open Questions）。

## Decisions

### D1. 复用订单：增加订单类型

- `orders` 增加：`order_type`（`recharge`、`plan`、`plan_upgrade`，默认 `recharge`）、`subscription_plan_id`、`plan_term`、`subscription_purchase_id`（升级的目标购买）、`plan_from_month`（升级从第几个月开始）、`plan_monthly_credits`（下单时记录的每月算力：购买为套餐的每月算力，升级为每月补发的差额）。
- 下单时金额由服务端按套餐配置计算，不读取客户端金额，也不受充值金额上下限限制。
- Stripe Checkout 和 PayPal 的商品名为"套餐名 + 时长"。返回地址：能确定站点地址时（`BASE_URL`，或请求的 Origin）改为 `/app/subscription?order_no=...`，否则沿用支付配置中的返回地址。
- `completeOrder` 锁定订单后按类型分支：`recharge` 走原逻辑；`plan`、`plan_upgrade` 在同一个事务中调用套餐服务生效。订单已经是已付时直接返回成功。
- 开发环境的模拟支付：和充值一样，下单即付款，并在同一个事务中生效。
- **备选**：单独建套餐订单表。否决：要为三种支付渠道重复实现下单和回调。

### D2. 数据表

- **`subscription_plans`**：`code`、名称、说明、`tier_rank`（数字越大档位越高）、`monthly_credits`、`monthly_price`、`annual_price`（可空，空表示不提供年付）、上下架、排序。
- **`subscription_purchases`**：每次付款成功的购买一条：用户、当前套餐（升级后变化）、`term`（month、year）、`months`（1 或 12）、订单号、金额、币种、`starts_at`、`ends_at`、`reminded_at`。
- **`subscription_grants`**：每个月一条（购买时一次生成 1 条或 12 条），升级补发也各记一条。字段：购买、月序号、类型（month、upgrade）、套餐、算力、`window_start`、`window_end`、`grant_key`（唯一）、`granted_at`（为空表示待发放）、账本批次 ID、来源订单号。
- 购买的状态不落库，按时间计算：`starts_at` 晚于现在为排队中，`ends_at` 早于或等于现在为已结束，其余为生效中。

### D3. 生效和顺延

- 付款完成时，在事务内锁定该用户（`users` 行锁），开始时间 = max(现在, 该用户所有购买中最晚的 `ends_at`)。两笔购买同时完成时，行锁保证它们依次顺延，不会重叠。
- 月份窗口：第 k 个月为 [开始 + (k−1) 个月, 开始 + k 个月)，按 UTC 计算，按开始日对齐，月底取当月最后一天（复用已实现的 `addMonthsClamped`）。每月算力取下单时记录在订单上的值，期间改价不影响这笔购买。
- 第 1 个月在事务内立即发放，批次有效期为第 1 个月的窗口结束；其余月份写入待发放记录。

### D4. 按月发放任务

- API 进程每 5 分钟运行一次：取 `granted_at` 为空、`window_start` 不晚于现在的记录（`FOR UPDATE SKIP LOCKED`，每次最多 500 条），逐条入账并写 `granted_at`。
- 批次有效期为 `window_end`。如果服务停机太久、窗口在发放时已经结束，有效期延长到发放后 24 小时，避免已付费的算力直接作废。
- 发放键为 `plan:<购买ID>:m<k>`，写入账本时再加前缀；任务重复运行或多实例同时运行都不会重复发放。
- 放在 API 进程的原因：发放使用 `billing.GrantTx` 等 Go 代码，而 Worker 是独立的 Go 模块。账本过期仍由 Worker 处理。

### D5. 升级

- 当前月份：该用户 `window_start` ≤ 现在 < `window_end` 的 month 记录。它所属的购买就是升级对象；没有当前月份时不能升级。
- 校验：目标套餐已上架、档位更高；年付购买的目标套餐必须有年付价格；费用和每月差额算力都必须大于 0。
- 费用 = (目标价格 − 原套餐价格) × 剩余月数 ÷ 购买月数，剩余月数 = 购买月数 − 当前月序号 + 1。月付用月付价格，年付用年付价格，都取下单时的现行价格；原套餐缺少对应价格时（例如年付价格已被清空），用这笔购买的实付金额代替。结果按币种的小数位四舍五入（JPY 为整数）。
- 每月差额算力 = 目标套餐每月算力 − 当前月份的算力，下单时记入订单（`plan_monthly_credits`）。付款确认时按订单记录执行，不受期间改价影响。
- 付款确认时，从 `plan_from_month` 起的每个月：
  - 已发放的月份：补发差额（类型 upgrade），有效期为该月结束；
  - 待发放的月份：算力加上差额，套餐改为目标套餐。
  - 购买的当前套餐改为目标套餐；其他购买不变。
- **延迟到账**（例如便利店付款几天后才确认）：确认时如果某个已发放的月份已经结束，它的补发有效期延长到这笔购买下一个未结束月份的结束时间；购买已经全部结束时，延长到确认后 1 个月。
- 同一笔购买付了两个升级订单：每个订单按自己的记录补发，用户付几次得几次，不做退款。

### D6. 到期提醒

- 在 D4 的同一个任务中：找出 `ends_at` 在未来 3 天内、`reminded_at` 为空、并且该用户没有更晚结束的购买的记录，写一条站内通知并设置 `reminded_at`（同一事务，条件更新保证只发一次）。
- 通知类型为 `plan_expiring`，内容记录套餐名和到期时间（JSON）；前端按类型显示本地化的标题和内容，按用户所在时区显示时间。
- 购买成功和升级成功也各发一条站内通知，代替原来的"充值成功"通知。

### D7. 接口

- **用户端**：
  - `GET /api/subscription-plans`：公开，上架套餐和平台支付币种。
  - `GET /api/subscriptions/me`：当前月份、整体到期日、排队的购买、待发放计划、购买和发放记录、购买预览日期（月付和年付的起止时间）、各更高档位的升级报价。
  - `POST /api/subscriptions/orders`：购买（套餐、月付或年付）。
  - `POST /api/subscriptions/upgrade-orders`：升级（目标套餐）。
  - 订单状态沿用 `GET /api/payment/orders/:order_no`。
- **管理端**：
  - `GET`、`POST /admin/api/subscription-plans`：保存需要超级管理员，并记录操作日志。
  - `GET /admin/api/subscriptions`：购买记录，按状态筛选、分页。
  - `GET /admin/api/subscriptions/:id`：详情，包括每月发放和相关订单。

### D8. 前端

- **包月套餐页**：月付和年付切换，年付显示节省比例。已有套餐时，按钮显示"购买（从某日起生效）"；更高档位另外显示"立即升级"和费用。确认框展示 spec 要求的内容。
- **我的套餐页**：内容见 spec。从支付页返回时带 `order_no`，页面轮询订单状态，已付后刷新。
- 菜单和页面标题为"包月套餐""我的套餐"；去掉自动续费、取消、管理支付方式相关的文案。

### D9. 和账本的对接

- 入账使用 `billing.GrantTx`，来源 `subscription`；交易类型 `subscription_grant`（每月发放）和 `subscription_upgrade`（升级补发）。消费顺序、到期和退回规则沿用 `add-credit-lots`。

### 历史：从 Stripe Billing 改为手动购买

- 原方案使用 Stripe Billing 自动续费：Price ID、订阅事件 Webhook、Subscription Schedule、Customer Portal、每小时对账。2026-12-07 产品确认"包月套餐不一定要用 Stripe 订阅，用户每月登录支付"，因此整体改为本方案。
- 删除：Stripe 订阅客户端、订阅 Webhook 分支、对账任务，以及 `subscription_plan_prices`、`stripe_events`、`users.stripe_customer_id` 等表和字段。
- 保留复用：`addMonthsClamped`、发放记录、账本对接方式和页面框架。

## Risks / Trade-offs

- [没有自动续费，续费率可能偏低] → 到期前 3 天站内提醒；页面突出显示到期日和续费入口。
- [延迟到账的升级订单] → 见 D5。
- [同一用户同时完成两笔购买] → 用户行锁保证依次顺延，不会重叠。
- [支付渠道的付款通知丢失] → 与充值相同，依赖支付渠道的重试；未付款的套餐订单不会生效。
- [平台支付币种以后变更] → 订单和购买记录保存当时的币种；套餐价格只是数字，改币种时需要管理员同时调整价格。
- [年付一次收取 12 个月的费用，算力按月发放] → 与产品确认一致；用户端和后台都能看到发放计划。

## Migration Plan

1. 重写迁移 158（尚未推送）：建 `subscription_plans`、`subscription_purchases`、`subscription_grants`；`orders` 增加套餐相关字段；附带 down 脚本；更新 `checksums.sha256`。已经执行过旧版 158 的本地库：先执行旧版的 down 脚本并删除迁移记录，再执行新版。
2. 部署后在后台录入套餐和价格。
3. 回滚：下架所有套餐即可关闭入口；down 脚本删除新增的表和字段。项目尚未上线，没有需要保留的数据。

## Open Questions

- 套餐订单是否也触发充值推荐奖励：本变更暂不触发；以后需要时单独调整，不影响本设计。
