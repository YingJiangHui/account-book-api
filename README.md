# Account Book API (Go)

Account-book-r 的 Go 后端，HTTP 契约与 Python FastAPI 版本兼容。

## 本地运行

依赖已有 Postgres `:5434`、MinIO `:9010`、Logto `:3001`。

```bash
cp .env.example .env
# 填入 DEEPSEEK_API_KEY 等
go run ./cmd/api
```

- Health: http://127.0.0.1:8013/health
- 回退：把前端 `REACT_APP_API_BASE_URL` 改回 `http://127.0.0.1:8012`

## Docker

```bash
docker compose up --build
```

镜像为静态二进制 + alpine。

生产部署见 [deploy/README.md](./deploy/README.md)。

## 对照口径

Python Docker 基线：`http://127.0.0.1:8001`  
Go：`http://127.0.0.1:8013`
