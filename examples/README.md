# 双平面 HCA 规划

## 按规格制作拓扑

[拓扑工具与参数说明](topology-tool.md)支持用服务器数或物理 HCA 总数定规模，校验端口、速率和接线后输出 YAML、CSV 和 JSON。

```sh
python3 examples/ai-topologies.py --model goroce --hcas 2048 \
  --leaf 64x100G --spine 64x100G+4x400G --core 64x400G --check-only
```

## AI 网络独立示例

[GoRoCE 双 Pod 部署手册](../docs/goroce-deployment.md) · [逐端口地址、VLAN 与 BGP 工作簿](../docs/goroce-deployment.xlsx) · [工作簿生成器](goroce-deployment.py)

[Rail-only 八轨](rail-only.yaml) · [GoRoCE1 Core2Core](goroce.yaml) · [GoRoCE2 Core2Spine](goroce-core-spine.yaml) · [五方案对比](../docs/goroce-comparison.md) · [4,096 HCA 满配对照](dual-pod-ha.yaml) · [HPN 双端口](hpn.yaml) · [ROFT 单端口](roft.yaml) · [导入、故障演练和 BGP 邻居导出](ai-topologies.md)

Rail-only 每轨独占一台交换机，8083 使用 128 口，离线小规模清单使用 64 口。其余三种方案按 Leaf 划分接入 VLAN 并规划 eBGP。双 Pod 高可用和 HPN 允许同一张 HCA 的两个端口分接 A、B 两个平面，按轨道和平面分别核对路径。

[生成五套对照环境](ai-topologies.md#五套对照环境)使用 `--showcase`，每 Pod 1,024 HCA，两种 GoRoCE 各 2,048 HCA。HPN 与 GoRoCE 使用 Leaf 本地接入 VLAN、独立三层 /31 上联和稳定业务 /32。另可用 `--combined` 生成全部七套。

## 原有单端口示例

双 Pod 按 Leaf 划分 VLAN 时，参见[独立 VLAN 与 eBGP 设计](../docs/dual-pod-leaf-bgp.md)和[逐端口地址表](../docs/dual-pod-leaf-bgp.xlsx)。该方案沿用 4096 HCA 示例的接线，另行分配每台 Leaf 的子网。下方 YAML 仍采用每轨一个 VLAN。

每个示例独立导入。容量按物理 HCA 卡数统计，每卡使用一个端口。每台服务器都接入本 Pod 的全部轨道。

| 清单 | Pod | 每 Pod 服务器 | 每台 HCA | Leaf | Spine | Core | Leaf–Spine 线 | Spine–Core 线 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| [512 HCA](hca-512.yaml) | 1 | 256 | 2 | 16 | 32 | 0 | 512 | 0 |
| [2048 HCA](hca-2048.yaml) | 1 | 256 | 8 | 64 | 32 | 0 | 2048 | 0 |
| [4096 HCA](hca-4096.yaml) | 2 | 256 | 8 | 128 | 64 | 2 | 4096 | 128 |

## 导入和切换

```sh
for file in examples/hca-*.yaml; do ./goroce check -inventory "$file"; done
python3 examples/hca-plans.py --combined > /tmp/hca-environments.yaml
./goroce serve -inventory /tmp/hca-environments.yaml -db hca-examples.db -sync-interval 0
```

合并清单按接线分成三个环境，设备名带容量编号。在环境菜单中选择对应分组，可编辑环境名称。双 Pod 的两端经 Core 相连，属于同一环境。独立 YAML 保留简短设备名。运行 `python3 examples/hca-plans.py` 可重新生成三份文件。另一个脚本 `servers-2048.py` 按服务器数生成，八卡配置共 16,384 张 HCA。

## 轨道、地址和连通性

每轨 8 台 Leaf，每台下接 32 张卡，上行至本平面 16 台 Spine，每台两条链路。偶数轨道走 A，奇数轨道走 B。双卡取下表前两行。单 Pod 只取 Pod 01 列。双 Pod 内复用 VLAN 编号，使用独立广播域和不重叠子网。

| 轨道 | 平面 | VLAN | Pod 01 | Pod 02 |
|---|---|---:|---|---|
| R0 | A | 120 | 10.120.0.0/23 | 10.120.2.0/23 |
| R1 | B | 121 | 10.121.0.0/23 | 10.121.2.0/23 |
| R2 | A | 122 | 10.122.0.0/23 | 10.122.2.0/23 |
| R3 | B | 123 | 10.123.0.0/23 | 10.123.2.0/23 |
| R4 | A | 124 | 10.124.0.0/23 | 10.124.2.0/23 |
| R5 | B | 125 | 10.125.0.0/23 | 10.125.2.0/23 |
| R6 | A | 126 | 10.126.0.0/23 | 10.126.2.0/23 |
| R7 | B | 127 | 10.127.0.0/23 | 10.127.2.0/23 |

每个 /23 的前、后半段分别使用尾号 1–128。在合并清单中，各环境的第三个八位组起点分别为 0、2、4，4096 的第二个 Pod 从 6 开始。这样同一控制器内的规划地址也不会重叠。

在「拓扑 → VLAN 与地址规划」选择同一环境的两台服务器。下表使用独立清单的命名，合并后如 `node-4096-001`。

| 端点 | 同轨路径 | 每轨物理选择数 |
|---|---|---:|
| node-001 ↔ node-002 | 同 Leaf | 1 |
| node-001 ↔ node-033 | 同 Pod，经共同 Spine | 16 × 2 × 2 = 64 |
| node-001 ↔ node-257（4096） | 跨 Pod，经源 Spine、Core、目的 Spine | 16 × 16 × 2 × 2 × 2 = 2,048 |

4096 方案中，每台 Spine 的第 65、66 口分别接 core-01 和 core-02，或使用等效独立上联。每台 Core 的 1–16、17–32、33–48、49–64 口依次接 Pod 01 A、Pod 01 B、Pod 02 A、Pod 02 B。Core 只做同平面跨 Pod 三层路由。跨 Pod 至少部署两台 Core。任一台下线后每轨还有 1,024 种物理路径组合。同 Pod 转发不经过 Core。Border Switch 负责外部网络出口，可上接 Spine 或 Core，本例不含外网接线。

规划检查覆盖物理候选和 VLAN 配置。投产前仍需检查二层防环或覆盖网、三层路由、回程、MTU 和实际 RDMA 流量。参见[部署架构](../docs/roce-fabric-design.md)与[仿真检查](../tests/lab/README.md)。
