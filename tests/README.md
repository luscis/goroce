# GoRoCE 自动化场景

从仓库根目录运行。拓扑测试使用合成设备快照，集成场景使用独立的内存 SQLite 数据库。浏览器使用临时回环端口和测试令牌，不连接现有 8080、1080 服务，也不需要设备凭据。

## 运行

```sh
go test -count=1 ./...
go test -v -count=1 ./internal/controller -run '^Test(Topology|Congestion|Windows|FabricScenarios)'
```

浏览器回归需要 Node.js 20 及以上版本、npm 和本机 Google Chrome。以下命令会运行同一组 Go 场景并启动无头浏览器，任何断言失败都会返回非零退出码。

```sh
npm --prefix tests ci
npm --prefix tests test
```

## AI 拓扑与离线模拟

`python3 tests/test_topology.py -v` 使用当前源码构建临时校验程序，验证[参数化拓扑工具](../examples/topology-tool.md)的四个模型、端口余量、故障带宽、示例一致性及输入冲突。

`go test ./internal/fabric ./internal/controller -run '^Test(DualPlaneValidation|RailOnlyValidation|AIExamples|AICombined)$' -count=1` 校验[四套 AI 拓扑](../examples/ai-topologies.md)、生成结果、四套与七套环境合并重载、逐 Leaf 地址和同轨路径。浏览器场景再模拟 HCA 单口、整卡、Leaf、Spine、Core 和整平面离线，核对同轨备用地址、剩余路径、400G 出口及负载偏斜。演练仅修改页面上的候选路径计算，不改变设备状态。

## 拓扑计算与拥塞告警

[拓扑计算与拥塞推断](../docs/topology-and-congestion.md)列出 32、64、96、128 台交换机的拓扑核算、多点拥塞验证及密集流量的性能边界。常规测试包含 `TestCongestionScale`。单独运行密集压力测试可使用 `go test -run '^$' -bench '^BenchmarkDenseCongestion$' -benchtime=1x -benchmem ./internal/controller`。

拓扑测试只向计算模块提供模拟接口和 LLDP 邻居，打乱设备和邻居上报顺序后，逐条对照原始规划核验交换机角色、平面、轨道、物理卡、成员口及上联。

| 测试场景 | 核对结果 |
| --- | --- |
| 双平面与多轨道 | `pilot` 和 `multirail` 的接入端口及上联与规划一致 |
| 聚合与并行上联 | `lab-32x16` 的 65 条接入、64 条上联及 `hca-512` 的 512 条接入、512 条上联分别保留 |
| 单向、重复和冲突的邻居记录 | 缺少反向确认的交换机上联退出拓扑，恢复后重复上报只计一次。多个交换机声称连接同一静默备用口时保留待确认 |
| ECN 分级与恢复 | 首个新增标记触发 L1，连续第 2、3 个周期升级到 L2、L3。连续三个有效正常周期恢复，采样中断不算恢复 |
| 同一台 Leaf 的 16 入 8 出 | `TestCongestionBurst16x8` 回放 80 Gbps 常稳流量和 20 Gbps 突发，验证跨采样边界、每个出口独立升级及归档、候选排序和贡献区间 |
| 单点拥塞影响多条路径 | `leaf-a0 Eth1/33` 在 32 台服务器间关联 192 对主机、432 条候选物理路径。一个 LACP 成员退出后减至 384 条，主机对数量不变 |
| 拥塞快照与候选入口 | 同批冻结全设备端口，按重叠时段和其他出口活动排列全部可能性，默认展开前三项。计数不完整或对端不匹配的入口不参与推测，恢复后原快照仍可查询 |

