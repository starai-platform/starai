# Design：订阅套餐

## Context

动机和范围见 `proposal.md`。现状中影响设计的约束：

- **Stripe 接入方式**：现在只有一次性付款。`service/payment_stripe.go` 直接用 HTTP 调用 Stripe API（没有引入 SDK），API 地址可配置（`stripeAPIBase`，测试时可以指向模拟服务）。Webhook 统一走 `POST /api/payment/webhooks/stripe`，现在只处理 `checkout.session.completed` 和 `checkout.session.async_payment_succeeded`。
- **支付配置**：`PaymentProviderConfig` 只有一个币种 `Currency`；充值套餐表 `payment_packages` 只有一个金额。
- **订单**：`orders` 表的到账逻辑在 `completeOrder` 中，按订单号幂等。
- **依赖账本**：订阅依赖 `add-credit-lots` 提供的 `Grant`（入账，带来源 subscription、有效期、业务单号，幂等）和 `VoidLot`（提前作废），以及 worker 中可复用的 asynq 定时调度器。
- **不做退款、拒付和宽限期**（见 proposal）。

## Goals / Non-Goals

**Goals：**
- Stripe 作为扣款和计费周期的唯一依据，平台通过 Webhook 同步状态，并据此发点。
- 事件重复、乱序、延迟到达时，状态和发点结果都正确，不重发、不漏发。
- 订阅和现有的一次性充值共用同一个 Stripe 账号和 Webhook 端点，互不影响。

**Non-Goals：**
- 不引入 Stripe SDK，延续现有的 HTTP 调用方式。
- 不做 Stripe Tax 和销售税计算。价格是否含税，在 Stripe Price 上设置（见 D2）。
- 不支持一个用户同时有多个订阅。

## Decisions

### D1. Stripe 为准，平台镜像状态，由"账单已付"事件触发发点

- 首次订阅通过 Checkout Session（`mode=subscription`）完成；后续续费、升级、降级、取消都以 Stripe 上的订阅对象为准。
- 收到任何订阅相关事件后，平台**都回查 Stripe 获取订阅的最新状态**再更新本地记录，而不是只依赖事件里的内容。这样乱序到达的事件不会把状态改错。
- 只有 `invoice.paid` 会触发发点，并按 `billing_reason` 区分：
  - `subscription_create` 或 `subscription_cycle`：发放当期算力；
  - `subscription_update`：处理升级，补发差额（见 D5）。
- 备选：在 `checkout.session.completed` 或 `customer.subscription.updated` 时发点。但这两个事件不代表钱已经收到（可能是 incomplete 状态），否决。

### D2. 套餐与价格：价格在 Stripe 后台建，平台只填 Price ID，点数在平台配置

- **`subscription_plans`**：`code`、名称、档位（`tier_rank`，数字越大档位越高，用来判断升级还是降级）、计费周期（month、year）、**每月发放的算力数量**（管理平台配置）、上下架、排序。
- **`subscription_plan_prices`**：`plan_id`、币种（JPY、USD）、`stripe_price_id`。管理员先在 Stripe 后台建好 Price，再把 Price ID 填进平台。保存时平台调用 Stripe 校验：Price 存在、币种一致、周期一致、是循环计费的 Price；并把金额读回来，用于价格页展示。
- **为什么**：Stripe 的 Price 建好后不能修改，日元含税、美元不含税这类税务设置（`tax_behavior`）也在 Price 上，在 Stripe 后台建最直观，平台不用重复实现这套逻辑。
- **备选**：在平台填金额，由平台调用 API 自动创建 Price。这样要处理"改价就要建新 Price、旧订阅怎么办"等问题，代码更多，以后需要时再做。
- **修改点数**：只影响之后的发点，已经发出的批次不变（与 proposal 一致）。
- **调价（实现中补充）**：价格表增加 `is_current`。管理员把某币种换成新的 Price ID 时，旧价格不删除，只标记为非当前：新购买只用当前价格；老订阅继续按旧价格续费，续费账单的 Price ID 仍能对应到这个套餐并照常发点。订阅表记录它在 Stripe 上实际使用的 `stripe_price_id`，"下次扣款金额"按实际价格显示。产品规划中有"公测 4 周后调价"的预案，所以这一点必须支持。

### D3. 订阅与发点记录

- **`subscriptions`**：`user_id`、`plan_id`（当前生效的套餐）、`pending_plan_id`（降级时，下期生效的套餐）、币种、`stripe_customer_id`、`stripe_subscription_id`（唯一）、状态、`current_period_start`、`current_period_end`、`cancel_at_period_end`、时间戳。
- **状态**：
  - `incomplete`：结账未完成；
  - `active`：生效中；
  - `suspended`：续费扣款失败，停用；
  - `canceled`：已申请取消，当期仍然有效；
  - `expired`：已结束。
