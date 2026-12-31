# GoRoCE 双 Pod 部署与验收

下文的跨区接线和编号按 **GoRoCE2 · Core2Spine**。GoRoCE1 的 Z1、Z2 各有本地 Core，参见[两种接法与扩容边界](goroce-comparison.md)和[Core2Core 逐口表](goroce-core-core.xlsx)。

[四平面路由核查](goroce-route-audit.md) · [设计依据](roce-fabric-design.md#双-pod-的-vlan-与-ebgp-设计) · [逐端口工作簿](goroce-deployment.xlsx) · [8083 规划控制台](https://192.168.236.167:8083/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-ha-a01)

下表适用于 8083 的 **GoRoCE2** 模型。GoRoCE1 使用 `g1-` 前缀和[独立的地址分配](../examples/ai-topologies.md)，有 272 台交换机、8,960 条物理线、10,240 条 eBGP 邻接。每 Pod 128 台服务器 × 8 张双口卡 = **1,024 张物理 HCA**，两个 Pod 合计 **2,048 张**，共 4,096 个物理端口。上线前按下表从左到右核对。8083 展示规划和故障推演，现场需按设备型号转换配置并采集实测结果。

控制台用 Z 表示 Pod，P 表示平面，R 表示轨道。Z1 对应 `pod-ha-01`，含 Z1-PA 和 Z1-PB。Z2 对应 `pod-ha-02`，含 Z2-PA 和 Z2-PB。工作簿中的 POD2-A 对应 Z2-PA，接口参数仍使用 `pod=pod-ha-02` 和 `plane=A`。选择 `Z2-R0` 可核对 129–256 号服务器在两个本地平面的 R0 接线及所选服务器对的规划路径。

| 顺序 | 手册 | 工作簿 | 全网验收基数 |
|---|---|---|---|
| 1 | [地址规划与主机配置](goroce-address-plan.md) | 设备、HCA端口、业务前缀 | 264 台交换机，4,096 个接入 IP，2,048 个业务 /32 |
| 2 | [接线、VLAN 与 VRF 部署](goroce-vlan.md) | 接入VLAN、HCA端口 | 128 个本地 VLAN，32 个本地平面与轨道组合，8,704 条物理线 |
| 3 | [eBGP 建邻、过滤与撤路](goroce-bgp.md) | Leaf-Spine、Spine-Core、业务前缀 | 4,096 + 4,096 条单跳 eBGP 会话 |
| 4 | [联调与回退](#联调与回退) | 按主机、VRF、端口筛选 | 逐轨验证双向通信、隔离和失效恢复 |

**版本核对。** 合并清单用 `node-ha-001`、`leaf-ha-a101` 等名称。[独立清单](../examples/goroce-core-spine.yaml)对应 `node-001`、`leaf-a101`。工作簿提供名称映射。旧版 4,096 张单口卡的 [/26 表](dual-pod-leaf-bgp.md)以及 4,096 张双口卡的满配示例均不适用。HPN、ROFT、Rail-only 的边界见[五套对照](../examples/ai-topologies.md#接线与-vlan-边界)。

## Pod 隔离要求

POD1-A、POD1-B、POD2-A、POD2-B 分别建模和验收。主机双口都接本 Pod。禁止主机跨 Pod 直连和业务 VLAN 延伸。GoRoCE1 必须经过同侧的一对 Core，GoRoCE2 必须经过一台连接两区同侧 Spine 的集中 Core。现场分别核对物理线、VRF、BGP 来源和硬件下一跳，检查管理网、默认路由和主机转发均不能绕过 Core。

| 检查 | 预期结果 |
|---|---|
| Pod 01 的 001–128 号主机 | 1,024 个不同的主机与卡号组合，2,048 个接入口，均接 pod-ha-01 |
| Pod 02 的 129–256 号主机 | 1,024 个不同的主机与卡号组合，2,048 个接入口，均接 pod-ha-02 |
| 移除全部 Core 链路的离线测试 | 001 ↔ 129 全部 16 个端到端同轨组合不可达，停止代理。001 → 033、129 → 161 各 16 个组合仍可达 |

在仓库根目录运行 `go test ./internal/controller -run '^TestGoRoCE(PodBoundary|PodPlaneOutages|NoFabricRailChange)$' -count=1`。测试在内存副本中移除所有 Core 上联，无需断开现场链路。8083 的单设备演练只能验证单台 Core 故障。

## 开通顺序

1. **冻结变更范围。** 记录规划散列、在网地址和 ASN 占用、端口映射、软件版本、管理通道及配置快照。核实 HCA 双口并行能力、端到端 MTU、RoCE 优先级和拥塞控制策略。约定收敛时间、吞吐下降及作业恢复的验收阈值。
2. **先建隔离域。** 以两 Pod 的 R0 为试点。核对两端线号、速率和 LLDP。按平面建 VRF、子接口和 /31，逐跳测试。建立默认拒绝的进出策略后再启用邻居。HCA 接入口保持关闭，确认无业务路由。
3. **开通两端。** 先启用 node-ha-001 和 node-ha-129 的 R0 双口，确认每侧两条业务 /32 及返回路径。再启用 node-ha-002 和 node-ha-033，补测同 Leaf、同 Pod 跨 Leaf。每批只放行已审核的绑定，检查 R1–R7 无泄漏。
4. **扩到全网。** 分批开通其余主机和轨道。每次记录设备、时间、变更前后邻居、RIB、FIB、代理 MAC、丢包与 RDMA 作业结果。全量数量只适用于全部接线且所有卡双侧学习正常时。

## 联调与回退

在规划控制台选择 GoRoCE → VLAN 与地址规划，源端选 node-ha-001，对端选 node-ha-129。也可在已登录会话中访问[目标端 R0/A 邻居失效演练](https://192.168.236.167:8083/api/v1/topology/hpn?from=node-ha-001&to=node-ha-129&host=node-ha-129&neighbor=enp17s0f0)。每个场景单独执行，恢复基线后再测下一项。

| 单项测试 | 预期状态 | 真机核查 |
|---|---|---|
| 健康基线 | 8 轨、16 个端到端同轨组合可用 | 双向发送，记录服务 IP、出口、代理 MAC、GID 和 QP 状态 |
| 只移除目标 R0/A 邻居，保留物理链路 | 接口仍在线，A 撤销 10.192.4.1/32，B 保留，8 轨可用 | 源 A 口仍在线，验证发送端能改走 B，清除失效代理缓存并检查回程 |
| 源 leaf-ha-a101 下线 | 其 32 个本地绑定在 A 失效，B 的 R0 保留 | 查到失效 Leaf 的邻接已清除，其他轨道不受影响 |
| core-ha-a01 下线 | A 跨 Pod 出口降至 38.4 Tb/s，B 保持 51.2 Tb/s | 核对剩余下一跳和流量偏斜，本地 HCA 邻居应保留 |
| 仅 POD1-A 不可用 | POD2-A 内部业务继续，跨 Pod 仅 B 可用 | 核对 POD2-A 本地路由和代理仍有效 |
| 两个 Pod 的 A 侧均不可用 | B 保留 8 轨，单向跨 Pod 上限 51.2 Tb/s | 核对业务负荷能否由 B 承接 |
| 目标 hca-0 整卡失效 | 两侧均撤销目标 /32，剩 7 轨 | 禁止走管理网、跨轨或使用覆盖路由兜底 |
| 恢复故障 | 重新验证绑定后再发布，双侧各恢复一条有效主机路由 | 复查旧邻居、路由振荡、作业重连和吞吐恢复时间 |

**放行条件。** 依次验证邻居、路由、硬件转发、业务恢复。记录从故障注入到撤路、发送端换路、首个成功 RDMA 请求、吞吐恢复的时间。代理应答或 ping 成功无法证明存量 QP 可以无损恢复。演练结果与真机记录分开保存。

**回退。** 若出现跨轨泄漏、黑洞、地址冲突或作业恢复超出约定阈值，暂停扩容并隔离异常策略或端口。核实另一个平面的可达性和余量，必要时先停作业。排空本批流量，撤销本批 /32 和代理绑定，确认对端 FIB 已清除，再撤本批邻居、子接口、SVI 和主机策略，恢复快照。共享 400G 父接口上仍有其他轨道时保留父口。复核管理连接、原有前缀和双向业务后再解除维护。

## 复现工作簿

从仓库根目录执行。生成器只处理固定的 8083 GoRoCE 规格。自定义规模使用[拓扑工具](../examples/topology-tool.md)重新出表。

```sh
python3 -m venv build/deployment-venv
build/deployment-venv/bin/python -m pip install PyYAML XlsxWriter
build/deployment-venv/bin/python examples/goroce-deployment.py \
  --inter-pod core-spine --out build/goroce-deployment.xlsx --csv-dir build/goroce-deployment/csv
build/deployment-venv/bin/python examples/goroce-deployment.py --inter-pod core-core --out build/goroce-core-core.xlsx
python3 examples/ai-topologies.py --profile goroce --inter-pod core-spine | cmp - examples/goroce-core-spine.yaml
python3 examples/ai-topologies.py --showcase --csv-dir build/showcase > build/showcase.yaml
make build
./goroce check -inventory examples/goroce-core-spine.yaml
./goroce check -inventory build/showcase.yaml
```

工作簿「使用说明」记录合并清单和两份原始 CSV 的 SHA-256。使用 `sha256sum plan.yaml` 或 `shasum -a 256 plan.yaml` 比对部署文件。GoRoCE1 使用 `goroce1-bgp.csv`、`goroce1-failover.csv`，GoRoCE2 使用 `goroce2-bgp.csv`、`goroce2-failover.csv`。若有差异，先核对生成器版本和输入，暂停套用工作簿。
