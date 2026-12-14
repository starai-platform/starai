# Tasks：代理分成

## 1. 数据库迁移

- [x] 1.1 新增 `infra/migrations/160_partner_program.up.sql` / `.down.sql`：按 design 第 1 节建表（partners、partner_codes、partner_invites、partner_attributions、partner_commissions、partner_order_refunds、partner_adjustments、partner_statements、partner_balances、partner_balance_transactions、partner_rate_changes）及唯一约束、索引，插入三个 `system_configs` 默认值；更新 `checksums.sha256`。验证：`node scripts/verify-migrations.js` 通过；在 `starai_test` 上 up → down → up 成功。

## 2. 代理身份与推广码（服务层）

- [x] 2.1 新增 `internal/service/partner.go`：开通一级代理（预填默认比例、账号必须未绑定过代理）、创建二级代理（仅一级可建、比例 ≤ 一级比例）、改比例（含一级下调时自动下调二级比例并发站内通知、写 `partner_rate_changes`）、停用（正常/违规，级联二级、停用推广码、撤销邀请、违规时取消 pending 分成）。验证：数据库测试覆盖开通、重复开通被拒、二级比例超限被拒、一级下调联动、停用级联。
- [x] 2.2 推广码：格式校验（4～16 位大写字母数字、至少一个字母）、大小写不敏感唯一、渠道标签、停用。验证：单元测试覆盖 `123456` 被拒、`zhang888` 归一为 `ZHANG888`、重复码被拒。
- [x] 2.3 绑定邀请：生成（只存哈希、重新生成后旧链接失效）、接受（一次性；账号绑定过代理身份或已归属该二级代理时拒绝）。验证：数据库测试覆盖一次性、停用账号不能再绑、自己带来的账号不能绑。

## 3. 注册归属

- [x] 3.1 `PartnerService.ResolveSignupCode`：6 位数字走现有 `ResolveReferrer`，推广码查 active 的码和代理，其余报“推荐码无效”；提供在建用户事务内插入归属（含 IP 和 24 小时同 IP 超过 3 个的异常标记）的方法；新增 context 传递客户端 IP 的辅助函数。验证：单元测试覆盖码分类；数据库测试覆盖异常标记阈值。
- [x] 3.2 在 `AuthService.Register`、`EmailOTPService.VerifyAndLogin` 新用户分支、`OAuthService.loginOrRegister` 新用户分支接入；对应 handler 设置客户端 IP。验证：数据库测试中三种注册方式用推广码注册都产生归属、无推荐人；用 6 位推荐码注册行为与改动前一致（现有 auth 测试通过）。
- [x] 3.3 补填推广码：资格判断（无归属、无推荐人、注册 24 小时内、没有 paid 订单）和补填。验证：数据库测试覆盖付款后被拒、超时被拒、成功补填后不能再填。

## 4. 分成生成

- [x] 4.1 `PartnerService.RecordOrderCommissionTx`：按 design 第 3 节计算两级份额（整数分运算、先算二级、四舍五入）、非 USD 跳过并记日志、违规停用规则、`ON CONFLICT DO NOTHING`。验证：单元测试覆盖 100 USD 30%/15% 和 9.99 USD 30%/12.5% 两个 spec 示例、二级违规份额归平台、一级违规不生成。
- [x] 4.2 接入 `PaymentService.completeOrder`（仅 pending/expired → paid）、`createMockOrder`、`createPlanOrderWithConfig(mock)`；卡密充值路径不接入。验证：数据库测试覆盖充值、套餐购买、升级都生成分成，重复回调只有一组记录，卡密充值没有分成，现有 payment/subscription 测试通过。

## 5. 退款冲减与手工调账

- [ ] 5.1 管理员登记退款：累计不超过订单金额；pending 份额按比例增加 `refunded_amount`（最后一次冲完剩余），减到 0 置 cancelled；settled 份额生成 clawback 负数调整；写操作日志。验证：数据库测试覆盖结算前退 40%、结算后全额退、多次部分退款累计不超额。
- [ ] 5.2 手工调账：带符号金额、必填原因、写操作日志，进入下一期对账单。验证：数据库测试覆盖缺原因被拒、调账出现在下一期对账单。

## 6. 结算与佣金余额

