# GoRoCE 接线、VLAN 与 VRF 部署

按 167:8083 的两套 2,048 卡规划核对。[GoRoCE1 · Core2Core](goroce-core-core.xlsx) 使用 `g1-`，两区各有 8 台 Core。[GoRoCE2 · Core2Spine](goroce-deployment.xlsx) 使用 `g2-`，8 台 Core 集中在 Z1。两套环境独立，禁止互相建邻。

[四平面路由核查](goroce-route-audit.md) · [部署顺序](goroce-deployment.md) · [地址规划](goroce-address-plan.md) · [BGP](goroce-bgp.md)

**保留 Leaf 本地接入 VLAN。** 同一台 Leaf 的 32 个 HCA 端口共用一个 VLAN 和一个 SVI。每个 Leaf 的 VLAN 独立，A/B 不桥接。上联通过三层路由承载业务 /32，高可用依赖双侧绑定、撤路和端侧换路。

## 配置边界

每 Pod 1,024 张卡，两 Pod 共 2,048 张。每台主机的 16 条线必须全留在本 Pod，Leaf 的 32 条上联也必须全留在本 Pod。GoRoCE1 跨区走 Spine → Core → Core → Spine，GoRoCE2 走 Spine → Core → Spine。不得跨 Pod 接主机、延伸 VLAN 或直连 Spine。

| 链路 | 物理端口 | VLAN 与三层模式 | VRF |
|---|---|---|---|
| HCA → Leaf | 卡口 1 接 A，2 接 B，Leaf 1–32 | HCA 发无标签帧，Leaf 设 access/PVID，本机 SVI 配 /25 网关 | 每台 Leaf 仅一个业务 VRF |
| Leaf → Spine | Leaf 33–64 对应 Spine 01–32，Spine 1–32 对应 Leaf 01–32 | 单根 100G 独立路由口，无标签 /31，不配 LACP 或业务 trunk | 继承该 Leaf 的平面和轨道 |
| Spine 预留 | 33–64 | 保持未启用，扩容时重算地址与收敛比 | 无 |
| GoRoCE1 Spine → Core | Spine 65–68 接本区同侧 Core，Z1 为 01–04，Z2 为 05–08。Core 1–32 接本区 Spine | 每根 400G 建 8 个 dot1q 路由子接口，各用独立 /31 | 3000–3007 分别对应本侧 R0–R7 |
| GoRoCE1 Core → Core | 同侧 01↔05、02↔06、03↔07、04↔08。每对 33–64 口按相同口号对接 | 每对 32 根独立 400G 线，每根 8 个带标签 /31，不合并成一个聚合口 | 同侧同轨，逐跳终止 3000–3007 |
| GoRoCE2 Spine → Core | 两区 Spine 65–68 均接 Z1 同侧 Core 01–04。Core 1–32 接 Z1 Spine，33–64 接 Z2 Spine | 每根 400G 建 8 个 dot1q 路由子接口，各用独立 /31 | 3000–3007 分别对应本侧 R0–R7 |

Spine 与 Core 各承载同侧的 8 个 VRF。相同标签可在不同物理线复用。子接口应在本端终止标签，每根线独立路由，禁止将同一标签的不同端口放入公共桥域。不要在父口再配无标签业务 IP。核实平台支持按端口复用标签、VRF 绑定、带标签 MTU 及子接口转发。若平台将标签全局桥接，暂停该设计的上线。

## 每台 Leaf 的分配

| Pod / 平面 | Leaf 范围 | 接入 VLAN | 每轨的 VRF | R0 首台 SVI |
|---|---|---|---|---|
| Z1-PA | leaf-g1-a101…a132 | 1801–1832 | A-R0…A-R7 | 10.166.0.1/25 |
| Z1-PB | leaf-g1-b101…b132 | 1901–1932 | B-R0…B-R7 | 10.166.32.1/25 |
| Z2-PA | leaf-g1-a201…a232 | 2801–2832 | A-R0…A-R7 | 10.166.64.1/25 |
| Z2-PB | leaf-g1-b201…b232 | 2901–2932 | B-R0…B-R7 | 10.166.96.1/25 |
| Z1-PA | leaf-g2-a101…a132 | 1101–1132 | A-R0…A-R7 | 10.160.0.1/25 |
| Z1-PB | leaf-g2-b101…b132 | 1201–1232 | B-R0…B-R7 | 10.160.32.1/25 |
| Z2-PA | leaf-g2-a201…a232 | 2101–2132 | A-R0…A-R7 | 10.160.64.1/25 |
| Z2-PB | leaf-g2-b201…b232 | 2201–2232 | B-R0…B-R7 | 10.160.96.1/25 |

