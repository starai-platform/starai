# 代理分成修复记录（2026-12-15）

| 项 | 内容 |
|---|---|
| 分支 | `feature_agent_program` |
| 环境 | https://starai-test.tenserpay.xyz |
| 触发 | 真实入口重建造数后的交互核对 |

## 问题判定

| # | 现象 | 判定 | 处理 |
|---|---|---|---|
| D8 | 管理端「代理列表」打开 `/admin/partners?search=ACC` 不按 URL 筛选，需再在输入框回车 | **真实遗留**：分成明细/对账单已读 URL，列表页未对齐 | **已修复** |
| D9 | 推广中心概览/佣金余额在接口返回前先显示 `US$0.00` | **真实遗留**：`usd(undefined)` 被当成 0 | **已修复** |
| — | 验收把 `earned_at` 回拨到月初后，「近 30 天」付费与分成错位 | **验收造数副作用**（付费看 `paid_at`、分成看 `earned_at`）；正式付款时间一致时通常无感 | **不改产品口径** |
| — | 账期账单已生成后、同账期又出现 `earned_at` 更早的未结算分成，当月再点结算不纳入 | **既定规则**：下个结算日会进入下一账期对账单，并非永久丢失 | **不改结算规则** |

## 代码变更

- `apps/admin/src/app/admin/partners/page.tsx`  
  - 启动时读取 URL `search` / `level` / `status` / `page`  
  - `ready` 后再请求列表，避免空筛闪全量  
  - 筛选变化时 `history.replaceState` 写回 URL  
- `apps/web/src/components/partner/Overview.tsx`  
  - 余额/未结算/注册数/分成在数据未返回前显示 `—`，不再伪造成 `US$0.00` / `0`  
- `apps/web/src/components/partner/Records.tsx`（佣金余额 Tab）  
  - 同样在加载完成前显示 `—`

## 验证

- 本地：`apps/admin` / `apps/web` 相关 TypeScript 检查  
- 测试环境：打开 `/admin/partners?search=ACC一级` 应直接只出匹配行；推广中心概览首屏余额为 `—` 再变为真实金额  

## 发布

| 项 | 值 |
|---|---|
| 本地提交 | `7abc23b`（已推 `origin/feature_agent_program`） |
| 测试机提交 | `e4c0140`（`git am` 应用同一补丁） |
| 部署 | `docker compose … up -d --build admin web` 已完成 |

## 测试环境复测（2026-12-15）

- D8：打开 `/admin/partners?search=ACC一级` → 输入框预填「ACC一级」，表格仅 1 条「ACC一级李测」  
- D9：推广中心加载完成后余额 `US$45.00` / 未结算 `US$41.70`；代码路径在数据未返回前显示 `—`（不再伪造成 `US$0.00`）
