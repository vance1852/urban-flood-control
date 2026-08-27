# 城市洪涝管网协同控制平台

这是一个面向城市防汛调度中心的 Go 后端服务，用于接收管网遥测、判定积水风险、组织响应方案、调度抢险班组和审批泵控指令。

## 能力范围

- SQLite 真实关系数据库与三版校验迁移，支持重启恢复和历史 checksum 检查。
- 传感器遥测、阈值判警、积水事件状态流和响应方案步骤。
- 班组容量控制、乐观版本并发控制、泵控职责分离和 outbox worker。
- bcrypt 登录、可撤销会话、过期清理、operator/commander 角色和审计事件。
- 幂等键、批量部分失败、分页过滤排序、统一错误响应、请求 ID、存活和就绪探针。

## 环境

- Go 1.22 或更高版本，并设置 `GOTOOLCHAIN=local`。
- Docker 24 或更高版本；双架构构建需要启用 buildx。
- 服务默认监听 `:8080`，数据库默认保存到 `./data/flood-control.db`。

## 配置

复制 `.env.example` 中的变量到运行环境。生产环境必须替换 `FLOOD_BOOTSTRAP_PASSWORD`，并把 `FLOOD_DB_PATH` 指向持久化卷。

## 构建与运行

```bash
GOTOOLCHAIN=local go mod download
GOTOOLCHAIN=local go build ./...
FLOOD_DB_PATH=./data/flood-control.db GOTOOLCHAIN=local go run ./cmd/server
```

服务启动后检查：

```bash
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz
```

## 测试

```bash
GOTOOLCHAIN=local go test ./... -count=1
GOTOOLCHAIN=local go test -race ./... -count=1
GOTOOLCHAIN=local go vet ./...
```

## Docker

```bash
docker build --platform linux/amd64 -t urban-flood-control:amd64 .
docker run --rm --platform linux/amd64 -p 8080:8080 -v "${PWD}/data:/var/lib/urban-flood-control" urban-flood-control:amd64
docker build --platform linux/arm64 -t urban-flood-control:arm64 .
docker run --rm --platform linux/arm64 -p 8080:8080 -v "${PWD}/data:/var/lib/urban-flood-control" urban-flood-control:arm64
```

容器默认入口直接启动服务，Docker healthcheck 访问 `/healthz`；就绪状态通过 `/readyz` 验证数据库连接和外键约束。