每行按轨道顺序分成 8 组，每组 4 台 Leaf。沿用[地址下标](goroce-address-plan.md#按编号复算)，接入 VLAN 为 `起始值 + 1000*p + 100*s + i`，GoRoCE1 从 1801 起，GoRoCE2 从 1101 起。例如 Z1-PA 的 R1 分别用 1805–1808 和 1105–1108。该轨道在 Spine–Core 上的标签为 3001。接入 VLAN 与互联标签分别配置。

## R0 开通实例

### GoRoCE1

1. Z1 的 node-g1-001 和 Z2 的 node-g1-129 分别接 leaf-g1-a101 和 leaf-g1-a201 的 1 口，使用 VLAN 1801、2801。各自 SVI 为 10.166.0.1/25、10.166.64.1/25。两张业务卡的 A 口均为 enp17s0f0。
2. 两台 Leaf 的 33 口各接本地首台 Spine 的 1 口。两台 Spine 的 65 口分别接 core-g1-a01、core-g1-a05 的 1 口。两个 Core 的 33 口对接。按 [A-R0 邻居表](goroce-bgp.md#r0-逐跳实例)配置，三段 400G 各自在标签 3000 上终结一个 /31。
3. 在 34–64 口上逐口核对其余 31 条 Core 对接线。PB 用 enp17s0f1 和 VLAN 1901、2901，改用 core-g1-b01、core-g1-b05 和 B-R0。两侧均使用 3000，分别查表。
4. 同 Leaf 的 001 ↔ 002 用同一接入 VLAN。001 ↔ 033 在 Z1-PA 由 VLAN 1801 到 1802，经 Z1 Spine 路由。001 ↔ 129 由 1801 到 2801，需经过两台 Core。三条路径均不得把接入 VLAN 带到上联。

### GoRoCE2

1. 在 leaf-g2-a101、spine-g2-a101、core-g2-a01、spine-g2-a201、leaf-g2-a201 创建 A-R0。按设备要求先绑定 VRF，再配 IP。确认无跨 VRF 路由导入。
2. 在两台 Leaf 分别创建 VLAN 1101 和 2101，端口 1–32 仅加入各自接入 VLAN。SVI 依次为 10.160.0.1/25 和 10.160.64.1/25。两端的 1 口分别连接 node-g2-001 和 node-g2-129 的 enp17s0f0。
3. 两台 Leaf 的 33 口分别连接本 Pod 首台 Spine 的 1 口，使用无标签三层模式。两台 Spine 的 65 口各建标签 3000 的子接口，对接 core-g2-a01 的 1 口和 33 口同标签子接口。逐跳地址见 [R0 邻居表](goroce-bgp.md#r0-逐跳实例)。
4. 按工作簿补齐其余上联。B 侧独立建立 B-R0，改接 enp17s0f1、两端 B Leaf 的 1 口及 B 专属 Spine/Core。接入 VLAN 为 1201、2201，互联仍用 3000。
5. 查 VLAN 成员、接口 VRF、LLDP 和双端计数。接入口抓包应无标签，Leaf–Spine 不应出现接入 VLAN，Spine–Core 的 R0 流量应带 3000。测试时确保相邻 VRF 无该业务流量。

## 邻居与代理

[HPN 论文第 4 节](https://cs.stanford.edu/~keithw/sigcomm2024/sigcomm24-final878-acmpaginated.pdf)介绍了双侧 ARP 学习、代理 ARP 与主机路由撤销。GoRoCE 使用独立 A/B 路径，需在实际网卡及交换机上验证以下行为。

- 将主机、物理卡、网口、Leaf 接入口、VRF 与业务 IP 做精确绑定。仅学到接入 /25 的 ARP 时，不具备发布业务 /32 的条件。
- 校验源端绑定、目标同轨有效路径和下一跳后，入口 Leaf 用本机代理 MAC 响应业务 ARP。同 Leaf 也需避免目的 HCA 直接抢答，检查代理抑制、同 SVI 转发和重定向行为。
- node-g1-001 的 R0 在 A/B 上应分别解析到 `02:47:02:01:00:01`、`02:47:02:01:00:21`。node-g2-001 的 R0 在 A/B 上应分别解析到 `02:47:02:00:00:01` 和 `02:47:02:00:00:21`。这些是入口 Leaf 的规划代理值，需与现场实现核对。不要写成 HCA 的硬件 MAC 或 LACP system ID。
- 本地绑定消失时撤销相应主机路由。只有上层路径中断时保留本地绑定，停止为不可达目标应答。已有邻居缓存可能继续吸引流量，须实测缓存刷新与源端切换。

**回退单条轨道时**，先停止本批业务发布并确认远端撤路，随后移除此轨的代理、路由子接口和接入配置。检查共用 400G 父口的其余七个子接口和邻居仍正常。完整流程见[联调与回退](goroce-deployment.md#联调与回退)。
