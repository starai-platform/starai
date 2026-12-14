# Design：代理分成

## Context

- 需求背景见 proposal.md，行为约定见 `specs/partner-program`、`specs/partner-commission`。
- 现有推荐：`users.referral_code`（6 位数字）、`users.referrer_id`，`AuthService.ResolveReferrer` 解析，无效码会让注册失败；奖励在 `billing.AwardReferralOnRecharge` 中按会员等级发放，只对充值生效。本变更不改这些代码的行为。
- 注册入口有三个，都会解析 `referral_code`：`AuthService.Register`、`EmailOTPService.VerifyAndLogin`（新用户分支）、`OAuthService.loginOrRegister`（码放在 OAuth state 的 `provider|code` 中）。
- 付款入账有三条路径：真实支付统一走 `PaymentService.completeOrder`（Stripe、PayPal、通用回调），开发环境的模拟充值走 `createMockOrder`，模拟套餐走 `createPlanOrderWithConfig(mock=true)`。三处都在一个数据库事务内把订单置为 paid。
- 订单表 `orders` 有 `order_type`（recharge、套餐购买、升级）、`amount`、`currency`、`paid_at`。平台目前没有退款流程，也没有优惠券。
- 已有基础设施：`system_configs` 键值配置、`admin_operation_logs` 操作日志、`notifications` 站内通知、`cmd/api/main.go` 中的 ticker 调度、`superAdminOnly` 写权限。
- 迁移编号：`feature_tier_entitlements` 分支占用了 159，本变更从 160 开始；`infra/migrations/checksums.sha256` 由 `scripts/verify-migrations.js` 校验，新增迁移时要同步更新。
- 代码中 `agent` 指 AI 智能体，代理统一命名为 `partner`。

## Goals / Non-Goals

**Goals:**
- 分成在付款入账的同一事务里生成，订单入账成功就一定有分成，重复回调不会重复生成。
- 结算任务可以重复运行、多实例并发运行，结果不变。
- 对现有推荐、充值、套餐代码只做最小的挂钩改动。

**Non-Goals:**
- 不做提现、费率和税的计算、支付渠道退款回调、多币种折算。
- 不重构现有推荐体系，不把推荐和代理合并成一套模型。

## Decisions

### 1. 数据模型（迁移 160_partner_program）

| 表 | 主要字段 | 说明 |
|---|---|---|
| `partners` | `id`, `public_id`, `level`(1/2), `parent_id`, `user_id`(可空，唯一), `name`, `rate_bp`, `status`(active/stopped), `stop_type`(normal/violation), `stopped_at`, `created_at` | 代理身份。比例用万分比整数（12.5% = 1250）。`user_id` 唯一且停用后保留，以此保证“一个账号一生只绑定一次” |
| `partner_codes` | `id`, `partner_id`, `code`(大写，唯一), `label`, `status`, `created_at` | 推广码 |
| `partner_invites` | `id`, `partner_id`, `token_hash`, `status`(active/used/revoked), `used_by`, `used_at` | 二级代理的绑定邀请；只存 token 的哈希 |
| `partner_attributions` | `user_id`(主键), `partner_id`, `code_id`, `source`(signup/backfill), `signup_ip`, `flagged`, `created_at` | 用户归属，一人一行，不提供修改接口 |
| `partner_commissions` | `id`, `order_no`, `user_id`, `partner_id`, `share_level`, `order_type`, `order_amount`, `currency`, `base_amount`, `rate_bp`, `amount`, `refunded_amount`, `channel_fee`, `tax`, `withholding`, `status`(pending/settled/cancelled), `statement_id`, `earned_at` | 每个订单每个受益代理一行，唯一 `(order_no, partner_id)`。费、税、代扣字段默认 0 |
| `partner_order_refunds` | `id`, `order_no`, `amount`, `admin_id`, `note`, `created_at` | 管理员登记的退款，用于累计不超过订单金额 |
| `partner_adjustments` | `id`, `partner_id`, `kind`(clawback/manual), `amount`(带符号), `order_no`, `reason`, `admin_id`, `statement_id`, `created_at` | 已结算后的扣回、手工调账 |
| `partner_statements` | `id`, `partner_id`, `period`(月初日期), `commission_total`, `clawback_total`, `adjustment_total`, `settle_amount`, `status`(pending_approval/posted/withheld), `posted_at`, `posted_by` | 唯一 `(partner_id, period)` |
| `partner_balances` / `partner_balance_transactions` | 余额；流水（`amount`, `balance_after`, `statement_id`） | 独立于 `wallets` |
| `partner_rate_changes` | `partner_id`, `old_bp`, `new_bp`, `actor_kind`(admin/partner/system), `actor_id`, `created_at` | 比例变更记录 |

