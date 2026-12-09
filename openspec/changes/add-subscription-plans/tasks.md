# Tasks：包月套餐

> 需求见 `specs/subscription-billing/spec.md`，实现方式见 `design.md`（D1–D9）。
> 2026-12-07 起按"手动购买"方案重新实现；原 Stripe Billing 方案的任务作废（见 design.md 的"历史"）。
> 测试使用独立测试库（`SUBSCRIPTION_TEST_DATABASE_URL`），跑在真实账本上；时间相关的逻辑使用可控时钟。

## 1. 数据结构

- [x] 1.1 重写迁移 158：套餐表（月付、年付价格）、购买表、每月发放表（`grant_key` 唯一，待发放记录有部分索引），`orders` 增加订单类型和套餐相关字段；附带 down 脚本。验证：在临时库上 up → down → up 都成功。
  - 实现说明：在临时库上 up → down → up 验证通过。
- [x] 1.2 更新 `infra/migrations/checksums.sha256`；本地开发库回滚旧版 158 后执行新版。验证：`node scripts/verify-migrations.js` 通过，开发库的迁移记录和文件一致。
  - 实现说明：本地开发库已执行旧版 158 的回滚脚本并删除迁移记录，再执行新版（旧版的套餐相关表都是空的）。

## 2. 套餐与购买（services/api）

- [x] 2.1 套餐管理：增删改查、上下架、字段校验（价格和算力大于 0，年付价格可空），保存时记录操作日志。验证：测试覆盖"不填年付价格就不提供年付""下架的套餐不能购买"。
- [x] 2.2 套餐下单：按套餐配置计算金额，支持 Stripe、PayPal、通用支付和开发环境的模拟支付，不受充值金额上下限限制；商品名和返回地址按 D1 处理。验证：测试覆盖服务端定价、套餐已下架或没有年付价格时拒绝，以及 Stripe 下单参数（指向模拟 Stripe 服务）。
  - 实现说明：`TestPlanOrderThroughStripeCheckout` 用模拟 Stripe 服务校验金额、商品名和返回地址。
- [x] 2.3 付款完成生效：`completeOrder` 按订单类型分支，套餐订单在同一个事务内创建购买、生成每月记录；立即开始的购买立即发放首月，顺延的购买等开始后发放。验证：测试覆盖"首次购买立即开始""先后付款的两笔订单顺延""顺延的购买开始后才到账""顺延的年付开始前不发放""付款通知重复不会重复生效""未付款不生效"、两笔购买同时完成不重叠，以及 Stripe Webhook 端到端。
  - 实现说明：`TestPlanPurchaseWhileActive`、`TestPlanQueuedAnnualWaitsForStart`、`TestPlanOrderThroughStripeCheckout`、`TestPlanConcurrentPurchasesQueue`。2026-12-07 按测试反馈修改：顺延的购买不再在付款时发放首月。
- [x] 2.4 按月发放和到期提醒任务（API 进程，每分钟）。验证：测试覆盖"年付第 2 个月自动发放"（含 1-31 的月底对齐）、"同一个月只发放一次""年付期间修改每月算力"、停机导致窗口已结束时延长有效期、"到期前 3 天提醒""已有排队的购买则不提醒"。
  - 实现说明：`TestPlanAnnualMonthlyGrants`、`TestPlanExpiryReminder`；月份按 UTC 计算。
- [x] 2.5 升级：报价、下单、付款完成后补发和切换（D5）。验证：测试覆盖"月付 Basic 升级到 Standard""年付升级后剩余月份按新套餐发放""排队中的购买不受影响""不能升级到更低或相同档位""没有生效中的套餐时不能升级""目标套餐没有年付价格"、费用按币种取整，以及延迟到账时延长有效期。
  - 实现说明：`TestPlanUpgradeMonthly`、`TestPlanUpgradeAnnual`、`TestQuoteUpgradeRounding`、`TestPlanUpgradeConfirmedLate`。
- [x] 2.6 删除 Stripe Billing 相关代码：订阅客户端、订阅 Webhook 分支、对账任务、Customer Portal，以及变更、取消、恢复接口。验证：`go build ./...`、`go vet ./...` 通过，现有一次性支付的 Webhook 测试全部通过。
- [x] 2.7 更新 `docs/payment-stripe-paypal.md`：删除 Stripe Billing 一节，说明包月套餐沿用现有支付配置、返回地址规则，以及用模拟支付在本地验收的方法。验证：按文档在本地完成一次购买。
- [x] 2.8 有生效中的套餐时拒绝购买下单，只能升级（2026-12-08 产品决定，见 design.md 的"历史"）。验证：测试覆盖"有效期内不能再次购买""到期后重新购买"，以及购买前打开的付款页在有效期内付款时顺延。
  - 实现说明：`TestPlanPurchaseWhileActive`、`TestPlanConcurrentPurchasesQueue`；其他测试中的排队购买改为由"购买前打开的付款页在有效期内付款"产生。api 全量测试只剩改动前就失败的 3 个。

## 3. 接口（services/api）

