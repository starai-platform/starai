# StarAI

StarAI 是一套开源 AI 聚合平台，可把对话、推理、图片、视频、音频、智能体工作流和 OpenAI 兼容 API 聚合到同一个站点中。你可以用它搭建 AI 工具站、AI 创作平台、模型聚合平台或企业内部 AI 助手。

当前版本 **0.7.0**（2026-12-23）。[完整更新记录](apps/admin/CHANGELOG.md) · [New API 多媒体配置指南](docs/newapi-multimedia-compatibility.md)。后台「系统配置」点击「当前版本」可查看相同更新记录。

## 功能概览

- 多模型聚合：统一接入对话、推理、图片、视频、音频等模型能力。
- 前台工作台：支持模型选择、参数配置、素材上传、任务生成和作品管理。
- 智能体工作流：支持多步骤分析、确认、生成和自动化创作流程。
- 灵感广场：支持作品展示、案例浏览、提示词复用。
- 用户体系支持登录注册、钱包余额、算力批次与有效期、卡密充值、月付和年付套餐及扣费流水。
- 报名与活动支持自定义表单、固定报名地址、轮播图、报名数据管理及支持跳转的吸顶横幅。
- 管理后台提供模型、渠道、用户、任务、作品、公告、表单、套餐、角色模板和系统配置。
- 开放 API：提供 OpenAI 兼容接口，便于下游系统调用。
- 多媒体接口模板：提供 20 个 New API / OpenLux 兼容、原生或透传模板，按实际模型能力覆盖 Grok、Doubao、Qwen、Wan、Vidu、MiniMax，支持自定义字段与异步结果映射。
- 独立售价与线路成本：支持按次、按秒、按 Token、按图计费，包含冻结、实际用量结算、失败释放和任务价格快照。
- Seedance 素材与视频协议：支持经认证的真人素材引用，TopEn JSON 与旧 Dola 30 秒 multipart 并存。

## 0.7.0 近期更新

新增万能表单与报名管理，支持模板建表、自定义字段、草稿和发布、固定分享地址、报名回执及 CSV 导出。首页和工作台支持吸顶横幅，可配置配色、投放时间及表单或 URL 跳转；长文案单行滚动，表单轮播图按原比例完整显示。

补记算力批次、有效期、手动购买的月付和年付套餐、套餐升级与按月发放，以及 10—11 月合入的模型参数、素材引用、计费、Agent 恢复、任务轮询、上传和历史管理改进。Windows 一键开发支持独立端口和数据，同时修复翻译目录校验。完整功能与升级说明见[更新记录](apps/admin/CHANGELOG.md)。

## New API 多媒体接入

1. 在后台「模型管理」选择图片、视频或音频分类，再选择与网关协议匹配的接口模板。20 个兼容模板初始售价为 0，不会自动创建或启用业务模型。
2. 填写实际 Base URL、API Key、鉴权类型与模型别名；生成路径、轮询路径及文件检索路径应对应同一协议。通用视频 JSON 与 `/v1/videos` multipart 分别配置，Vidu 官方直连使用 `Token` 鉴权，网关按其文档设置。
3. 二开接口可配置 `runtime_rule.upstream` 的字段白名单、请求映射、状态 / 产物 / 用量映射及异步检索。不要仅替换模型名称而保留其他协议的字段；参考图、数量、时长与必填参数需与该型号的能力一致。
4. 分别设置平台 `price_rule` 和线路成本。按次售价是一份平台任务，按图按实际成功保存的图片数结算；按秒和按 Token 优先采用可信实际用量。用量缺失且无法测量时仍按估价结算，并记录用量来源。
5. 更新 API、Worker、Admin 和 Web，准备可访问的媒体存储及 Worker 的 ffmpeg / ffprobe。用获授权账号检查提交、查询、结果下载、失败退款和实际用量后，再启用相应模型。

详细字段、计费精度、配置示例及网关限制见 [New API 多媒体兼容与计费配置](docs/newapi-multimedia-compatibility.md)。实际供应商的权限、型号、售价与生成质量需单独验收；本地模拟回归不会自动确认这些商业配置。

