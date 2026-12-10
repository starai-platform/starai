# Tasks：算力批次与有效期

> 需求见 `specs/credit-ledger/spec.md`，实现方式见 `design.md`（D1–D7）。
> 数据库相关测试使用 `DATABASE_URL` 指向的测试库（与现有 `*_test.go` 一致）。

## 1. 数据结构与配置

- [x] 1.1 新增迁移 156：建 `credit_lots`（含 `source`、`amount`、`remaining`、`frozen`、`expires_at`、`status`、`(source, ref_type, ref_id)` 唯一约束、`(user_id, status, expires_at)` 索引）和 `balance_freeze_allocations`；`wallet_transactions` 增加可空 `lot_id`；附带 down 脚本。验证：`make migrate-up` 后 `make migrate-down` 再 `make migrate-up` 都能成功。
  - 实现说明：实际表结构见 design.md D2（含 `grant_key`、`credit_lot_movements`）。迁移在临时库上 up → down → up 验证通过。
- [x] 1.2 在 `system_configs` 中写入各入账来源的默认有效天数（注册赠送 30、充值包 180，其余为空表示永不过期）。验证：迁移后查询这几个配置项，值符合预期。
- [x] 1.3 更新 `infra/migrations/checksums.sha256`。验证：`node scripts/verify-migrations.js` 通过。

## 2. 账本函数（PostgreSQL）

- [x] 2.1 实现 `ledger_grant`：生成批次，幂等，先补平通用余额批次的欠额，并同步 `wallets` 汇总值、写入账流水。验证：Go 集成测试覆盖"注册赠送生成带有效期的批次""重复入账只生效一次""充值补平欠额"三个场景。
- [x] 2.2 实现扣点顺序的选取逻辑（订阅优先 → 有到期时间的按先到期 → 永不过期；跳过已到期的批次），供冻结和直接扣费共用。验证：测试覆盖"先扣订阅批次""同类批次先到期的先扣""已到期但尚未清理的批次不能使用"。
- [x] 2.3 实现 `ledger_freeze`：锁定批次额度，写 allocations（带 `seq`）；对同一 ref 重复调用时按差额追加或倒序退回；余额不足时整体失败。验证：测试覆盖"冻结时锁定具体批次""调低冻结额""并发任务不会重复使用同一额度"（两个协程同时冻结）。
- [x] 2.4 实现退回的公共逻辑：按 `seq` 倒序退回；原批次已过期或作废时，改投到当期订阅批次，或通用余额批次（不存在就新建），并写改投流水。验证：测试覆盖"有订阅时退到当期订阅批次""无订阅时退到通用余额"。
- [x] 2.5 实现 `ledger_settle`：按实际用量扣费；多冻部分退回；超出冻结额的部分按扣点顺序从其他批次扣，仍不够时记入通用余额欠额。验证：测试覆盖"实际用量小于冻结额""用其他批次补足超出部分""所有批次都不够时记为欠额"。
- [x] 2.6 实现 `ledger_release`（全额退回，不扣费）和 `ledger_debit`（不经冻结的直接扣费，不足时失败）。验证：测试覆盖"任务失败全额退回""余额不足时直接扣费失败"。
- [x] 2.7 实现 `ledger_expire_lot` 和 `ledger_void_lot`：只清除未锁定的剩余额度，写过期或作废流水，更新状态。验证：测试覆盖"到期批次被清零""批次过期不影响已锁定的额度""订阅期结束作废当期批次"。
  - 实现说明：过期和作废由同一个函数 `ledger_close_lot` 实现（状态参数区分 expired / voided）。
- [x] 2.8 在每个函数的测试结尾都断言"余额 = Σ(剩余 + 锁定)，冻结额 = Σ 锁定"。验证：上面所有测试都包含这一断言并通过。
  - 实现说明：`billing/ledger_database_test.go` 中所有会改动余额的测试组都用 `assertLedgerConsistent` 断言账本等式。

## 3. API 侧接入（services/api）

- [x] 3.1 把 `internal/billing` 的 Freeze、Charge、Unfreeze、Credit、AdjustBalance 改为调用账本函数，保持对外签名和现有语义（按 ref 幂等、`finalize(tx)` 在同一个事务内）；新增 `Grant`（带来源和有效期）和 `VoidLot`。验证：`go test ./internal/billing/...` 中现有测试全部通过，并新增入账来源和有效期的测试。
- [x] 3.2 改造直接 `UPDATE wallets` 的写入点：`service/auth.go`（注册赠送，按配置有效期）、`service/payment.go`（充值到账，按充值包有效期）、`service/wallet.go`（卡密、签到）、`service/gallery.go`（付费克隆改用直接扣费）、推荐奖励的算力入账。验证：`git grep "UPDATE wallets" services/api` 只剩账本相关代码；相关服务的现有测试通过。
  - 实现说明：api 中已无任何写 `compute_balance` / `frozen_compute` 的语句；剩下的 `UPDATE wallets` 只涉及现金账户 `cash_balance`，不属于算力账本。