- **每个用户最多一个**状态为 `incomplete`、`active`、`suspended` 或 `canceled` 的订阅，用部分唯一索引保证。
- **`subscription_grants`**：`subscription_id`、`grant_key`（发点批次键，例如 `in_xxx:m1` 表示某张账单的第 1 个月，或 `in_xxx:upgrade`）、类型（period、upgrade）、算力数量、批次窗口的起止时间、对应的账本批次 ID。`grant_key` 唯一，并同时作为 `Grant` 的业务单号，确保不会重复发点。
- **`stripe_events`**：`event_id` 唯一、类型、收到时间、处理时间、处理结果。用于去重和后台排查。
- **`users.stripe_customer_id`**：每个用户在 Stripe 中只有一个 Customer，订阅和以后的支付都复用它。

### D4. 发点窗口：月付按周期，年付按月

- **月付**：`invoice.paid` 到达时，发放当月套餐的每月算力，有效期到本期结束（`current_period_end`）。
- **年付**：`invoice.paid` 到达时，立即发放第 1 个月的算力，有效期到"周期开始 + 1 个月"。第 2 到第 12 个月由定时任务按月补发：任务每小时扫描一次（实现中放在 API 进程，见下方"实现说明"），找出生效中的年付订阅中"本月窗口已经开始但还没发放"的记录并发放。每个窗口的 `grant_key` 固定为 `<账单号>:m<序号>`。月份按自然日对齐，遇到月底没有对应日期时，取当月最后一天。
- 订阅为 `suspended` 或 `expired` 时，定时任务不发放。

### D5. 升级：立即生效、立即收费、补发差额

- 平台调用 Stripe 更新订阅的价格，参数为 `proration_behavior=always_invoice`（立即按比例开出补差价的账单）和 `payment_behavior=pending_if_incomplete`（补差价扣款失败时，订阅保持不变）。
- 补差价的 `invoice.paid`（`billing_reason=subscription_update`）到达后：把 `plan_id` 切换到新套餐，补发差额 = 新套餐每月算力 − 旧套餐每月算力（小于等于 0 时不补发）。补发的批次有效期，与当前这个月的发点窗口结束时间相同。
- 扣款失败时，订阅不变，提示用户支付失败，不补发。
- **只允许在同一计费周期内升降档**，例如月付 Basic 升到月付 Pro。月付和年付之间的切换，按降级的方式处理（D6），在下一期生效，不补发差额。原因：跨周期切换的差价和发点窗口都会变化，规则复杂，规划里也没有这个要求。

### D6. 降级：下期生效

- 平台用 **Stripe Subscription Schedule** 安排下期变更（实现中由"直接改价格 + `proration_behavior=none`"调整而来）：第 1 阶段保持当前价格到本期结束，第 2 阶段从下一期开始使用新价格，之后释放计划（`end_behavior=release`）。不补差也不退款。
  - 调整原因：直接修改订阅价格时，如果计费周期也变了（月付和年付互切），Stripe 会重置计费周期并立即开出账单，无法做到"下期生效"；用 Schedule 后降级和切换周期走同一条路径。
- 平台把新套餐记到 `pending_plan_id`，并记录 `stripe_schedule_id`；当期的 `plan_id` 和算力不变。下一张 `subscription_cycle` 账单的 `invoice.paid` 到达时，按账单上的价格切换 `plan_id` 并清空 `pending_plan_id`，再按新套餐发点。
- 下期生效前，用户可以撤销降级：释放 Schedule（订阅保持当前价格），并清空 `pending_plan_id`。升级或取消时如有未生效的 Schedule，先释放它。

### D7. 续费失败（无宽限期）与恢复

- 收到 `invoice.payment_failed`（续费账单）时，订阅改为 `suspended`，不发放新一期的算力。上一期的批次按原来的有效期自然过期。
- Stripe 后台的自动重试（Smart Retries）之后扣款成功的话，`invoice.paid` 到达，平台把订阅恢复为 `active` 并发放当期算力，流程和正常续费一样。
- Stripe 重试全部失败后取消订阅时，收到 `customer.subscription.deleted`，订阅改为 `expired`。
- 平台不做任何重试或宽限计时。重试次数和最终取消策略，在 Stripe 后台配置。

### D8. 取消与到期

- 用户在"我的订阅"页取消时，平台调用 Stripe 设置 `cancel_at_period_end=true`，订阅改为 `canceled`，当期权益和算力保留到期末。到期前可以撤销取消。
- 收到 `customer.subscription.deleted` 时，订阅改为 `expired`，并对该订阅所有还有余额的批次调用 `VoidLot`。正常情况下这些批次此时已经过期，这一步只是兜底。