## 技术栈

| 模块 | 技术 |
| --- | --- |
| 前台 / 后台 | Next.js, React, TypeScript, Tailwind CSS |
| API | Go, Gin |
| 数据库 | PostgreSQL |
| 队列 | Redis, Asynq |
| 部署 | Docker Compose |

## 环境要求

本地开发建议：

| 环境 | 要求 |
| --- | --- |
| Node.js | 20+ |
| pnpm | 建议使用 Corepack |
| Go | 1.25+ |
| Docker | Docker Desktop 或 Docker Engine |
| Git | 用于拉取代码 |

Windows 用户建议使用 PowerShell，并提前启动 Docker Desktop。

## 环境变量模板

项目提供两份可提交模板：

| 文件 | 用途 |
| --- | --- |
| `.env.local` | 本地一键开发模板，使用 `localhost`、本地 PostgreSQL/Redis/MinIO/Mock 网关 |
| `.env.example` | 生产一键部署模板，使用 Docker Compose 内部主机名 `postgres`、`redis` 和单域名部署占位 |

本地开发：

```bash
cp .env.local .env
```

生产部署：

```bash
cp .env.example .env.production
```

生产环境必须修改 `.env.production` 里的域名、对象存储和模型网关配置。数据库密码和 JWT 密钥可以先使用模板默认值完成快速部署，但正式公开使用前建议改成随机强密码。

## 本地一键启动

Windows / PowerShell：

本节仅用于 Windows 本机开发。VPS 生产部署继续使用 `.env.production` 与 `docker-compose.prod.yml`，无需配置本地双环境端口。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\dev.ps1
```

脚本会自动：

1. 读取仓库根目录的 `.env.local`。
2. 启动 PostgreSQL、Redis、MinIO。
3. 执行数据库迁移。
4. 安装前端依赖。
5. 启动 API、Worker、Mock 模型网关、前台和后台。

启动后访问：

| 服务 | 地址 |
| --- | --- |
| 前台 | http://127.0.0.1:3100 |
| 后台 | http://127.0.0.1:3101 |
| API | http://127.0.0.1:8180 |
| Mock 模型网关 | http://127.0.0.1:3102 |
| MinIO 控制台 | http://127.0.0.1:19001 |

公开版的本地模板使用 Docker 项目名 `starai-open`，数据库、Redis 和 MinIO 分别使用独立的数据卷与 15432、16379、19000/19001 端口，可与使用默认端口的另一套开发环境同时运行。前台和后台使用 `127.0.0.1`，与使用 `localhost` 的环境分开保存登录 Cookie。

应用端口可通过 `.env.local` 的 `WEB_PORT`、`ADMIN_PORT`、`API_PORT`、`MOCK_PORT` 调整。修改后需同步检查 `NEXT_PUBLIC_API_URL`、`NEW_API_BASE_URL`、`DATABASE_URL`、`REDIS_URL` 和对象存储地址。启动脚本的服务检查及地址输出会使用这些配置。

`MINIO_IMAGE` 可指定 MinIO 镜像，本地模板使用 `cgr.dev/chainguard/minio:latest`。出现镜像站返回 403 时，先检查镜像来源及 Docker 镜像加速配置。切勿为了解决拉取失败执行 `down -v`，该命令会删除数据卷。

默认开发账号：

| 类型 | 账号 |
| --- | --- |
| 管理员 | `admin@starai.local` / `admin123` |
| 测试用户 | `demo@starai.local` / `demo123` |
| 测试卡密 | `STARAI-DEMO-1000` |

生产环境上线后必须修改默认账号密码和所有密钥。

## 手动本地启动

```bash
cp .env.local .env
pnpm install
make docker-up
make migrate-up
```

分别启动服务：

```bash
make dev-mock
make dev-api
make dev-worker
pnpm dev:web
pnpm dev:admin
```

## 生产部署

单域名宝塔部署推荐：

```bash
cp .env.example .env.production
# edit .env.production
bash scripts/deploy-prod.sh
```

部署脚本会校验生产环境变量。如果 `APP_ENV=production` 但仍使用 `localhost` 或 `yourdomain.com`，脚本会停止，避免构建出错误的前端包。数据库密码和 JWT 密钥使用模板默认值时只会提示警告，不会阻断部署。

常用更新命令：

```bash
# 更新全部服务
bash scripts/deploy-prod.sh

