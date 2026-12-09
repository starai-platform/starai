# Design：算力批次与有效期

## Context

动机见 `proposal.md` 的 Why 部分。现状中影响设计的约束：

- **余额模型**：`wallets` 中一个用户只有一行，`compute_balance` 是余额，`frozen_compute` 是冻结额。`balance_freezes` 按 `(ref_type, ref_id)` 记录每笔冻结，状态为 `frozen`、`charged`、`released`。
- **并发控制**：所有资金操作都先 `SELECT ... FROM wallets WHERE user_id=$1 FOR UPDATE`，按用户串行。
- **冻结额可以调整**：`FreezeWithFinalize` 对同一个 ref 重复调用时，按差额追加或减少冻结。
- **结算可以超出冻结额**：`ChargeWithFinalize` 直接执行 `balance - actual`，不受冻结额限制，例如对话按 Token 计费时实际用量可能超过预估，余额理论上可以变成负数。
- **资金写入点分散**：除了 `services/api/internal/billing`，还有以下几处直接 `UPDATE wallets`：
  - `service/auth.go`：注册赠送
  - `service/payment.go`：支付到账
  - `service/wallet.go`：卡密、签到等
  - `service/gallery.go`：付费克隆，直接扣费，不经过冻结
  - `service/operational_guard.go`：终态任务的冻结兜底结算
  - `services/worker/cmd/worker/main.go` 的 `chargeBillingWithFinalize`：Worker 自己实现的结算
  - `services/worker/cmd/worker/workflow.go` 的 `chargeStepBilling`：工作流按步骤结算
- **api 和 worker 是两个独立的 Go module**（`github.com/starai/api`、`github.com/starai/worker`），Docker 构建上下文各自限定在本服务目录，目前没有共享 Go 代码的机制。
- 项目尚未上线，不需要存量迁移（见 proposal）。

## Goals / Non-Goals

**Goals：**
- 所有算力的增减都经过同一套批次逻辑。api 和 worker 不能各写一份。
- 冻结时就确定扣哪些批次的额度，任务执行期间批次过期或有并发任务都不会导致超扣。
- 现有调用方的语义保持不变：冻结额可调整、结算可超出冻结额、按 ref 幂等。

**Non-Goals：**
- 不改变算力精度（保持 `NUMERIC(18,6)`），也不改变算力单价。
- 不做批次之间的转移和合并，也不支持用户自选扣哪个批次。
- 不提供"收回"接口（见 proposal）。

## Decisions

### D1. 批次逻辑放在 PostgreSQL 函数中，api 和 worker 都调用这些函数

新增一组 PL/pgSQL 函数作为账本的唯一实现：`ledger_grant`、`ledger_freeze`、`ledger_settle`、`ledger_release`、`ledger_debit`、`ledger_expire_lot`、`ledger_void_lot`。它们都接收 `user_id` 和业务引用，在调用方已经开启的事务中执行。Go 侧只保留很薄的封装：api 的 `billing` 包和 worker 的结算函数改为调用这些 SQL 函数。

- **为什么**：api 和 worker 是两个 module，构建上下文互相隔离。现在 worker 已经复制了一份结算逻辑（`chargeBillingWithFinalize`），批次规则更复杂，再复制一份很容易出现两边不一致。放在数据库里，两边天然共用，并且和调用方的 `finalize(tx)` 在同一个事务中。
- **备选 1**：新建共享 Go module，api 和 worker 通过 `replace` 引用。这需要把两个服务的 Docker 构建上下文改到仓库根目录，影响部署脚本，可以以后再做。
- **备选 2**：worker 改为调用 API 来结算。这会增加服务间依赖和失败点，结算还会脱离 worker 的事务。
- **备选 3**：两边各写一份 Go 代码。规则重复，容易出现不一致，否决。

### D2. 数据模型