金额统一 `NUMERIC(18,2)`。配置写入 `system_configs`：`partner_default_rate_bp`（默认 3000）、`partner_settlement_day`（默认 1）、`partner_statement_requires_approval`（默认 false）。

备选：把分成写进现有 `referral_rewards`、余额写进 `wallets.cash_balance`。否决，因为业务要求余额独立，而且两级、终身、冲减、对账单都和现有表的唯一约束（每个订单只奖励一次推荐人）冲突。

### 2. 注册码解析

新增 `PartnerService.ResolveSignupCode(code)`：去空格、转大写；`^\d{6}$` 交给现有 `ResolveReferrer`；符合推广码格式的查 `partner_codes`（码和代理都必须 active）；其余视为无效，沿用现有“推荐码无效”的报错。三个注册入口都改为先调用它，再在创建用户的同一事务里插入 `partner_attributions`。客户端 IP 通过 context 传入（handler 层设置），避免修改三处函数签名；OAuth 回调时取回调请求的 IP。

前端 `LoginModal` 的输入框改为允许字母和数字、最长 16 位、转大写；URL 参数仍用 `referral_code`。只对推广码额外存入 localStorage（30 天），用户从推广链接进来后在站内跳转再注册时也能带上；普通推荐码保持原行为。

### 3. 分成生成挂钩

新增 `PartnerService.RecordOrderCommissionTx(ctx, tx, order)`，在三条入账路径把订单置为 paid 的同一事务内调用（completeOrder 只在 pending/expired → paid 时调用，AlreadyPaid 分支不调用）。逻辑：

1. 查 `partner_attributions`，没有则返回。
2. 币种不是 USD 时记日志返回。
3. 读取受益代理和其一级代理当前的 `rate_bp`、状态：一级违规停用则不生成；二级违规停用则二级份额为 0，一级份额仍为 `总额 − 按二级比例算的份额`。
4. 按 spec 的规则四舍五入（`shopspring/decimal` 或整数分计算，避免 float），金额为 0 的份额不写行。
5. `INSERT ... ON CONFLICT (order_no, partner_id) DO NOTHING`。

备选：像 `AwardReferralOnRecharge` 一样在事务提交后补发，并靠对账任务补偿。否决，因为同一事务更简单，也不需要补偿任务。

### 4. 退款冲减

管理员登记退款时（单个事务，锁住订单的分成行）：按 `退款金额 / 订单金额` 计算每份的冲减额（四舍五入到分，最后一次退款把剩余部分冲完，避免累计误差）。`pending` 的行增加 `refunded_amount`，减到 0 时状态为 `cancelled`；`settled` 的行生成 `partner_adjustments(kind=clawback)` 负数记录。

### 5. 结算任务

`startPartnerSettlementScheduler` 每 10 分钟运行一次 `PartnerService.RunSettlement(now)`：