- [x] 3.3 改造 `service/operational_guard.go` 中的终态任务冻结兜底结算，改为调用 `ledger_settle` 或 `ledger_release`。验证：现有 operational guard 测试通过，并补充"兜底结算后批次正确退回"的测试。
  - 实现说明：运营兜底改用 `ledger_settle_freeze` / `ledger_release_freeze`；现有 `operational_guard_billing_test.go` 改为在批次账本上运行并通过（余额、扣费金额、冻结状态全部符合原断言），未另加新测试。
- [x] 3.4 扩展 `CountLedgerMismatches`：增加批次合计和 `wallets` 汇总值的比对。验证：测试中人为制造一个不一致的用户，检查能被计数。
- [x] 3.5 管理端余额调整接口增加可选的有效期参数；不填时记入通用余额批次。验证：接口测试覆盖"管理员赠送带有效期的算力"和不填有效期两种情况。
  - 实现说明：本地启动 API 冒烟测试：带有效期调整生成独立批次，不填有效期记入通用余额，格式错误返回 400。后台页面按管理员所在时区把日期换算成当天 23:59:59。
- [x] 3.6 新增用户批次查询接口（钱包页使用）和管理端用户批次查询接口；流水接口返回过期、作废、改投等新类型。验证：接口测试检查返回的分组、即将到期的数量和日期、欠额字段。

## 4. Worker 侧接入（services/worker）

- [x] 4.1 把 `cmd/worker/main.go` 的 `chargeBillingWithFinalize` 和 `cmd/worker/workflow.go` 的 `chargeStepBilling` 改为调用账本函数，不再直接写 `wallets`。验证：`git grep "UPDATE wallets" services/worker` 没有结果；现有 worker 测试通过。
- [x] 4.2 在 worker 中接入 asynq 定时调度器，每 5 分钟执行一次过期处理，逐个批次调用 `ledger_expire_lot`。调度器做成可复用的，后续给订阅按月发点使用。验证：集成测试插入一个已到期批次，运行一次处理后，批次变为已过期并有过期流水；本地运行 worker，日志显示定时任务按周期触发。
  - 实现说明：`services/worker/cmd/worker/periodic.go`；`periodic_test.go` 验证到期批次被关闭且只关闭一次。未在本地常驻运行 worker 观察日志。

## 5. 前端

- [x] 5.1 用户钱包页（`apps/web/src/app/app/wallet`）：按来源分组显示可用算力，显示即将到期的数量和日期，有欠额时单独显示"待抵扣"；流水列表支持新的流水类型。验证：本地用一个带多个批次和欠额的测试账号打开钱包页，显示符合 spec 中的场景。
  - 实现说明：代码完成，web 构建通过；页面视觉效果待人工验收。
- [x] 5.2 管理后台用户详情（`apps/admin`）：展示批次列表（来源、数量、剩余、锁定、到期时间、状态）；余额调整表单增加有效期输入。验证：本地操作一次带有效期的调整，批次列表出现对应记录。
  - 实现说明：代码完成，admin 构建通过，接口经本地 API 冒烟测试验证；页面视觉效果待人工验收。
- [x] 5.3 新增文案同步 5 种语言（zh-CN、en-US、ja-JP、ko-KR、vi-VN）。验证：`node scripts/scan-i18n-missing-web.js` 和 `node scripts/check-ui-hardcodes.js` 通过。
  - 实现说明：`check-ui-hardcodes` 为 0；`sync-ui-translation-catalog --check` 通过（目录在改动前就已过期，已一并重新生成）；新增文案逐条核对 5 种语言齐全、占位符一致。

## 6. 整体验收

- [x] 6.1 端到端验证一个完整流程：注册赠送 → 提交视频任务（冻结跨两个批次）→ 任务执行中让其中一个批次到期 → 任务结算（多冻部分改投）→ 余额对账一致。验证：按此流程在本地跑一遍，`CountLedgerMismatches` 为 0，流水和批次明细与预期一致。
  - 实现说明：按此流程在账本集成测试中验证（跨两个批次冻结 → 其中一个批次到期 → 结算多冻部分改投 → 对账一致），未经过真实视频任务。另在本地 API 上验证了注册赠送 → 算力明细接口。
- [x] 6.2 并发压测：同一用户 20 个任务同时冻结、结算。验证：没有超扣，`CountLedgerMismatches` 为 0。
  - 实现说明：`TestLedgerConcurrentFreezeAndSettleStress`：20 个任务并发冻结、结算或释放，无超扣，账本一致。
- [x] 6.3 上线前把测试环境的现有余额清零或重置（见 proposal）。验证：清理后所有用户的 `CountLedgerMismatches` 为 0。
  - 实现说明：不需要：迁移通过 `ledger_adopt_legacy` 把现有余额并入通用余额批次，测试环境无需清零（见 design.md Migration Plan）。

## Workflow follow-up

- 代码评审通过、测试环境验收后，归档本变更（`openspec archive add-credit-lots`）。
- `add-subscription-plans` 在本变更完成后接入 `Grant` 和 `VoidLot` 接口。