- **`credit_lots`（新表）**：`id`、`user_id`、`source`（subscription、package、signup_bonus、card、checkin、referral、admin、balance）、`amount`（入账数量）、`remaining`（可用数量，不含冻结）、`frozen`（被冻结的数量）、`expires_at`（为空表示永不过期）、`ref_type`、`ref_id`（关联业务单号）、`grant_key`（可空；非空时唯一，用于入账幂等，例如在线充值用 `order:<订单号>`、订阅用 `sub:<账单号>:m<月份>`）、`status`（active、expired、voided）、时间戳。
  - 实现说明：幂等键单独成列（`grant_key`），而不是 `source + ref_id` 联合唯一。原因是现有后台调整等入账的 `ref_id` 不唯一（例如都用用户 ID），联合唯一会误拦正常的重复调整。
- **`balance_freeze_allocations`（新表）**：`freeze_id`、`lot_id`、`amount`、`seq`。记录每笔冻结具体锁定了哪些批次的多少额度；`seq` 是动用顺序，退回时按它倒序处理。
- **`wallets.compute_balance` 和 `frozen_compute` 保留**，作为汇总缓存，由账本函数在同一个事务中维护，满足 `compute_balance = Σ(remaining + frozen)` 和 `frozen_compute = Σ frozen`（只统计 active 批次）。现有大量读余额的地方（钱包页、后台、运营看板）都不用改。账本一致性检查 `CountLedgerMismatches` 增加这两条等式的校验。
  - 备选：去掉汇总字段，每次读余额都实时求和。读取点太多，否决。
- **`wallet_transactions` 增加可空列 `lot_id`**：入账、过期、作废这类单批次流水直接记录批次；冻结结算类流水通过 allocations 表关联到批次。
- **`credit_lot_movements`（新表，实现中补充）**：批次级流水，记录每个批次的入账、补欠额、消耗、直接扣费、欠额、过期、作废和改投（含原批次和目标批次）。钱包流水 `wallet_transactions` 只记余额变化，批次去向在这里可查，满足 spec 中"改投须留流水"的要求。

实现中补充的账本函数（D1 的函数清单之外）：
- `ledger_settle_freeze` / `ledger_release_freeze`：按冻结记录 ID 结算或释放，供运营兜底任务（`operational_guard.go`）使用。
- `ledger_charge_from_freeze`：从冻结中分段扣费，供工作流逐步确认的分段结算（worker `chargeStepBilling`）使用。
- `ledger_close_lot`：过期和作废共用的实现（D6 中的 `ledger_expire_lot` / `ledger_void_lot` 即它的两种状态）。
- `ledger_adopt_legacy`：把直接写入 `wallets` / `balance_freezes` 的旧数据并入通用余额批次（见 Migration Plan）。

### D3. 扣点顺序

冻结和直接扣费时，按以下顺序从 active 批次中取 `remaining > 0` 的额度：

1. `source = subscription` 的批次（包括升级补发），按 `expires_at` 升序；
2. 其他有到期时间的批次，按 `expires_at` 升序；
3. 永不过期的批次（`expires_at IS NULL`）最后扣；
4. 同一档内按 `id` 升序。

### D4. 冻结、调整、结算、退回

- **冻结**：按 D3 的顺序分配额度。被选中批次的 `remaining` 转入 `frozen`，并写入 allocations 记录。所有可用额度加起来不够时，返回 `ErrInsufficientBalance`，行为和现在一致。
- **追加冻结**（重复冻结且差额为正）：按 D3 继续分配，`seq` 接着上一次往后编号。
- **减少冻结**（差额为负）、**结算时多冻的部分**、**释放**：按 `seq` 倒序退回，即**最后动用的先退**，额度从批次的 `frozen` 回到 `remaining`。
- **结算**：实际扣费 = `actual`。如果 `actual` 不超过冻结额，先按上一条规则退回多冻的部分，剩下的冻结额从各批次的 `frozen` 中扣掉。
- **结算超出冻结额**：超出部分按 D3 从其他可用批次中直接扣除。如果还不够，差额记入该用户"通用余额"批次（见 D5），这个批次的 `remaining` 允许为负，表示欠额。这样保留了现在"可以扣成负数"的语义，同时欠额只出现在一个固定的地方。
- **直接扣费**（例如付费克隆，不经过冻结）：调用 `ledger_debit`，按 D3 扣除，余额不足时报错。