- [x] 3.1 用户端接口：套餐列表、我的套餐、购买下单、升级下单。验证：handler 测试覆盖成功和主要失败情况（未登录、套餐不存在、没有年付价格、没有当前套餐时升级）。
  - 实现说明：`TestPlanEndpoints` 覆盖套餐列表、我的套餐、参数错误和在线支付未开启；下单成功路径由服务层测试和本地冒烟测试覆盖。
- [x] 3.2 管理端接口：套餐列表和保存、购买记录列表和详情。验证：handler 测试覆盖保存校验和列表；本地冒烟测试能看到购买记录和每月发放情况。
  - 实现说明：本地冒烟测试中后台能看到 3 笔购买（生效中 1、排队中 2），年付详情 12 个月、订单类型正确。

## 4. 前端

- [x] 4.1 包月套餐页和确认框（`apps/web`）：月付和年付切换、年付节省比例、购买（显示顺延后的起止日期）和升级（显示费用和补发算力），确认框内容符合 spec。验证：web 构建和 lint 通过；本地用模拟支付完成购买和升级，页面显示与 spec 的场景一致。
  - 实现说明：web 构建、lint 和类型检查通过；本地冒烟测试走通模拟支付的购买和升级接口；页面视觉效果待人工验收。
- [x] 4.2 我的套餐页：当前套餐、当月算力和到期时间、排队的购买、发放计划、购买和发放记录；从支付页返回后轮询订单状态。验证：本地用模拟支付分别购买月付和年付后，页面显示正确。
  - 实现说明：同上，页面视觉效果待人工验收。
- [x] 4.3 菜单改名、站内通知（到期提醒、购买和升级成功）的标题和内容本地化、钱包流水类型文案，5 种语言。验证：`node scripts/check-ui-hardcodes.js` 和翻译目录检查通过，前端测试结果与改动前一致。
  - 实现说明：新增和修改的 103 个文案键在 5 种语言中齐全、变量一致；`check-ui-hardcodes` 为 0，翻译目录检查通过；前端测试 391 个中 5 个失败，与改动前相同。
- [x] 4.4 管理后台（`apps/admin`）：套餐配置（月付、年付价格和折扣显示）、购买记录列表和详情。验证：admin 构建和 lint 通过；本地录入套餐，并能查看购买详情。
  - 实现说明：admin 构建、lint 和类型检查通过；页面视觉效果待人工验收。
- [x] 4.5 只保留升级入口：包月套餐页有套餐时不显示购买按钮，提示到期前只能升级，升级按当前购买的月付或年付显示；我的套餐页去掉续费；确认框去掉顺延相关文案；到期提醒改为提示到期后重新购买（5 种语言）。验证：web 构建、lint、类型检查和翻译检查通过。
  - 实现说明：web 构建、lint 和类型检查通过；翻译目录和硬编码检查通过，新增和修改的文案 5 种语言齐全、变量一致；前端测试 391 个中 5 个失败，与改动前相同。页面效果待人工验收。
- [x] 4.6 我的套餐页的购买记录按每笔付款列出（2026-12-09 测试反馈：升级后购买记录显示新套餐名和第一次付款的金额，看不到补的差价）。`/api/subscriptions/me` 返回已付款的购买和升级订单。验证：测试覆盖"升级后的购买记录"和未付款的订单不显示；web 构建、lint、类型检查和翻译检查通过。
  - 实现说明：`TestPlanUpgradeAnnual`（购买 100、升级补差价 83.33，各一行）、`TestPlanOrderThroughStripeCheckout`（未付款不显示）、`TestPlanEndpoints`；api 全量测试只剩改动前就失败的 3 个；web 构建、lint、类型检查和翻译检查通过，前端测试结果与改动前相同。后台的购买记录列表仍显示第一次付款的金额，未修改。页面效果待人工验收。

## 5. 整体验收

- [x] 5.1 整体回归：在新建的测试库上跑 api 和 worker 的全部测试，除改动前就失败的 3 个外全部通过，`CountLedgerMismatches` 为 0；web 和 admin 构建通过；`openspec validate --strict` 通过。
  - 实现说明：api 只剩改动前就失败的 3 个测试（`TestAgentLightweightDatabaseFlow`、`TestCreativeSlotRepairDatabaseConfirmation`、`TestAgentDraftDatabaseInterruptedSubmission`），worker 全部通过，`go vet` 无问题。
- [x] 5.2 本地端到端：开发环境用模拟支付走通月付购买 → 顺延购买 → 升级 → 年付购买，并核对每月发放记录、用户批次和余额。验证：结果与 spec 的场景一致。
  - 实现说明：在临时库上用模拟支付走通：月付购买 → 顺延 → 升级 → 年付购买；钱包余额、后台记录、站内通知与预期一致，账本批次合计等于钱包余额。
- [ ] 5.3 在 Stripe 测试模式下用一次性付款购买一个套餐，确认 Webhook 到达后购买生效。验证：需要真实的测试密钥，由人工完成。
  - 实现说明：未完成，需要真实的 Stripe 测试密钥，留给人工验收；步骤见 `docs/payment-stripe-paypal.md` 的「包月套餐 → 验收」。

## Workflow follow-up

- 在 `add-credit-lots` 之后部署。
- 代码评审和验收通过后，归档本变更（`openspec archive add-subscription-plans`）。
