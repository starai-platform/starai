# Tasks：订阅套餐

> 需求见 `specs/subscription-billing/spec.md`，实现方式见 `design.md`（D1–D11）。
> 依赖 `add-credit-lots` 的 `Grant` 和 `VoidLot` 以及 worker 定时调度器；在它完成之前，用 Go 接口加假实现开发和测试（任务 2.1）。
> Stripe 相关测试用 `stripeAPIBase` 指向本地模拟服务，Webhook 测试用测试密钥签名。

## 1. 数据结构

- [ ] 1.1 新增迁移（编号接在 `add-credit-lots` 之后）：建 `subscription_plans`、`subscription_plan_prices`、`subscriptions`（部分唯一索引保证每个用户最多一个未结束的订阅）、`subscription_grants`（`grant_key` 唯一）、`stripe_events`（`event_id` 唯一）五张表；`users` 增加 `stripe_customer_id`；附带 down 脚本。验证：`make migrate-up`、`make migrate-down`、再 `make migrate-up` 都成功。
- [ ] 1.2 更新 `infra/migrations/checksums.sha256`。验证：`node scripts/verify-migrations.js` 通过。

## 2. 订阅服务核心（services/api）

- [ ] 2.1 定义账本依赖接口（`Grant`、`VoidLot`）和测试用的假实现，记录每次调用。验证：假实现的单元测试能断言调用参数和幂等行为。
- [ ] 2.2 实现套餐管理服务：增删改查、上下架；保存时调用 Stripe 校验 Price（存在、币种、周期、循环计费）并读回金额。验证：测试覆盖"填了一次性付款的价格被拒绝""下架的套餐不能被新购买""修改每月算力只影响之后的发放"。
- [ ] 2.3 实现 Stripe Customer 的创建和复用（`users.stripe_customer_id`），以及按 Customer 已有币种限制可选币种。验证：测试覆盖首次创建、再次复用、"已用日元付款的用户只能选日元"。
- [ ] 2.4 实现发起订阅结账：校验每个用户最多一个订阅，创建 `incomplete` 记录，调用 Checkout Session（`mode=subscription`，带幂等键和 `client_reference_id`）。验证：测试覆盖"已有订阅时不能重复购买"，以及并发两次请求只创建一个订阅。
- [ ] 2.5 实现"回查 Stripe 最新订阅状态并更新本地记录"的同步函数（状态、周期、`cancel_at_period_end`、`pending_plan_id` 的切换）。验证：用模拟服务返回各种状态，检查本地记录正确，乱序调用结果仍正确。
- [ ] 2.6 实现发点逻辑：月付按周期、年付按月窗口（月底对齐）、`grant_key` 幂等、停用或已结束时不发。验证：测试覆盖"月付首次订阅""月付续费""年付第 2 个月自动发放"（含 1-31 开始的月底对齐）、"已结束的年付订阅不再发放""重复通知不重复发放"。
- [ ] 2.7 实现升级：调用 Stripe 更新价格（`always_invoice` + `pending_if_incomplete`），在 `subscription_update` 账单已付后切换套餐并补发差额。验证：测试覆盖"月付 Basic 升级到 Standard""差价扣款失败"，以及差额小于等于 0 时不补发。
- [ ] 2.8 实现降级和月付、年付切换：调用 Stripe 更新价格（`proration_behavior=none`），记录 `pending_plan_id`，下一期账单已付时生效，支持撤销。验证：测试覆盖"Pro 降级到 Basic""撤销降级"，以及月付切年付在下一期生效、不补发。
- [ ] 2.9 实现取消和撤销取消（`cancel_at_period_end`），以及订阅结束时对剩余批次调用 `VoidLot`。验证：测试覆盖"取消后当期仍可使用""到期前撤销取消"，结束时 `VoidLot` 被调用。

## 3. Webhook（services/api）