### D5. 退回时原批次已过期或已作废

退回的额度不再放回原批次，按以下规则改投：

1. 用户有**生效中的订阅批次**（`source = subscription`、active、未过期）时，退回到其中 `expires_at` 最晚的一个，也就是当期算力。
2. 没有订阅时，退回到该用户的**通用余额批次**：`source = balance`，永不过期，每个用户最多一个，不存在就新建。

改投时写一条流水，记录原批次和目标批次。通用余额批次同时用于 D4 中的欠额，以及后台调整中"不设有效期"的入账。新的入账发生时，如果通用余额批次是负数，先用新入账的额度补平欠额，剩下的再生成新批次。

### D6. 过期与作废

- **过期任务**：放在 worker 的 asynq 定时调度器里（`services/worker/cmd/worker/periodic.go`），每 5 分钟扫描 `expires_at <= now()` 的 active 批次，逐个调用 `ledger_close_lot(..., 'expired', ...)`：把 `remaining` 清零并写一条过期流水，状态改为 expired。被冻结的部分（`frozen`）不动，等对应任务结算或释放时按 D5 改投。这个调度器后续也给订阅的按月发点使用。
- **作废**：`ledger_void_lot`，供订阅当期结束时调用，处理方式和过期相同，状态改为 voided。
- 冻结时会顺带跳过已经到期但还没被扫描到的批次，避免依赖定时任务是否及时。

### D7. 入账的默认有效期

注册赠送、卡密、签到、推荐奖励（算力账户）、充值包的有效天数由 `system_configs` 配置，默认值为：注册赠送 30 天、充值包 180 天，其余永不过期。后台调整时可以填写有效期，不填就记入通用余额批次。

## Risks / Trade-offs

- [业务逻辑放在 PL/pgSQL 里，团队不熟悉，也不好调试] → 函数尽量小且只做一件事；在 Go 中写集成测试，覆盖每个函数的正常路径和边界情况：并发冻结、过期后退回、超额结算、重复入账；迁移脚本中附带函数说明。
- [每次冻结和结算要多读写几行，性能变差] → 每个用户的 active 批次通常只有个位数；在 `credit_lots(user_id, status, expires_at)` 上建索引；仍然沿用按用户行锁串行，不引入新的锁。
- [漏改某个直接写 `wallets` 的地方，导致汇总值和批次对不上] → Context 中已经列出全部写入点；改造完成后用 `git grep "UPDATE wallets"` 确认只剩账本函数；`CountLedgerMismatches` 加上批次等式校验，并接入运营看板。
- [通用余额批次出现负数（欠额）时，用户看到的总余额可能比各批次之和更难理解] → 钱包页单独显示"待抵扣"金额，不和正数批次混在一起。

## Migration Plan

1. 新增迁移（编号从 156 起）：建 `credit_lots`、`balance_freeze_allocations` 两张表；`wallet_transactions` 增加 `lot_id`；创建账本函数；更新 `checksums.sha256`。
2. 现有余额（实现中调整）：迁移最后对所有有余额或有冻结的钱包调用 `ledger_adopt_legacy`，把余额并入该用户的通用余额批次（永不过期），未结算的冻结由通用余额批次承担。这样开发库、测试库和已有测试夹具都直接满足账本等式，**测试环境不再需要清零或重置余额**。它不是正式的存量迁移设计：现有余额统一视为永不过期，不区分原来的来源。
3. 按 Context 中列出的写入点，逐个改为调用账本函数，并同步改造 worker 的两个结算函数。
4. 回滚：迁移的 down 脚本删除函数、表和列，代码回退到上一个版本。项目尚未上线，没有需要保留的生产数据。

## Open Questions

- 签到、卡密、推荐奖励的默认有效期（D7 中暂定永不过期）：只是配置值，可以上线前再定，不影响设计和任务拆分。
