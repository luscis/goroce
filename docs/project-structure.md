# GoRoCE 项目目录说明

第一次读代码，可以从 [main.go](../cmd/goroce/main.go) 的 `runCLI` 开始。运行 `goroce serve` 会进入 [controller.Serve](../internal/controller/serve.go)，启动控制台、API 和后台采集。只想了解单台设备如何采集，可以从 [inspect.go](../cmd/goroce/inspect.go) 跟到 [driver.Open](../internal/driver/driver.go)。

## 目录概览

下图列出主要源码和测试目录。Go 测试文件以 `_test.go` 结尾，通常与被测代码放在一起。

```text
goroce/
├── cmd/goroce/           CLI 入口、子命令和帮助信息
├── internal/
│   ├── buildinfo/        CLI、控制台和发布包共用的版本号
│   ├── controller/       HTTP API、设备管理、后台采集和监控
│   ├── driver/           驱动入口、平台实现和共享数据结构
│   ├── fabric/           拓扑规划文件的解析和校验
│   ├── node/             Linux 节点加入、本机检查和重扫通知
│   ├── probe/            从本机 sysfs 读取 RDMA 端口和硬件计数器
│   ├── tokenfile/        管理员令牌文件的定位、读取、创建和重置
│   └── webui/            控制台页面、脚本、样式和静态资源路由
├── examples/             拓扑 YAML、设备清单和大规模拓扑生成脚本
├── tests/                浏览器回归、FakeNOS 测试和集成实验环境
├── docs/                 操作手册、架构设计、发布说明和图片
├── Makefile              构建、测试、打包和校验
├── go.mod                Go 版本与模块依赖
└── go.sum                依赖校验值
```

## 按任务找代码

| 要做的事 | 从哪里开始 |
| --- | --- |
| 增加 CLI 子命令 | 在 [main.go](../cmd/goroce/main.go) 分发命令，在 [help.go](../cmd/goroce/help.go) 补充用法和示例 |
| 增加设备 API | 从 [devices.go](../internal/controller/devices.go) 查找路由和权限要求，按功能进入对应处理函数 |
| 修改登录和权限 | [login.go](../internal/controller/login.go) 渲染登录页，[session.go](../internal/controller/session.go) 校验会话和权限，[access.go](../internal/controller/access.go) 管理授权令牌 |
| 修改 Linux 接入 | [linux_access.go](../internal/controller/linux_access.go) 处理接入方式，[registration.go](../internal/controller/registration.go) 处理注册，[node/](../internal/node) 保存节点端脚本和检查逻辑 |
| 修改拓扑 | [fabric/plan.go](../internal/fabric/plan.go) 校验规划，[discover.go](../internal/controller/discover.go) 和 [lldp.go](../internal/controller/lldp.go) 根据设备快照和邻居信息推导接线 |
| 修改监控或告警 | [monitor_environment.go](../internal/controller/monitor_environment.go) 划分环境，[monitor_physical.go](../internal/controller/monitor_physical.go) 计算真机指标，[event_history.go](../internal/controller/event_history.go) 查询告警与恢复记录 |
| 排查拥塞路径 | [congestion.go](../internal/controller/congestion.go) 冻结流量窗口，[impact.go](../internal/controller/impact.go) 计算影响范围，[ingress.go](../internal/controller/ingress.go) 和 [transfer.go](../internal/controller/transfer.go) 推断可能的入口 |
| 修改网络和无损配置 | 从控制器的 [network.go](../internal/controller/network.go)、[bond.go](../internal/controller/bond.go)、[qos.go](../internal/controller/qos.go) 和 [lossless.go](../internal/controller/lossless.go) 进入相应功能 |
| 修改控制台 | [navigation.js](../internal/webui/navigation.js) 处理导航，[dashboard.js](../internal/webui/dashboard.js) 渲染概览和拓扑，[devices.js](../internal/webui/devices.js) 管理设备页面，[live.js](../internal/webui/live.js) 展示实时性能和告警 |

## 驱动目录

[internal/driver](../internal/driver) 按平台分目录。每个平台的 `driver.go` 是采集入口，命令、解析逻辑和平台测试随实现放在同一目录。