### D9. 和现有一次性支付共用 Webhook

- 继续使用同一个端点和同一个签名密钥。先验签，然后按 `event.id` 在 `stripe_events` 中去重，再按事件类型分发：
  - `checkout.session.*` 且 `mode=payment`：走现有的一次性充值逻辑，不做改动；
  - `checkout.session.completed` 且 `mode=subscription`：把订阅和平台用户关联起来（通过 `client_reference_id` 找到平台的订阅申请记录）；
  - `invoice.paid`、`invoice.payment_failed`、`customer.subscription.updated`、`customer.subscription.deleted`：交给订阅服务处理。
- 处理失败时返回非 2xx，让 Stripe 重试；同一事件重复投递时，直接返回成功。

### D10. 用户端流程与 Customer Portal

- **价格页**：列出上架的套餐，用户可以切换 JPY 或 USD 查看价格。
- **订阅确认页**：在平台内展示金额、周期、自动续费、下次扣款日、解约方式（满足特商法"最终确认"的要求），用户确认后才跳转到 Stripe Checkout。
- **我的订阅**：显示当前档位、状态、下次扣款日、待生效的降级；提供升级、降级、取消、撤销按钮，都由平台调用 Stripe。"管理支付方式"跳转到 Stripe Customer Portal。
- **Customer Portal 配置**：只开放修改支付方式和查看账单，关闭套餐切换和取消。这样所有订阅变更都经过平台，确保升级补发等规则被执行。

### D11. 和账本的对接

只使用两个接口：`Grant(user, amount, source=subscription, expires_at, ref=grant_key)` 和 `VoidLot(lot_id)`。实现时 `add-credit-lots` 已经完成，所以订阅服务直接使用真实账本（`billing.GrantTx` 在订阅的同一个事务中入账），测试也跑在真实账本上，不再需要假实现。

### 实现说明（与原设计的差异）

1. **定时任务放在 API 进程**：年付按月发点、漏发核对、清理超时结账由 API 进程每小时运行一次（`cmd/api/main.go` 的 `startSubscriptionReconciler`），而不是放在 Worker。原因：Stripe 客户端和订阅服务都在 API 模块中，Worker 是独立的 Go 模块，放在 Worker 需要复制一份 Stripe 逻辑。账本过期任务仍在 Worker（D6 of add-credit-lots）。
2. **降级和切换周期改用 Subscription Schedule**（见 D6）。
3. **价格历史**（见 D2）。
4. **直接使用真实账本**（见 D11）。
5. **结账返回地址**：优先使用 `BASE_URL`；未配置时使用请求来源（Origin），取消后返回 `/app/plans`。

## Risks / Trade-offs

- [Webhook 丢失或长时间延迟，导致漏发点] → 定时任务（复用 D4 的每小时扫描）同时对账：生效中的订阅，如果当期还没有发点记录，就回查 Stripe 最新的已付账单并补发；后台订阅详情可以手动触发"重新同步"。
- [管理员填错 Stripe Price ID，或填了一次性付款的 Price] → 保存时调用 Stripe 校验币种、周期和循环计费类型，不符合就拒绝保存。
- [不处理退款和拒付，用户退款后还能继续用已发放的算力] → 已在 proposal 中接受；Stripe 的 `charge.dispute.created` 事件只记录到 `stripe_events` 并在后台标记，不做自动处理。
- [同一个用户在两个浏览器窗口重复下单] → 发起结账时，如果已有 `incomplete` 或生效中的订阅就拒绝；部分唯一索引兜底；Checkout Session 使用幂等键。
- [Stripe Customer 的币种在首次付款后就固定了，用户之后不能换币种订阅] → 价格页和确认页按用户已有的 Customer 币种限制可选币种，并给出提示。

## Migration Plan

1. 新增迁移（编号接在 `add-credit-lots` 之后）：建 `subscription_plans`、`subscription_plan_prices`、`subscriptions`、`subscription_grants`、`stripe_events` 五张表；`users` 增加 `stripe_customer_id`；附带 down 脚本；更新 `checksums.sha256`。
2. 在 Stripe 测试模式下：建好 Products 和 Prices（JPY 和 USD，月付和年付）；配置 Customer Portal；在 Webhook 端点上勾选新增的事件类型。
3. 后台录入套餐、Price ID 和每月算力数量。
4. 上线顺序：`add-credit-lots` 先上线 → 部署本变更 → 在 Stripe 测试模式下端到端验收 → 切换到正式密钥。
5. 回滚：订阅入口可以通过下架所有套餐关闭；迁移的 down 脚本删除表和字段。项目尚未上线，没有需要保留的生产数据。

## Open Questions

- Stripe 后台的自动重试次数和最终取消策略：属于 Stripe 后台配置，不影响平台的设计和任务。
