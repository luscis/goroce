# GoRoCE、HPN、ROFT 与 Rail-only

## 六套对照环境

8083 同时提供 [GoRoCE1 · Core2Core](https://192.168.236.167:8083/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g1-a01) 与 [GoRoCE2 · Core2Spine](https://192.168.236.167:8083/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g2-a01)，另有 [GoRoCE3 · Per-Node BGP](https://192.168.236.167:8083/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g3-a01&device=node-g3-001)。前两套分别使用 [GoRoCE1 逐口表](../docs/goroce-core-core.xlsx)和 [GoRoCE2 逐口表](../docs/goroce-deployment.xlsx)。参见[同规模五方案和建设成本](../docs/goroce-comparison.md)。

[GoRoCE 双 Pod 部署手册](../docs/goroce-deployment.md) · [逐端口地址、VLAN 与 BGP 工作簿](../docs/goroce-deployment.xlsx) · [工作簿生成器](goroce-deployment.py)

8083 按**每 Pod 128 台服务器、每台 8 张物理 HCA** 比较。R0–R7 每轨一张卡。双口卡只计一次。三种 GoRoCE 各有两个 Pod，另三种模型各一个。CE1、CE2、CE3 分别使用 `g1-`、`g2-`、`g3-` 前缀。旧版 CE2 拓扑书签中的 `ha-` 会自动映射为 `g2-`。

| 方案 | Pod | 服务器 | HCA / 接入端口 | Leaf / Spine / Core | Leaf–Spine 线 | Spine–Core 线 |
|---|---:|---:|---:|---:|---:|---:|
| [GoRoCE1](goroce.yaml) | 2 | 256 | 2,048 / 4,096 | 128 / 128 / 16 | 4,096 | 512 |
| [GoRoCE2](goroce-core-spine.yaml) | 2 | 256 | 2,048 / 4,096 | 128 / 128 / 8 | 4,096 | 512 |
| GoRoCE3 | 2 | 256 | 2,048 / 4,096 | 128 / 128 / 8 | 4,096 | 512 |
| [HPN](hpn.yaml) | 1 | 128 | 1,024 / 2,048 | 64 / 64 / 0 | 2,048 | 0 |
| [ROFT](roft.yaml) | 1 | 128 | 1,024 / 1,024 | 32 / 32 / 0 | 1,024 | 0 |
| Rail-only | 1 | 128 | 1,024 / 1,024 | 8 / 0 / 0 | 0 | 0 |

GoRoCE1 另有 256 条 Core–Core 线。`--showcase` 合计 1,152 台服务器、1,000 台交换机、17,152 条交换机间链路。固定的 [64 台 Rail-only](rail-only.yaml) 和 [512 台双 Pod](dual-pod-ha.yaml) 仍可用于离线对照。比较成本时还需计入双口卡的第二个端口和 400G 互联，等卡数并不保证总带宽相同。

## 接线与 VLAN 边界

- **GoRoCE、HPN**。每张 HCA 的 1 口接 A、2 口接 B。每 32 台服务器同一轨道共用一对独立 Leaf。每台 Leaf 的 1–32 口接 HCA，33–64 口各接一台 Spine。每个 Pod 的两个平面各有 32 台 Spine。业务 VLAN 仅在 Leaf 本地使用，不向 Spine 延伸。Leaf–Spine 每条链路独立一个无标签三层 /31，用直连地址建立 eBGP。
- **GoRoCE 跨 Pod**。按 [POD1-A、POD1-B、POD2-A、POD2-B](../docs/goroce-route-audit.md) 四个物理平面验收，跨轨只允许端节点内部中转。主机和平面内的 Leaf–Spine 链路不能跨 Pod。所有跨 Pod 业务都必须经过 Core。每 Pod 每平面使用 32 台 Leaf。每台 Spine 的 1–32 口接 Leaf，33–64 口预留，65–68 口接同侧 4 台 Core。GoRoCE1 每台 Core 的 1–32 口接本地 Spine，33–64 口接对端配对 Core。GoRoCE2 和 GoRoCE3 每台 Core 的 1–32 口接 Z1 Spine，33–64 口接 Z2 Spine。Core–Core 和 Spine–Core 每根 400G 线分成 8 个独立的路由子接口，链路本地标签 3000–3007 只用来区分轨道 VRF，不桥接接入 VLAN。
- **ROFT**。保留单端口、单平面基线。32 台 Spine 的 SVI 和 HCA 共用对应 Leaf 的 VLAN，跨 Leaf 路由。需单独核实同一 SVI 入出时的硬件转发和重定向抑制。
- **Rail-only**。每轨一台 128 口交换机，没有跨轨上联或 BGP。R0–R7 使用 VLAN 1601–1608，8083 每轨一个 `10.164.r.0/24`，主机尾号为 1–128。跨轨中转依赖通信库和机内互连。参考 [Rail-only 论文第 IV 节](https://arxiv.org/abs/2307.12169)。

## CE3 主机 eBGP 与 BFD

CE3 沿用 CE2 的逐端口接线。Z1 的 8 台 Core 直连两区同侧 Spine，Spine–Core 使用 10.169.0.0/16 中的 /31。Node 的独立四字节 ASN 为 4200000000 加主机序号。每台 Node 有 8 张双口 HCA，按接入地址与两侧 Leaf SVI 建立 16 条 eBGP 会话并启用 BFD。全网增加 4,096 条接入会话，共 12,288 条。每台 Leaf、Spine、Core 分别有 64、64、512 条会话。

每张卡只向两个接入邻居发布自己的业务 /32，Leaf 按端口、源 ASN 和精确前缀过滤。Leaf 向 Node 发布同轨其他业务 /32，下一跳设为本侧 SVI，包括同 Leaf 的目的。Node 只解析网关 MAC，禁止跨轨、跨平面转发。A/B 是两条候选路径，实际主备或等价选路由主机策略决定。

在拓扑点选 `node-g3-001`，打开「地址、路由与 BGP」。在「业务路由」搜索 `node-g3-129 A-R0`，目标为 10.194.4.1/32，下一跳为 10.168.0.1，预期 AS_PATH 为 `65101 65011 65000 65021 65229 4200000129`。回到全网并选择对端 Pod，模拟目标 R0/A 的 eBGP 会话中断，核对 A 撤路、B 经 10.168.32.1 接管。这里只展示收敛后的规划，不测量 BFD 定时器、实际转发表或 RDMA 恢复。

要保留两端接入会话，在「Fabric 故障演练」选择 `R0 / A · leaf-g3-a201` 断开其全部上联。核对 129 的 R0 由 B 接管，再把目标切到 161，确认同一故障下另一台 Leaf 仍双侧可达。跨 Pod 出口中断和恢复步骤见 [CE3 远端 Fabric 故障与逐目的切换](../docs/roce-fabric-design.md#ce3-远端-fabric-故障与逐目的切换)。

独立示例 `--profile goroce3` 与 CE2 的独立清单共用编址规则，使用短设备名。合并示例使用下表的独立地址池。`goroce3-bgp.csv` 的 `bfd` 和 `node_export` 列记录接入会话的 BFD 与发布白名单。

## 同 IP 主机路由与邻居接管

以下代理 ARP 机制适用于 CE1、CE2 和 HPN。

[HPN 论文第 4 节](https://cs.stanford.edu/~keithw/sigcomm2024/sigcomm24-final878-acmpaginated.pdf)描述了非堆叠双 ToR、定制 LACP、双侧邻居学习、主机路由撤销和代理 ARP。不同双 ToR 组之间采用三层互联。论文没有规定所有接口必须去掉 VLAN。这里选择把故障切换放到主机路由层，保留接入隔离，取消业务 VLAN 跨 Leaf–Spine 的依赖。

每张双口 HCA 的两个 `serviceip` 值必须相同，其他物理卡不得复用该地址。每个 Leaf 使用独立 `proxymac`。业务 /32 和接入接口的 IP 分离。示例中的代理 MAC 是本地规划值，不代表设备实测 MAC 或 LACP system ID。

1. 以规划中的端口和业务 IP 模拟有效的邻居学习。每侧 Leaf 仅为预期绑定生成本轨的 /32。每个平面在自己的 VRF 内传播，禁止路由跨轨泄漏。
2. 只要本侧两端邻居都有效且有同平面同轨路径，入口 Leaf 就用自己的 MAC 代理应答，回程同理。即便同 Leaf，业务 IP 也通过代理解析，避免依赖对端 HCA 的旧 MAC。
3. 单口、单侧邻居或 Leaf 故障时，失效侧删除该绑定并撤销对应 /32。另一侧用同一业务 IP 接管。仅上层路径丢失时保留本地邻居，但停止为不可达路径提供代理应答。整卡失效时两侧撤销，不跨轨回退。
4. 选择「无故障」重新模拟双侧学习。控制器按本次请求的计划和故障条件计算结果，每次演练互相独立，不修改真实 ARP 表、BGP 邻居或主机网卡。生产接入还需验证主机双侧 ARP、交换机代理及撤路能力、通信库对 GID 和 QP 恢复的支持。

## 五种路由方案的 VLAN、地址及 eBGP

| 8083 环境 | 接入 VLAN | 接入地址池 | Leaf–Spine | 业务 /32 |
|---|---|---|---|---|
| GoRoCE1 Z1 A / B | 1801–1832 / 1901–1932 | 10.166.0.0/19、10.166.32.0/19 | 从 10.172.0.0/16 分配 /31 | 从 10.193.0.1 起 |
| GoRoCE1 Z2 A / B | 2801–2832 / 2901–2932 | 10.166.64.0/19、10.166.96.0/19 | 同上，独立 /31 | 从 10.193.4.1 起 |
| GoRoCE2 Z1 A / B | 1101–1132 / 1201–1232 | 10.160.0.0/19、10.160.32.0/19 | 从 10.170.0.0/16 分配 /31 | 从 10.192.0.1 起 |
| GoRoCE2 Z2 A / B | 2101–2132 / 2201–2232 | 10.160.64.0/19、10.160.96.0/19 | 同上，独立 /31 | 从 10.192.4.1 起 |
| GoRoCE3 Z1 A / B | 3201–3232 / 3301–3332 | 10.168.0.0/19、10.168.32.0/19 | 从 10.173.0.0/16 分配 /31 | 从 10.194.0.1 起 |
| GoRoCE3 Z2 A / B | 3401–3432 / 3501–3532 | 10.168.64.0/19、10.168.96.0/19 | 同上，独立 /31 | 从 10.194.4.1 起 |
| HPN A / B | 1401–1432 / 1501–1532 | 10.163.0.0/19、10.163.32.0/19 | 从 10.171.0.0/16 分配 /31 | 从 10.176.0.1 起 |
| ROFT A | 1301–1332 | 10.162.0.0/19 | 在对应 Leaf 的 /25 内建邻 | 无 |

每轨保留一个 /22，按 Leaf 依次分配 /25。沿用原端口地址，偏移 +1 为网关，+40 到 +71 给 32 个 HCA 接口。GoRoCE 和 HPN 的 `leafips`、`spineips` 分别记录每根三层上联的两个地址。独立文件用短设备名，GoRoCE1、HPN 和 ROFT 的独立清单从 10.160.0.0 规划接入地址。不同清单须通过生成脚本合并。

GoRoCE 每 Pod 每平面 Spine 共用 ASN，分别为 65011、65012、65021、65022。每个 Leaf 独立 ASN。三种方案各有 4,096 条 Leaf–Spine 和 4,096 条 Spine–Core 邻接。GoRoCE1 的 Z1、Z2 Core 分别使用 AS 65000 和 65001，Spine–Core 从 10.167.0.0/16 分配 /31，另有 2,048 条 Core–Core 邻接使用 10.165.0.0/16。GoRoCE2 的集中 Core 使用 AS 65000，Spine–Core 从 10.161.0.0/16 分配 /31。每个业务 /32 在 A、B 各有一条发布路径。仅允许本轨有效主机前缀，Core 只向对侧 Pod 转发。不得把接入网段汇总成覆盖失效业务 IP 的兜底路由。

## 双端切换与负载验收

在「VLAN 与地址规划」选全部平面、全部轨道，选择不同服务器。GoRoCE 可点击「选择对端 Pod」。GoRoCE1 从 node-g1-001 到 node-g1-129，R0 业务 IP 为 10.193.0.1 和 10.193.4.1。下表以 GoRoCE2 为例，从 node-g2-001 到 node-g2-129，R0 业务 IP 为 10.192.0.1 和 10.192.4.1。A/B 接入地址不同，业务前缀相同。

| 模拟离线 | 应看到的结果 |
|---|---|
| 目标端 R0/A 邻居失效 | 接线仍为 16/16。业务 A 撤销目标 /32，B 接管，仍有 8/8 轨 |
| 源端 R0/A 单口或 leaf-g2-a101 | R0 仅 B 可用，业务 IP 保持不变 |
| 源端 hca-0 整卡 | R0 双侧均不可用，剩 7/8 轨 |
| core-g2-a01 | A 有 3 个 Core、B 有 4 个，每台有 32 × 32 种 Spine 组合。A 出口降至 38.4 Tb/s，两侧邻居仍在 |
| 仅 POD1-A | POD2-A 内 129 ↔ 161 仍可达。001 ↔ 129 仅走 B 侧 Core |
| 两个 Pod 的 A 侧 | B 保留 8 条轨道。跨 Pod 占比 10%、峰均比 1 时，需求转移后为 20.48 Tb/s，余量 30.72 Tb/s |

每 Pod 每平面接入 1,024 × 100G = 102.4 Tb/s。每平面跨 Pod 出口为 32 × 4 × 400G = 51.2 Tb/s，收敛比 2:1。正常两平面合计 102.4 Tb/s，单台 Core 下线后合计 89.6 Tb/s。按每台 Core 两侧存活物理线速的较小值求和，每条物理链路只计一次。每平面需求按整个源 Pod 的接入线速乘以输入占比计算。峰均比由用户输入，出口上限除以该比值可估算偏斜下的余量。以上不含协议开销和重传。反向需交换两端重新计算。

控制器提供只读接口 `GET /api/v1/topology/hpn`。传入 `from`、`to` 以及可选的 `device`、`plane` 或 `host` 配合 `port`、`card`、`neighbor`，可复核每轨每侧的学习、路由和代理 MAC 状态。用新版控制器的 `pod=pod-g2-01&plane=A` 只模拟 POD1-A 故障。独立清单改用 `pod=pod-01`。仅传 `plane=A` 会影响所有 Pod 的 A 侧。接口与拓扑页使用相同的登录授权边界，仅用于规划演练。

## 复现和导出

```sh
mkdir -p build/ai-topologies
python3 examples/ai-topologies.py --showcase --csv-dir build/ai-topologies/showcase > build/ai-topologies/showcase.yaml
python3 examples/ai-topologies.py --profile goroce > build/ai-topologies/goroce.yaml
python3 examples/ai-topologies.py --profile goroce --inter-pod core-spine > build/ai-topologies/goroce-core-spine.yaml
make build
python3 examples/ai-topologies.py --profile goroce3 > build/ai-topologies/goroce3.yaml
./goroce check -inventory build/ai-topologies/showcase.yaml
./goroce serve -inventory build/ai-topologies/showcase.yaml -sync-interval 0 \
  -port 18086 -db build/ai-topologies/showcase.db -token-file build/ai-topologies/showcase.token
```

打开[本机立体拓扑](http://127.0.0.1:18086/topology?view=3d)。生成器输出的 `*-bgp.csv` 每行对应一条会话。无标签 /31 的 VLAN 列留空。Spine–Core 同一物理口重复出现的 8 行不能累加带宽。`*-failover.csv` 每行一张物理卡，含两个网口、各自的地址与网关、同轨网段、稳定业务 /32 和两侧代理 MAC。Rail-only 不生成 BGP 表。

自定义模型或规格见[拓扑工具](topology-tool.md)。`--combined` 仍用于七套历史对照，其中保留 4,096 HCA 双 Pod 和 512 HCA Rail-only。原双 Pod 逐 Leaf /26 设计见[历史规划](../docs/dual-pod-leaf-bgp.md)。
