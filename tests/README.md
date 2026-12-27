# GoRoCE 自动化场景

从仓库根目录运行。每个场景独立创建内存 SQLite 数据库和设备快照。浏览器使用临时回环端口和测试令牌，不连接现有 8080、1080 服务，也不需要设备凭据。

## 运行

```sh
go test -count=1 ./...
go test -v -count=1 ./cmd/goroce -run '^TestFabricScenarios$/^eight$'
```

浏览器回归需要 Node.js 20 及以上版本、npm 和本机 Google Chrome。以下命令会运行同一组 Go 场景并启动无头浏览器，任何断言失败都会返回非零退出码。

```sh
npm --prefix tests ci
npm --prefix tests test
```

## 场景矩阵

每组使用两台服务器，A、B 平面各一台 Spine。每个轨道连接一台 Leaf，偶数轨道属于 A，奇数轨道属于 B。每台交换机模拟 16 个物理端口。

| 场景 | 每台服务器 | 接入链路 | Leaf 上联 | 核对项 |
| --- | --- | ---: | ---: | --- |
| dual | 2 张单口卡 | 4 | 2 | 禁止跨卡聚合，表单录入服务器和交换机、认证、自动扫描及接口弹窗 |
| eight | 8 卡 8 轨 | 16 | 8 | 两个平面各 4 条轨道，逐轨筛选与设备高亮 |
| pair | 2 张空闲双口卡 | 8 | 2 | 按卡选择两个成员，分别建立主备与 LACP，保存、刷新、修改和解除聚合 |
| lacp | 2 张双口卡，每张卡一个 802.3ad Bond | 8 | 2 | 双成员活动、成员退出聚合、复扫恢复 |
| standby | 2 张双口卡，每张卡一个主备 Bond | 8 | 2 | 备用成员仅由交换机侧 LLDP 确认，主备切换和恢复 |

所有场景都经过设备管理 HTTP 接口录入和扫描。先检查只有服务器时无法确认的邻居，再加入交换机，核对 LLDP 双向接线、Leaf 与 Spine 角色、平面、轨道、物理卡和端口。将一条 LLDP 记录改成冲突端口后复扫，验证冲突接线被移除，恢复后再次发现。

监控测试使用可控时间和模拟计数器，经过正式的采样处理、事件持久化和查询接口。覆盖接线不符、DSCP 队列漂移、PFC 事件、持续拥塞、断流、无损队列丢弃和连续正常窗口恢复。逐步检查告警顺序，确保其他端口未受影响。浏览器通过 SSE 接收状态，并核对事件历史、拓扑 SVG、平面和轨道筛选、硬件规格、HCA 去重、端口图及移动端布局。

场景在驱动边界提供快照，模拟故障不会下发到设备。需要覆盖 SSH、FakeNOS 和容器链路时，使用[隔离仿真实验室](lab/README.md)。

无损参数测试覆盖五种拓扑下的节点全卡共享、交换机端口启用范围与批量选择、ECN 阈值校验、目标保存与刷新、PFC 默认保持与显式开启、RDMA 与 PFC 使用不同优先级及不同端口的保存与回读。执行 `go test -v ./cmd/goroce -run QoS` 可单独验证规划目标、令牌、版本冲突及网卡和交换机的仿真变更流程，包括队列基线漂移、拒绝自审批、排空确认、响应丢失、回读和幂等回滚。


运行 `go test -count=1 ./... -run "TestBond|TestSwitchServerBondPair"` 验证同卡双口、跨卡、重复成员、占用、四口卡、虚拟功能口和缺少标识的处理，并验证复扫改变卡归属时拒绝下发。节点预检使用临时 sysfs 目录。

网卡、VLAN 与地址测试覆盖网卡与 Bond 主接口、VLAN 边界、IPv4/IPv6 多地址、保存刷新和移除。运行 `go test ./cmd/goroce -run 'ServerNetwork|QoS'` 验证地址冲突回滚、接口归属和 RDMA 优先级与 PFC 独立保存。运行 `go test ./internal/driver -run LinuxLogicalInterfaces` 使用模拟的 iproute2 JSON 验证主接口、VLAN 父接口和双栈地址采集。上述测试均不写入硬件。

浏览器还检查两种拓扑方向，首次加载应为纵向。双卡场景检查折叠菜单、「关于 GoRoCE」、切换语言与刷新、管理员认证、令牌签发与编辑、撤销、退出登录和重新认证。运行 `go test ./cmd/goroce -run TestAccessPermissions` 验证令牌越权、过期、撤销和明文不出现在列表中。

`go test ./cmd/goroce -run TestLoginAndOperations` 验证会话登录、注销、撤销、权限变更即时生效、审计过滤与游标分页、敏感信息不出现在审计结果中。浏览器覆盖登录后刷新、中英文审计入口与时间筛选、设备搜索与批量选择、服务器和交换机网络接口间的双向跳转、旧 LLDP 链接和端口高亮。

`go test ./cmd/goroce -run 'TestBrowserAccess|TestLocalTokenReset'` 核对匿名访问拦截、浏览器登录与退出、跨站写入拒绝、独立 API 认证和临时文件下的管理员令牌重置。浏览器场景从「实时性能」深链接进入登录页，登录后验证端口指标、告警、设备诊断及退出后的 API 拒绝。

运行 `go test -count=1 ./... -run 'TestScriptOnboarding|TestLegacyManaged|TestCredentialLifecycle|TestLosslessVLAN|TestApplyNIC'` 可单独验证节点脚本、凭据和无损配置。脚本测试使用临时 HOME、回环 HTTPS 和测试 SSH 服务，覆盖单次使用、批量 ZIP、撤销和自动扫描。网卡测试使用临时 sysfs 及命令模拟，覆盖 VLAN、Bond、DSCP、PFC、NP/RP、ToS、重复执行和回滚，不修改本机网络。