| 驱动标识 | 实现目录 | 主要内容 |
| --- | --- | --- |
| `linux-ssh` | [linux/](../internal/driver/linux) | SSH 直连和主动加入共用的 Linux 采集逻辑，包含硬件、网卡、RDMA、Bond 和无损配置脚本 |
| `sonic-ssh` | [sonic/](../internal/driver/sonic) | SONiC 端口计数器和 QoS 表解析 |
| `huawei-s5720s-28p-si-ac` | [huawei/](../internal/driver/huawei) | VRP 型号校验、Telnet 只读采集千兆端口、计数和 LLDP |
| `maipu-nss5820-54xqfp` | [maipu/](../internal/driver/maipu) | MyPower 端口状态、累计计数、LLDP 和只读 QoS 核对 |
| `nvidia-msn2010-cb2f` | [onyx/](../internal/driver/onyx) | Onyx 端口状态、收发计数器、LLDP 和 QoS |
| `cisco-93180yc-fx3` | [nxos/](../internal/driver/nxos) | NX-OS 接口、LLDP、PFC 和出口队列策略解析 |
| `fakenos` | [fakenos/](../internal/driver/fakenos) | FakeNOS 交互式终端、模拟端口和实验环境遥测 |

新增平台时，先看 [model/model.go](../internal/driver/model/model.go) 中的 `Driver` 接口和 `Snapshot` 结构。实现 `Capabilities` 和 `Snapshot` 后，在 [driver.go](../internal/driver/driver.go) 的 `newDriver` 中接入。需要复用 SSH 连接时，参考 [diagnostics.go](../internal/driver/diagnostics.go) 的可选采样接口和 [internal/transport/](../internal/driver/internal/transport) 的会话实现。

## 从设备计数器到实时性能页面

以排查「交换机已上报 ECN 标记，页面却没有增量」为例，可以依次检查以下位置。

1. **设备输出**。在 [Onyx 驱动](../internal/driver/onyx/driver.go) 的 `addOnyxCounters` 中确认端口和收发方向，检查 `rx_ecn_marks`、`tx_ecn_marks` 是否进入对应接口的计数器。
2. **后台采样**。[device_sync.go](../internal/controller/device_sync.go) 调度采集，[diagnostic_pool.go](../internal/controller/diagnostic_pool.go) 复用采样会话，[diagnostics.go](../internal/controller/diagnostics.go) 将设备快照转换为带时间戳的诊断样本。
3. **环境和增量**。[monitor_environment.go](../internal/controller/monitor_environment.go) 按环境读取缓存样本，[monitor_physical.go](../internal/controller/monitor_physical.go) 比较相邻有效样本。首轮只建立基线，计数器重置或采样间隔异常时没有有效增量。
4. **接口和页面**。[monitor.go](../internal/controller/monitor.go) 提供 `/api/v1/performance` 和 `/api/v1/performance/stream`。[live.js](../internal/webui/live.js) 根据所选环境订阅数据并显示端口指标。单台设备详情的诊断图表由 [diagnostics.js](../internal/webui/diagnostics.js) 渲染。

## 构建与验证

在仓库根目录执行命令。构建需要 Go 1.23 或更高版本，运行完整测试还需要 Python 3。

```sh
make build
./goroce check -inventory examples/pilot.yaml
make test
```

| 验证范围 | 命令 |
| --- | --- |
| CLI 参数和帮助 | `go test ./cmd/goroce` |
| 所有驱动及共享包 | `go test ./internal/driver/...` |
| 单个驱动 | `go test ./internal/driver/onyx` |
| 环境隔离和 ECN 判定 | `go test ./internal/controller -run 'TestEnvironmentMonitor|TestECNObservation'` |
| 浏览器回归 | 首次执行 `npm --prefix tests ci`，之后执行 `npm --prefix tests test`。依赖见[测试说明](../tests/README.md#运行) |

控制台资源由 [assets.go](../internal/webui/assets.go) 嵌入二进制文件。修改 HTML、JavaScript、CSS 或嵌入的 Python 脚本后，需要重新构建并重启对应程序。

`make build` 在根目录生成 `goroce`。`make node-binaries` 将 Linux 节点程序写入 `node-binaries/`。`make release` 使用 `build/release/` 暂存文件，将压缩包和校验清单写入 `dist/`。详见[发布说明](release.md)。