# 只更新前台和后台
BUILD_SERVICES="web admin" bash scripts/deploy-prod.sh

# 只更新 API 和 Worker
BUILD_SERVICES="api worker" bash scripts/deploy-prod.sh

# 前端地址或代码异常时，无缓存重建
NO_CACHE_SERVICES="web admin" BUILD_SERVICES="web admin" bash scripts/deploy-prod.sh
```

### 可选内置 SearXNG

SearXNG 默认不启动。需要自建搜索时，在 `.env.production` 设置：

```bash
SEARXNG_ENABLED=true
# 先运行 openssl rand -hex 32，再把输出粘贴到下面
SEARXNG_SECRET=粘贴生成的随机值
```

重新运行部署脚本后，在管理后台“系统配置 → Agent 联网搜索”选择 `SearXNG`，服务地址填写 `http://searxng:8080`。服务仅在 Docker 内网开放，默认限制为 1 CPU、768 MB 内存；搜索结果继续使用 StarAI Redis 缓存。

本地开发可在 `.env.local` 设置 `SEARXNG_ENABLED=true`，重启 `scripts/dev.ps1` 后使用 `http://127.0.0.1:8888`。

详细部署教程：

- [宝塔面板单域名部署教程](docs/deploy-single-domain-baota.md)
- [完整备份与恢复](docs/full-backup-restore.md)
- [系统配置包导入导出](docs/settings-pack.md)

## 页面预览

### 前台

![首页](docs/images/home.webp)

![模型工作台](docs/images/workbench.webp)

![作品管理](docs/images/works.webp)

![API 文档](docs/images/api-docs.webp)

### 管理后台

![后台仪表盘](docs/images/admin-dashboard.webp)

![后台智能体](docs/images/admin-agents.webp)

![图片模型配置](docs/images/admin-models-image.webp)

![视频模型配置](docs/images/admin-models-video.webp)

### 联系交流

![后台仪表盘](docs/images/comminicate.webp)


## 常用命令

```bash
# 前端构建
pnpm build:web
pnpm build:admin

# API 测试
cd services/api && go test ./...

# Worker 测试
cd services/worker && go test ./cmd/worker

# Docker 磁盘报告
bash scripts/docker-disk-maintenance.sh report

# Docker 安全清理
bash scripts/docker-disk-maintenance.sh safe-clean
```

## 目录结构

```text
apps/
  web/                 用户前台
  admin/               管理后台
services/
  api/                 Go API 服务
  worker/              异步任务 Worker
  mock-new-api/        本地 Mock 模型网关
infra/
  docker/              Docker Compose 配置
  migrations/          数据库迁移
scripts/               开发、部署、备份、维护脚本
docs/                  部署和运维文档
```

## 安全提醒

- 不要提交 `.env`、`.env.production`、数据库备份、配置包、真实 API Key、OAuth Secret、邮箱密钥。
- 公开仓库前建议执行数据脱敏脚本，清理真实域名、邮箱、模型密钥、任务记录和用户业务数据。
- 模型供应商 API Key 只能保存在后端环境变量或后台安全配置中，不要写进前端代码。
- 管理后台上线后必须使用强密码，建议限制访问 IP 或增加网关鉴权。公开生产环境建议修改默认数据库密码、`JWT_SECRET` 和 `ADMIN_JWT_SECRET`。
- 正式开放注册前，请自行处理内容安全、频率限制、滥用防护和数据备份。
- 启用在线支付前，请先完成支付合规、回调验签、订单对账和退款异常处理。

## License

本项目采用 [MIT License](LICENSE) 开源。

使用本项目对接第三方 AI 模型、支付、邮箱、对象存储等服务时，请自行遵守对应服务商协议和当地法律法规。MIT License 不提供任何明示或暗示担保，生产环境使用前请自行完成安全、合规和风控审查。
