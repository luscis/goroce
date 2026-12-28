# GoRoCE

简体中文 | [English](README.en.md)

GoRoCE 是面向数据中心网络和运维团队的 RoCE 网络自动化与诊断平台。团队可以在一个独立部署的控制台里，从服务器网卡追踪到交换机端口，核对物理接线、排查拥塞并验证无损网络配置。

![GoRoCE 双平面拓扑规划，包含 32 台服务器和 16 台交换机](docs/images/topology.png)

## 使用场景

- **集群上线** · 按轨道和平面查看组网规划。接入设备后，通过自动发现的拓扑核对每张网卡的对端，找出需要现场确认的接线。
- **性能排障** · 结合拥塞告警、端口指标和对端信息，缩小排查范围，确定需要优先检查的链路。
- **配置变更** · 对比无损参数的目标值和设备实际值，在仿真环境中演练审批、执行与回滚，通过审计记录追溯操作。

## 体验双平面拓扑

无需连接真实设备。安装 Go 1.23 或更高版本后，在仓库根目录运行以下命令。

```sh
go build -o ./goroce ./cmd/goroce
./goroce serve -inventory examples/pilot.yaml -db goroce-demo.db
```

打开[本地控制台](http://127.0.0.1:8080/login)，按「获取初始令牌」的提示登录。在「拓扑」中选择 `sender-01`，查看它的两张网卡如何分别连接到 A、B 两个平面。

## 制作 Linux 发布包

在仓库根目录使用 GNU Make。需要 Go 1.23 或更新版本、tar 以及 sha256sum 或 shasum。`make test` 还需要 Python 3。

```sh
make test
make release
make verify
```

`dist/` 包含 AMD64 和 ARM64 两个控制器压缩包及 `SHA256SUMS`。按控制器架构选包，每个包均含两种架构的节点程序。解压后启动时加 `-node-bin-dir ./node-binaries`。只更新节点程序可执行 `make node-binaries`。详见[节点接入与分发](docs/device-onboarding.md)。

## 仿真验证

- **拓扑计算** · 从双卡双平面到 512 张网卡，验证多轨道、链路聚合、接线冲突和恢复。
- **拥塞告警** · 回看告警前最多 5 秒内设备各端口的收发流量，对照其他出口的活动，逐级追溯可能的上游路径。最多分析三级交换机，遇到物理网卡停止。

[拓扑计算与拥塞推断](docs/topology-and-congestion.md) · [测试场景与验证结果](tests/README.md#拓扑计算与拥塞告警)

## 当前版本 · 1.0.1-beta

首批适配目标为 NVIDIA/Mellanox ConnectX-4 和 ConnectX-5，尚未完成真机验收。规划与实际发现的拓扑需人工核对。真实交换机仅支持读取，网卡配置下发需单独授权并确认。

## 相关文档

[设备接入](docs/device-onboarding.md) · [操作与配置手册](docs/usage.md) · [部署与验收](docs/mvp.md) · [架构设计](docs/roce-fabric-design.md) · [开发计划](docs/TODO.md)
