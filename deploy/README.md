# 账簿 API 生产部署（Go + 服务器）

本服务跑在生产机 Docker，Nginx 反代 `https://api.money.makkapakka.cn`。前端静态托管与本仓库分开。

## 架构

- 复用智慧体 Postgres 容器，独立库 `account_book`
- 凭证对象存储走阿里云 OSS（S3 兼容），不在这台 1.6G 机器上再起 MinIO / Postgres
- API 只绑 `127.0.0.1:8013`，由本机 Nginx HTTPS 反代
- 容器加入外部网络 `wisdom-platform-api_platform`，主机名 `postgres` 可解析

## 一次性准备

1. 在 Postgres 建库建用户 `account_book`
2. 创建 OSS Bucket `money-vouchers-prod`（或实际桶名），写入 `.env`。服务器侧 `MINIO_ENDPOINT` 用内网 `https://oss-cn-hangzhou-internal.aliyuncs.com`，浏览器预签名用公网 `MINIO_PUBLIC_ENDPOINT`
3. DNS：`api.money.makkapakka.cn` A 记录到本机
4. 申请证书并加入 Nginx（见 `nginx-api.conf`）
5. Logto Webhook：`https://api.money.makkapakka.cn/api/webhooks/logto`，自定义头 `Authorization: Bearer <LOGTO_WEBHOOK_SECRET>`

服务器目录：`/opt/account-book-api`

```bash
cp deploy/.env.production.example .env
chmod 600 .env
# 填 DATABASE_URL / OSS / DEEPSEEK / WEBHOOK
docker compose --project-directory . -f deploy/docker-compose.prod.yml up -d
curl -fsS http://127.0.0.1:8013/health
```

## GitHub Actions

仓库尚未配置 remote 时，可先在本机构建 linux 二进制，用 `Dockerfile.runtime` 打镜像后 `docker save` / 服务器 `docker load`。

有 GitHub 仓库后，使用 `.github/workflows/deploy.yml`：打 `v*` 或手动触发，推 ACR，SSH 到服务器 pull 并 `up -d`。

所需 Environment `production`：

- vars: `DOCKER_REGISTRY`、`DOCKER_IMAGE_REPO`
- secrets: `ACR_USERNAME`、`ACR_PASSWORD`、`SSH_HOST`、`SSH_USER`、`SSH_PRIVATE_KEY`、`DEPLOY_PATH`
