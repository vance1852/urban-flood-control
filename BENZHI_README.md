# BENZHI_README

这是一个 Go 后端服务，用于接收城市管网遥测、判定洪涝风险、组织响应方案、调度抢险班组并审批泵控指令。

## 标准构建、运行和测试命令

进入容器后执行：

```bash
# 编译
cd /app && GOTOOLCHAIN=local go build ./...

# 启动
cd /app && GOTOOLCHAIN=local go run ./cmd/server

# 测试
cd /app && GOTOOLCHAIN=local go test ./...
```

## Docker 构建和进入容器

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh benzhi-task-floodnet-20260827-amd64 linux/amd64
./build_benzhi_docker.sh benzhi-task-floodnet-20260827-arm64 linux/arm64
docker run -it benzhi-task-floodnet-20260827-amd64:latest
docker run -it --platform linux/arm64 benzhi-task-floodnet-20260827-arm64:latest
```