- 当 `now` 的 UTC 日期 ≥ 结算日时，`period` = 上个月；否则不处理。
- 对每个有待结算项的代理，在单独的事务里：先 `SELECT ... FOR UPDATE` 锁住该代理行（并发的结算会排队），若该代理该 `period` 已有对账单就跳过；否则汇总 `pending` 且 `earned_at < 本月 1 日 00:00 UTC` 的分成（取 `amount − refunded_amount`）和 `statement_id IS NULL` 的调整，插入对账单（唯一约束兜底），回写 `statement_id`，分成改为 `settled`。
- 不需要确认时同一事务内入账（更新余额、写流水，状态 posted）；需要确认时状态 `pending_approval`，管理员确认时再入账。违规停用的代理对账单状态为 `withheld`，不入账。
- 服务停机错过结算日时，下次运行会补上；当月 1 日到结算日之间产生的分成因 `earned_at` 条件留到下一期。

### 6. 停用

停用在一个事务内完成：更新状态、停用全部推广码、撤销邀请；违规停用时取消该代理 `pending` 的分成，一级代理违规时级联停用名下二级代理。冻结余额由 `stop_type = violation` 表示，本期没有提现，冻结只影响以后的提现功能。

### 7. 接口与权限

- 用户端 `/api/partner/*`：`GET me`（身份、级别、比例；二级代理不返回一级比例）、码的增删改、二级代理的增删改和重新生成邀请（仅一级）、`GET stats`、`GET users`（脱敏）、`GET commissions`、`GET statements`、`GET statements/:id`、`GET balance`、`POST invites/accept`、`GET/POST backfill`。每个接口都在服务层校验“请求者是这个代理，或是它的一级代理”。停用的代理只允许 GET。
- 管理端 `/admin/api/partners*`：列表、开通、详情、改比例、停用、调账、归属列表（含异常标记）；`/admin/api/partner-commissions`（列表、登记退款）、`/admin/api/partner-statements`（列表、详情、确认、CSV 导出）；配置走现有 system-config 页面。写操作加 `superAdminOnly`，并写 `admin_operation_logs`。

### 8. 前端

- web：`/app/partner`（概览、推广码、二级代理（仅一级）、用户、对账单、余额流水）、`/app/partner/join?token=`、设置页的补填推广码卡片（仅在可补填时显示）。用户菜单只对代理显示“推广中心”。二维码用前端库生成。
- admin：代理列表和详情、分成明细（含登记退款）、对账单，菜单新增“代理管理”分组。

### 9. 异常标记

插入归属时，同一事务内统计同一 `code_id`、同一 `signup_ip` 在 24 小时内的归属数，超过 3 时把这些行的 `flagged` 置为 true。

## Risks / Trade-offs

- [迁移编号] 本变更用 160，159 被权益分级分支占用。项目的迁移工具（`cmd/migrate`）按文件名逐个应用未执行过的迁移，不要求编号连续，两个分支的合并和部署顺序不受影响 → 合并时只需确认 `checksums.sha256` 两边的条目都保留。
- [退款依赖人工登记] 运营在支付渠道退款后忘记登记，会多发分成 → 管理端订单详情显示分成状态；提供结算日配置，留出登记窗口；以后接入渠道退款回调。
- [终身分成的长期成本] → 报表显示每个代理累计收入和累计分成，便于重新谈比例。
- [异常标记规则简单] IP 可以绕过 → 只做提示，最终靠违规停用处理。
- [IP 取值] 部署在反向代理后，要取 `X-Forwarded-For` → 沿用 gin 现有的 `ClientIP()` 配置。
- [比例下调时自动改二级比例] 一级代理可能不知情 → 发站内通知并记录比例变更。

## Migration Plan

1. 新增迁移 160 并更新 checksums；down 迁移删除新表和新配置键。现有表不改结构，回滚不影响现有数据。
2. 后端、前端一起发布。新功能没有代理时不产生任何数据，对现有用户无影响。
3. 上线后由管理员开通第一批一级代理。

## Open Questions

- 二级代理违规停用后其份额归平台（按 spec 实现）；如果业务方以后改为归一级代理，只需改分成计算中的一个分支。