- [ ] 3.1 改造 Stripe Webhook 入口：验签 → 按 `event.id` 写入 `stripe_events` 去重 → 按类型分发；`mode=payment` 的结账事件继续走现有充值逻辑。验证：现有一次性充值的 Webhook 测试全部通过；同一事件投递两次，第二次直接返回成功且没有副作用。
- [ ] 3.2 处理 `checkout.session.completed`（`mode=subscription`）：关联平台订阅和 Stripe 订阅 ID。验证：测试中结账完成但账单未付时，订阅不是生效中，也没有发点（"款项未确认时不发放"）。
- [ ] 3.3 处理 `invoice.paid`，按 `billing_reason` 分别执行首次发点、续费发点、升级补发；如果订阅是已停用，恢复为生效中。验证：测试覆盖"重试成功后恢复"，以及三种 `billing_reason` 的分支。
- [ ] 3.4 处理 `invoice.payment_failed`（停用）、`customer.subscription.updated`（同步）、`customer.subscription.deleted`（结束并作废批次）、`charge.dispute.created`（只做标记）。验证：测试覆盖"续费失败后停用""收到拒付通知"，以及订阅结束的流程。
- [ ] 3.5 处理失败时返回非 2xx，让 Stripe 重试；记录处理结果到 `stripe_events`。验证：测试中让账本假实现报错，Webhook 返回 500，`stripe_events` 记录失败原因；重新投递后处理成功。

## 4. 定时任务（services/worker）

- [ ] 4.1 在 `add-credit-lots` 的调度器上新增每小时任务：发放年付订阅已开始但未发放的月窗口；核对生效中但当期没有发放记录的订阅，回查 Stripe 后补发。验证：集成测试中构造一个到期未发的年付窗口和一个漏发的月付订阅，运行一次后两者都发放且只发一次（"通知丢失后自动补发"）。

## 5. 接口（services/api）

- [ ] 5.1 用户端接口：套餐列表（按币种）、发起结账、我的订阅（含发放记录、待生效变更）、升级、降级、撤销降级、取消、撤销取消、获取 Customer Portal 链接。验证：handler 测试覆盖每个接口的成功和主要失败情况（未登录、无订阅、套餐已下架）。
- [ ] 5.2 管理端接口：套餐增删改查、订阅列表和详情（含发放记录、事件记录、拒付标记）、手动重新同步。验证：handler 测试覆盖"手动同步补发遗漏"，以及重复点击不会重复发放。

## 6. 前端

- [ ] 6.1 价格页（`apps/web`）：展示上架套餐、JPY 和 USD 切换、按已有币种限制选项。验证：本地分别用新用户和已用日元付款的用户打开，显示符合 spec 中的场景。
- [ ] 6.2 订阅确认页：展示金额、周期、自动续费说明、下次扣款日、每月算力、解约方式；确认后跳转 Stripe Checkout，返回或关闭不付款。验证：本地用 Stripe 测试模式走一遍，确认页内容完整；取消返回后没有生效中的订阅。
- [ ] 6.3 我的订阅页：状态、下次扣款、待生效变更、发放记录；升级、降级、取消、撤销按钮；管理支付方式跳转 Customer Portal。验证：本地用 Stripe 测试模式分别完成升级、降级、取消和撤销，页面状态正确。
- [ ] 6.4 管理后台（`apps/admin`）：套餐配置页（含每月算力、各币种 Price ID 和校验结果）、订阅列表和详情页（发放记录、事件记录、拒付标记、重新同步按钮）。验证：本地录入一个月付套餐并保存，校验通过并显示金额；在订阅详情页点击重新同步，显示结果。
- [ ] 6.5 新增文案同步 5 种语言（以日文为主）。验证：`node scripts/scan-i18n-missing-web.js` 和 `node scripts/check-ui-hardcodes.js` 通过。

## 7. 整体验收（需要 add-credit-lots 已完成）

- [ ] 7.1 把账本假实现替换为真实的 `Grant` 和 `VoidLot`。验证：第 2、3、4 组的测试改用真实账本后全部通过，`CountLedgerMismatches` 为 0。
- [ ] 7.2 在 Stripe 测试模式下用测试时钟（Test Clocks）端到端验证：月付订阅 → 续费 → 升级 → 降级 → 续费失败停用 → 重试恢复 → 取消 → 到期；以及年付订阅推进 3 个月。验证：每一步的订阅状态、发放记录、用户批次和余额都与 spec 一致。
- [ ] 7.3 编写 Stripe 后台配置说明（Products 和 Prices 的建法与税务设置、Webhook 需要勾选的事件、Customer Portal 只开放支付方式和账单、自动重试策略），放在 `docs/payment-stripe-paypal.md`。验证：另一位同事按文档在新的 Stripe 测试账号中完成配置并跑通 7.2。

## Workflow follow-up

- 在 `add-credit-lots` 上线之后部署；测试环境验收通过后切换到 Stripe 正式密钥。
- 代码评审和验收通过后，归档本变更（`openspec archive add-subscription-plans`）。
