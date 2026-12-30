# 修复记录：BUG-01 / BUG-02（QA1215A）

日期：2026-12-15  
分支：`feature_agent_program`  
来源：外部验收报告 `report.md`（QA1215A）

## BUG-01 退款与月结并发多入账

- **现象**：订单 100、退款 40 后应得净分成 18，并发结算后可能入账 30 且无 clawback。
- **根因**：`settlePartner` 在汇总 `amount - refunded_amount` 时未锁定 pending 佣金行，`RegisterRefund` 可在汇总之后、置 `settled` 之前改写冲减。
- **修复**：结算事务内先对 pending 佣金与未入账单调账 `ORDER BY id FOR UPDATE`，再汇总并出账（`partner_settlement.go`）。
- **验证**：`TestSettlementConcurrentWithRefund`（8 次交错）经济头寸恒为 18.00（余额 + 未入账 clawback + 仍 pending 净额）。

## BUG-02 一级违规停用漏已正常停用的二级

- **现象**：二级已正常停用后，一级再违规停用，二级仍为 `normal`、pending 未取消、可结算入账。
- **根因**：`StopPartner` 级联仅 `status='active'` 的下级。
- **修复**：一级 **violation** 停用时级联 `parent_id` 下**全部**下级（含已停用），统一改为 `violation` 并取消其 pending（`partner.go`）。正常停用仍只级联启用中的下级。
- **验证**：`TestPartnerViolationCoversPreviouslyNormalStoppedSub`。

## 本地测试

```text
PARTNER_TEST_DATABASE_URL=postgres://starai:starai@localhost:5432/starai_partner_test?sslmode=disable
go test ./internal/service/ -run 'TestSettlementConcurrentWithRefund|TestPartnerViolationCoversPreviouslyNormalStoppedSub|...' -count=1
# PASS
```

## 发布与线上复测（starai-test）

| 项 | 值 |
|---|---|
| 本地提交 | `68ea69a`（已推 `origin/feature_agent_program`） |
| 测试机提交 | `62c1695`（`git am` 同一补丁） |
| 部署 | 仅重建 `api` 容器，healthy |
| 复测脚本 | `docs/docs/acceptance-evidence/retest_bug01_bug02.py` |
| 批次 | `BF121517573265` |
| BUG-01 | **PASS**（3/3 并发，经济头寸 18.00：入账 30 + 未入账 clawback −12） |
| BUG-02 | **PASS**（已正常停用二级 → 一级违规后 `stop_type=violation`、pending=0、`frozen=true`、结算余额仍 0） |
| 配置 | 结算设置已恢复为测前值（日 15 / 默认 30% / 无需确认） |

证据：`docs/docs/acceptance-evidence/retest-bug01-bug02-BF121517573265.json`
