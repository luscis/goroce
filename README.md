# GoRoCE

GoRoCE 是独立部署的端到端 RoCE 网络自动化平台。通过全局拓扑关联服务器、交换机和业务路径，提供无损配置、秒级拥塞告警、自动巡检、故障定位与变更验证。

首版 HCA 适配目标为 NVIDIA/Mellanox ConnectX-4 和 ConnectX-5，覆盖同代及混合组网。

当前处于架构设计阶段。首版计划使用 Go、内置 Web 控制台和 SQLite3，支持按管理区扩展执行器。

## 文档

- [GoRoCE MVP 部署实施与验收](docs/mvp.md)
- [GoRoCE 独立部署与 RoCE 自动化架构设计](docs/roce-fabric-design.md)