- [ ] 6.1 `PartnerService.RunSettlement(now)`：按 design 第 5 节生成上月对账单（结算日判断、advisory lock、唯一约束兜底、只取 `earned_at` 早于本月 1 日的分成）、自动入账或待确认、违规代理 withheld；`ApproveStatement` 入账；余额和流水，余额可为负。验证：数据库测试覆盖结算日前不生成、5 号生成 2 月账单且不含 3 月分成、结算日前退款不产生扣回、重复运行和两个 goroutine 并发运行只生成一张、需要确认时余额不变、确认后余额增加、负数结转。
- [ ] 6.2 结算配置读写：结算日 1～28 校验、是否需要确认、默认比例；在 `cmd/api/main.go` 新增每 10 分钟运行的结算调度。验证：单元测试覆盖 29 被拒；本地启动 API 日志中可见调度运行且无错误。

## 7. 用户端接口

- [ ] 7.1 在 `handler` 注册 `/api/partner/*`（design 第 7 节），服务层统一做“本人或其一级代理”权限校验，停用代理只读，二级代理的响应不含一级比例和收益，用户明细邮箱脱敏。验证：handler 测试覆盖普通用户被拒、二级代理查看同级对账单被拒、一级查看名下二级成功、停用代理写操作被拒、脱敏格式 `ab***@gmail.com`。
- [ ] 7.2 统计接口：按日/按月、按代理和推广码的注册数、付费人数、付费金额（扣除登记退款）、分成。验证：数据库测试用构造数据核对各项数字。

## 8. 管理端接口

- [ ] 8.1 注册 `/admin/api/partners*`、`/admin/api/partner-commissions`、`/admin/api/partner-statements`（含 CSV 导出）和配置接口，写操作加 `superAdminOnly` 并写 `admin_operation_logs`。验证：handler 测试覆盖非超级管理员写操作被拒、开通/改比例/停用/登记退款/确认对账单都产生操作日志、CSV 表头和金额正确。

## 9. 用户端前端（apps/web）

- [ ] 9.1 `LoginModal`：输入框允许字母数字、最长 16 位、转大写；推广码从 URL 读取后存 localStorage 30 天作为后备，普通推荐码行为不变。验证：前端测试覆盖输入归一化和 localStorage 后备；手工验证 `/?referral_code=LIVE01` 跳转后注册仍能归属。
- [ ] 9.2 推广中心 `/app/partner`：概览、推广码（链接、二维码、渠道标签）、二级代理（仅一级；比例、邀请链接、停用）、用户明细、对账单列表和详情、余额流水；用户菜单只对代理显示入口；停用代理只读。验证：`pnpm --filter web build`（`NEXT_DISABLE_STANDALONE=1`）通过；本地以一级、二级、普通用户三个账号手工检查可见范围。
- [ ] 9.3 绑定邀请页 `/app/partner/join` 和设置页补填推广码卡片。验证：本地手工走通接受邀请、重复使用提示失效、补填成功与被拒提示。
- [ ] 9.4 新增 zh-CN、en-US、ja-JP、ko-KR、vi-VN 文案。验证：现有 i18n 字典测试通过，无缺失键。

## 10. 管理端前端（apps/admin）

- [ ] 10.1 代理列表、开通（预填默认比例）、详情（推广码、二级代理、比例、停用类型选择、调账、归属列表及异常标记）、菜单入口。验证：`pnpm --filter admin build` 通过；本地手工开通一级代理并停用。
- [ ] 10.2 分成明细（筛选、登记退款）、对账单（筛选、详情、确认入账、导出 CSV）、system-config 页面新增代理结算配置项。验证：本地手工登记退款、手动触发结算后确认对账单，余额变化正确。

## 11. 整体验证与文档

- [ ] 11.1 端到端验证：本地用模拟支付走一遍“开通一级 → 创建二级 → 推广码注册 → 充值和买套餐 → 登记部分退款 → 调整结算日并运行结算 → 确认对账单 → 两级代理查看对账单和余额”，核对金额与 spec 示例一致。验证：记录验证结果；`go test ./...` 中除已知的 3 个历史失败外全部通过，前端测试除已知的 5 个历史失败外全部通过。
- [ ] 11.2 文档：在 `docs/` 新增代理功能运营说明（开通、退款登记、结算配置、对账单确认），并更新 `docs/agent-program-requirements-draft.md` 注明已进入开发及代码命名 `partner`。验证：文档文件存在并与实现一致。

## Workflow follow-up

- 与权益分级分支合并时，保留 `checksums.sha256` 中 159 和 160 两条记录。
- 业务验收后归档本变更。