在 32 台服务器的示例中，8 台本地服务器有 9 个活动接入口。指定一条拥塞上联后，远端 24 台服务器各有两条连接同一 Spine 的上联，合计 9 × 24 × 2 = 432 条候选路径。仿真器在该端口生成 6 条有独立计数的发送路径，这些计数仅供对照，不参与候选入口推测。详见[仿真告警快照](lab/README.md#拥塞快照)。

## 跨交换机拥塞溯源

运行 `go test -count=1 -v ./internal/controller -run 'TestCongestionTrace|TestTrace|TestTransfer|TestIngress'`。测试通过双向 LLDP 还原三层网络，错峰 250 毫秒采样。只有告警端口提供完整队列遥测，其余端口提供收发计数和接线。验证恢复后仍能读取相同的冻结分支。

| 场景 | 推导过程 | 交换机级数 |
| --- | --- | ---: |
| NIC | 本机网卡停止 | 0 |
| LeafUplink | Leaf → 网卡 | 1 |
| Spine | Spine → Leaf → 网卡 | 2 |
| LeafDownlinkLocal | 目的 Leaf → 同 Leaf 网卡 | 1 |
| LeafDownlinkRemote | 目的 Leaf → Spine → 源 Leaf → 网卡 | 3 |
| Core | Core → Spine → Leaf → 网卡 | 3 |
| SpineAcrossCore | 目的 Spine → Core → 源 Spine → 源 Leaf → 网卡 | 4 |
| LeafAcrossCore | 目的 Leaf → Spine → Core → Spine → 源 Leaf → 网卡 | 5 |

`TestTraceSharedCore` 校验同平面同轨道经过共享 Core 跨 Pod 的回溯，以及远端发送中断时的停止位置。`TestSinglePodLab/dense_trace` 在 128 台八卡服务器的规划中让所有端口同时收发，验证保留告警出口的完整候选集，并标记未展开的分支。

浏览器还会核对 5 台交换机和两端网卡间的 6 条接线，并确认跨 Pod 只展示经过 Core 的路径。

同时覆盖非活动成员、并行上联、回环、接线变化、采样中断、不同时段的流量、不可行矩阵、共享链路贡献范围和超过三个候选入口的情形。浏览器回归还会在手机宽度依次展开 Core、Spine、Leaf，核对终止网卡、拓扑两种方向的路径高亮及返回快照。

## 浏览器场景矩阵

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

无损参数测试覆盖五种拓扑下的节点全卡共享、交换机端口启用范围与批量选择、ECN 阈值校验、目标保存与刷新、PFC 默认保持与显式开启、RDMA 与 PFC 使用不同优先级及不同端口的保存与回读。执行 `go test -v ./internal/controller -run QoS` 可单独验证规划目标、令牌、版本冲突及网卡和交换机的仿真变更流程，包括队列基线漂移、拒绝自审批、排空确认、响应丢失、回读和幂等回滚。


运行 `go test -count=1 ./... -run "TestBond|TestSwitchServerBondPair"` 验证同卡双口、跨卡、重复成员、占用、四口卡、虚拟功能口和缺少标识的处理，并验证复扫改变卡归属时拒绝下发。节点预检使用临时 sysfs 目录。

网卡、VLAN 与地址测试覆盖网卡与 Bond 主接口、VLAN 边界、IPv4/IPv6 多地址、保存刷新和移除。运行 `go test ./internal/controller -run 'ServerNetwork|QoS'` 验证地址冲突回滚、接口归属和 RDMA 优先级与 PFC 独立保存。运行 `go test ./internal/driver/linux -run LinuxLogicalInterfaces` 使用模拟的 iproute2 JSON 验证主接口、VLAN 父接口和双栈地址采集。上述测试均不写入硬件。

浏览器还检查两种拓扑方向，首次加载应为纵向。双卡场景检查折叠菜单、「关于 GoRoCE」、切换语言与刷新、管理员认证、令牌签发与编辑、撤销、退出登录和重新认证。运行 `go test ./internal/controller -run TestAccessPermissions` 验证令牌越权、过期、撤销和明文不出现在列表中。

`go test ./internal/controller -run TestLoginAndOperations` 验证会话登录、注销、撤销、权限变更即时生效、审计过滤与游标分页、敏感信息不出现在审计结果中。浏览器覆盖登录后刷新、中英文审计入口与时间筛选、设备搜索与批量选择、服务器和交换机网络接口间的双向跳转、旧 LLDP 链接和端口高亮。

`go test ./cmd/goroce ./internal/controller -run 'TestBrowserAccess|TestLocalTokenReset'` 核对匿名访问拦截、浏览器登录与退出、跨站写入拒绝、独立 API 认证和临时文件下的管理员令牌重置。浏览器场景从「实时性能」深链接进入登录页，登录后验证端口指标、告警、设备诊断及退出后的 API 拒绝。

运行 `go test -count=1 ./... -run 'TestScriptOnboarding|TestLegacyManaged|TestCredentialLifecycle|TestLosslessVLAN|TestApplyNIC'` 可单独验证节点脚本、凭据和无损配置。脚本测试使用临时 HOME、回环 HTTPS 和测试 SSH 服务，覆盖单次使用、批量 ZIP、撤销和自动扫描。网卡测试使用临时 sysfs 及命令模拟，覆盖无 VLAN 的 PF、Bond 成员、VF 排除、DSCP、PFC、NP/RP、ToS、重复执行和回滚，不修改本机网络。
