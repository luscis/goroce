# GoRoCE

简体中文 | [English](README.en.md)

GoRoCE 是面向数据中心 AI 集群的 **RoCE 网络规划与运维平台**。网络工程师可以在上线前比较组网方案、生成逐端口接线表，演练链路故障。接入设备后，运维团队可以核对实际接线，从拥塞告警追溯到服务器网卡。

[本地体验](#本地体验) · [故障演练](#单口故障后业务还能走哪条路) · [Docker 部署](#docker-部署控制器) · [接入设备](#接入设备并发现拓扑) · [操作手册](docs/usage.md) · [下载 Linux 安装包](https://github.com/luscis/goroce/releases/tag/1.0.2-beta)

![GoRoCE1 双 Pod 立体拓扑，Z1 和 Z2 的 Core 交换机按 A、B 平面分别配对互联](docs/images/topology.png)

*GoRoCE1 的两个 Pod 通过 8 对 Core 互联。256 台服务器共接入 2,048 张双口 HCA，使用 4,096 个端口。*

## 使用场景

| 任务 | 在 GoRoCE 中可以做什么 |
| --- | --- |
| 设计与采购 | 按服务器、网卡和交换机规格[生成拓扑](examples/topology-tool.md)，比较端口用量、跨 Pod 出口和[设备成本](docs/goroce-2048.xlsx)。 |
| 施工与验收 | 导出接线、VLAN、地址和 BGP 邻居清单。接入设备后，用两端 LLDP 确认的链路逐口核对施工结果。 |
| 高可用评审 | 选定源和目标，分别模拟端口、整卡和远端 Fabric 故障，查看哪些业务地址仍可达、哪些下一跳被撤销。 |
| 性能排障 | 在「实时性能」按环境查看端口速率、丢弃、ECN 标记和 PFC 告警，沿拥塞路径定位流量来源。 |
| 配置变更 | 对照设备读数检查无损参数，预览变更命令，在仿真环境演练审批、执行和回滚，查阅操作审计记录。 |

## 本地体验

使用 `main` 源码体验六套示例网络，无需连接设备。GoRoCE3（G3）的 **Per-Node BGP** 演练需要从源码构建，已发布的 `1.0.2-beta` 安装包不含此功能。

准备 Go 1.23+ 和 Python 3.9+，在仓库根目录运行以下命令。

```sh
go build -o ./goroce ./cmd/goroce
mkdir -p build/ai-topologies
python3 examples/ai-topologies.py --showcase --csv-dir build/ai-topologies \
  > build/ai-topologies/showcase.yaml
./goroce check -inventory build/ai-topologies/showcase.yaml
./goroce serve -inventory build/ai-topologies/showcase.yaml -sync-interval 0 \
  -port 18086 -db build/ai-topologies/showcase.db -token-file build/ai-topologies/showcase.token
```

在仓库根目录另开一个私密终端，运行 `cat build/ai-topologies/showcase.token`，用该令牌登录[本地 GoRoCE3 拓扑](http://127.0.0.1:18086/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g3-a01)。同目录下的 `goroce3-bgp.csv` 和 `goroce3-failover.csv` 可用于核对邻居和双口地址。

## 单口故障后业务还能走哪条路

G3 采用 **Per-Node BGP**。每台服务器通过同一张 HCA 的 A、B 两口分别与两台 Leaf 建立 eBGP 会话，向两侧发布相同的业务 `/32`。BFD 检测到接入故障后，eBGP 撤销失效侧的路径。

下表以 `node-g3-001` 的第 0 轨（R0）为例，说明接线表中的三个字段。

| 页面字段 | 含义 |
| --- | --- |
| `VLAN 3201` | A 口接入的二层网络编号。B 口使用 VLAN 3301。 |
| `10.168.0.40/25` | A 口 `enp17s0f0` 的接口地址和前缀长度，对端 Leaf 网关为 `10.168.0.1`。B 口地址为 `10.168.32.40/25`。 |
| `10.194.0.1/32` | 这张 HCA 的业务地址。单口故障后，另一口仍可发布同一地址。 |

1. 在「全部平面」下以 `node-g3-001` 为源，点击「选择对端 Pod」，目标为 `node-g3-129`。
2. 在「单卡双口演练」中选择目标的 `R0 · hca-0`，点击「A 口故障」。展开「VLAN 与地址规划」，搜索 `R0`。标题中的 **8/8** 表示八条轨道都还有路径，其中 R0 只剩 B 侧，因此可用的轨道与平面组合降至 **15/16**。
3. 打开「源端路由表」，在「已撤销」与「业务路由」中核对目标 `10.194.4.1/32`。A 侧下一跳 `10.168.0.1` 被撤销，收敛后新流可经 B 侧 `10.168.32.1` 转发。

![Per-Node BGP 演练中，R0 业务地址保持不变，路由表列出去程和回程撤销的 A 侧下一跳和保留的 B 侧下一跳](docs/images/goroce3-routes.png)

每次先点击「恢复」，再对同一对服务器演练其他故障。

| 故障 | 可达轨道 | 如何判断影响范围 |
| --- | ---: | --- |
| R0 整卡故障 | 7/8 | 两个端口同时失效，其他 HCA 不会自动接管 R0 的业务地址。 |
| `leaf-g3-a201` 的全部上联中断 | 8/8 | R0 的接入会话仍在，去往 129 的 A 侧路径消失。把目标改为 161，可看到另一台 Leaf 仍有双侧路径。 |
| 跨 Pod 断 A | 8/8 | 所有轨道都只剩 B 侧。可达轨道数不代表可用带宽。 |
| 跨 Pod 双侧中断 | 0/8 | 两个 Pod 之间不可达。改选同 Pod 的 `node-g3-033`，仍有 8 条轨道可用。 |

演练根据接线和路由规划推算收敛后的路径，不向设备下发配置。BFD 检测时间、路由收敛时间、实际吞吐和已有 RDMA QP 的恢复需要[真机验收](docs/roce-fabric-design.md#ce3-远端-fabric-故障与逐目的切换)。

## 对比 AI 训练与推理网络

通过环境菜单切换[六套规划](examples/ai-topologies.md)。每个 Pod 有 128 台八卡服务器，双口 HCA 计为一张卡。图中 Z 表示 Pod，P 表示平面，R 表示轨道。

| 模型 | Pod 数 | 物理 HCA | 接入方式 |
| --- | ---: | ---: | --- |
| GoRoCE1 · Core2Core | 2 | 2,048 | 两区各 8 台 Core，跨区仅同侧 Core 配对互联 |
| GoRoCE2 · Core2Spine | 2 | 2,048 | Z1 的 8 台 Core 直连 Z2 同侧 Spine |
| GoRoCE3 · Per-Node BGP | 2 | 2,048 | 沿用 GoRoCE2 接线，Node 与 Leaf 建立 eBGP 会话并规划 BFD |
| HPN | 1 | 1,024 | 双口接入两台独立 Leaf，模拟业务 /32 路由与邻居接管 |
| ROFT | 1 | 1,024 | 单平面，每台 Leaf 使用独立 VLAN，跨 Leaf 经 Spine 路由 |
| Rail-only | 1 | 1,024 | 每轨一台专用交换机，同轨二层直达 |

在[本地 GoRoCE1 拓扑](http://127.0.0.1:18086/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g1-a01)中选择 `Z2-R0` 可查看第二个 Pod 的第 0 轨。点「全网」再点「选择对端 Pod」，查看跨区路径。选中设备后打开「地址、路由与 BGP」核对下一跳。

[五种 2,048 卡方案对比与扩容](docs/goroce-comparison.md) · [部署手册](docs/goroce-deployment.md) · [地址规划](docs/goroce-address-plan.md) · [VLAN](docs/goroce-vlan.md) · [BGP](docs/goroce-bgp.md) · [路由核查](docs/goroce-route-audit.md) · [GoRoCE1 逐端口工作簿](docs/goroce-core-core.xlsx) · [GoRoCE2 逐端口工作簿](docs/goroce-deployment.xlsx)

<details>
<summary>只体验 GoRoCE1（无需 Python）</summary>

```sh
go build -o ./goroce ./cmd/goroce
./goroce check -inventory examples/goroce.yaml
./goroce serve -inventory examples/goroce.yaml -sync-interval 0 -db goroce1-demo.db
```

按「获取初始令牌」的提示登录[本地 3D 拓扑](http://127.0.0.1:8080/topology?view=3d)。点击 Node 分组可展开 32 台服务器，选择 `node-001` 和 `node-129` 查看跨 Pod 路径。

</details>

## Docker 部署控制器

安装 Docker 和 Compose v2 后，在仓库根目录以发现模式启动。首次构建会下载基础镜像和 Go 依赖。

```sh
docker compose up -d --build --wait
docker compose exec goroce cat /data/admin.token
```

在私密终端读取令牌，打开[本地控制台](http://127.0.0.1:8080/login)登录。端口被占用时，在启动命令前加 `GOROCE_PORT=18080`，浏览器改用对应端口。Compose 只向宿主机回环地址发布 HTTP。容器中的 `-http-all` 用于端口转发，请勿将明文端口对外开放。

命名卷 `goroce-data` 挂载到 `/data`，保存 SQLite 数据库、控制器私钥、令牌和 SSH 主机公钥。升级时先停服备份整个卷，再执行上面的启动命令。用 `docker compose down` 停服并保留数据，添加 `-v` 会删除数据卷。

镜像支持 Linux AMD64 和 ARM64，包含两种架构的 Join 程序。跨主机 Join 需配置管理网 HTTPS。参见[Docker 部署和验收](docs/docker.md)。

## 接入设备并发现拓扑

停止示例服务后，用独立数据库启动发现模式。`-discover` 根据设备快照推导拓扑，与加载规划文件的 `-inventory` 互斥。

```sh
./goroce serve -discover -db goroce-discovery.db
```

1. 在「设置 → 凭据管理」添加 SSH 凭据，在控制器上核验并保存设备主机公钥。
2. 在「服务器」和「交换机」中选择下表中的驱动，测试连接并扫描。可为同一组设备设置相同的环境标签。
3. 在「拓扑 → 接线发现」核对两端的设备和端口。改线后重新扫描两端并重新计算拓扑，人工对照接线规划。

关闭控制台后，控制器仍会[在后台采集设备数据](docs/usage.md#设备缓存与后台同步)。完整扫描默认每 5 分钟一次，失败时保留上次成功快照。交换机和服务器默认每 2 秒读取一次端口统计。

可用 `-sync-interval`、`-diagnostic-interval` 和 `-sync-parallel` 分别调整完整扫描周期、诊断采样间隔和共享队列并发读取上限（默认 6 台）。前 128 台符合条件的 Onyx 交换机默认[独立错峰采集](docs/usage.md#onyx-独立采集)，可通过 `-switch-collection=false` 切回共享队列。设置 `-sync-interval 0` 可关闭后台采集，改为按需读取诊断和 QoS 数据。

有 `scan` 权限即可在[实时性能](docs/usage.md#按环境查看实时性能)查看后台采样。可按环境对照 HCA 收到的 ECN 标记与 Onyx 交换机端口的 RX、TX 标记。首个有效周期出现新增 ECN 标记即告警。连续 1、2、3 个及以上标记周期分别对应 L1 提示、L2 警告、L3 严重。

## 支持的驱动

### Linux 服务器

| 接入方式 | 适用场景 | 操作 |
| --- | --- | --- |
| 主动加入（推荐） | 批量部署、长期管理、配置下发 | 保存管理地址，在节点执行 Join 脚本。注册成功后控制器通过 SSH 回连并自动扫描 |
| SSH 直连 | 已有服务器、快速接入 | 选择凭据并测试连接。使用 `linux-ssh` 驱动，节点无需安装 GoRoCE |

两种方式都通过 Python 3 和 iproute2 采集硬件、网卡、RDMA、Bond、VLAN、地址和无损参数。LLDP 邻居发现依赖 `lldpd`。

批量接入可使用 [Join 脚本](docs/device-onboarding.md#22-主动加入与批量分发)。所有 Linux 服务器统一使用 `linux-ssh` 驱动。接入方式（`join` 或 `ssh`）和连接状态独立记录。控制器通过 SSH 回连并自动扫描，也可为已托管节点签发升级脚本。跨主机 Join 需配置节点可达的 HTTPS 注册地址和证书。

### 交换机

所有交换机驱动都支持 SSH 和 Telnet。新增或编辑交换机时，在「连接与认证」选择管理协议。推荐使用 SSH。Telnet 明文传输用户名、密码和命令，仅限隔离管理网。

| 驱动 | 适配平台 | LLDP | 端口与无损参数 |
| --- | --- | --- | --- |
| `h3c-comware7` | H3C S6520-24S-SI、S7503E-M、S5560X-54C-EI、MSR36-40、WX2510H | 需开启 | 自动识别型号，采集物理口、速率、MAC、收发、错误和暂停帧。路由器和无线控制器只读 |
| `networkos-e550-24t16x` | NetworkOS E550 24T16X · 7.2.5.r1 | 需开启 | 只读采集 40 个物理口、MAC、收发、错误、暂停帧、VLAN 和聚合状态 |
| `huawei-s5720s-28p-si-ac` | Huawei S5720S-28P-SI-AC · VRP 5.170 | 支持 | 采集 28 个千兆端口的状态、速率、收发、丢弃、错误和暂停帧 |
| `maipu-nss5820-54xqfp` | 迈普 NSS5820-54XQFP(V1) · MyPower 9.7.1.11 | 需开启 | 状态、速率、累计收发、丢弃和错误。只读核对 CoS 3 的 PFC 和全局 ECN |
| `nvidia-msn2010-cb2f` | NVIDIA MSN2010-CB2F · Onyx 3.10.4006 | 支持 | 状态、速率、收发计数器（含设备上报的 ECN 标记包数）、优先级 3 的 PFC 和对应流量类别的 ECN 配置。账号需能执行 `enable` 和 `show inventory` |
| `cisco-93180yc-fx3` | Cisco Nexus 93180YC-FX3，独立 NX-OS 模式 | 支持 | 状态、速率、计数器、CoS 3 的 PFC 和 QoS 组 3 的出口 ECN。需支持 JSON 输出并允许查看 QoS 策略 |
| `fakenos` | FakeNOS `cisco_nxos` 仿真器 | 支持 | 验证端口状态和接线，可配合[集成实验环境](tests/lab/README.md)演练变更 |

Onyx、Cisco、迈普、Huawei 和上述三款 H3C 交换机可在[交换机端口](docs/usage.md#交换机端口)分别预览并下发 LLDP、LACP 和 VLAN 配置。

### 单台设备检查

`inspect` 输出设备快照，不写入设备清单。请将示例中的 OpenSSH 别名替换为已核验主机公钥且可免交互登录的实际别名。FakeNOS 使用 `主机:端口`，凭据配置见[交换机准备](docs/device-onboarding.md#交换机准备)。

```sh
./goroce inspect -driver linux-ssh -target node-001
./goroce inspect -driver nvidia-msn2010-cb2f -target leaf-a0
```

使用 SSH 密码时，请指定实际主机名或 IP 和已核验的主机公钥文件。`-ssh-password` 会提示输入密码，输入时不回显。

```sh
./goroce inspect -driver nvidia-msn2010-cb2f -target 192.0.2.10 \
  -ssh-user admin -ssh-password -known-hosts ./known
```

## 制作 Linux 发布包

在仓库根目录使用 GNU Make。需要 Go 1.23 或更新版本、tar 以及 sha256sum 或 shasum。`make test` 还需要 Python 3。

```sh
make test
make release
make verify
```

`dist/` 包含 AMD64 和 ARM64 两个控制器压缩包及 `SHA256SUMS`。按控制器架构选包，每个包均含两种架构的节点程序。解压后启动时加 `-node-bin-dir ./node-binaries`。只更新节点程序可执行 `make node-binaries`。详见[节点接入与分发](docs/device-onboarding.md)。

## 仿真验证

- [八轨双平面仿真](tests/lab/128x8.md) · 128 台服务器，每台 8 张 HCA，32 台 Leaf、4 台 Spine（每平面 2 台），单 Pod 内无需 Core。包含参数录入、分组启停与接线验收。
- **拓扑计算** · 从双卡双平面到 512 张网卡，验证多轨道、链路聚合、接线冲突和恢复。
- **拥塞告警** · 按实际采样时刻展示触发前 3 个周期、后 2 个周期的流量，通常覆盖前 6 秒和后 4 秒。按出口峰值对齐各入口速率，核对提前降速和其他出口活动。最多回溯 6 台交换机，可经 Core 追溯至源端物理网卡。

[拓扑计算与拥塞推断](docs/topology-and-congestion.md) · [测试场景与验证结果](tests/README.md#拓扑计算与拥塞告警)

## 已发布版本 · 1.0.2-beta

本次测试版支持对比 GoRoCE1 和 GoRoCE2 的跨 Pod 接线，按设备查看 HCA 与端口数，并模拟单个平面或端口离线。`inspect` 支持 SSH 用户名、密码和指定的 `known_hosts` 文件。

[下载 Linux 安装包](https://github.com/luscis/goroce/releases/tag/1.0.2-beta) · [版本说明](docs/1.0.2-beta.md) · [升级指南](docs/release.md)

- **交换机** · 在「无损参数 → 等价命令 → 核对命令」执行固定的只读查询，查看 Onyx 和 NX-OS 的输出。已绑定 SSH 凭据的 Onyx 交换机还可预览并确认下发优先级 3 的端口变更。NX-OS 的配置命令仅供预览。NX-OS 驱动已通过模拟 SSH 会话测试，待真机验收。
- **Linux 网卡** · 首批适配目标为 NVIDIA/Mellanox ConnectX-4 和 ConnectX-5，待真机验收。仅绑定凭据的直连节点和支持远程命令的主动加入节点可下发[网卡无损配置](docs/device-onboarding.md#24-日常运维和网卡变更)或 [Bond 配置](docs/bonds.md)。执行前需单独授权、排空业务并确认。

## 相关文档

- [API 接口速查](docs/api-reference.md) · 按功能查找 HTTP 路径、CLI、Python 方法、权限和常用参数。

- [CLI 与 Python SDK](docs/api-clients.md) · 运行 `./goroce api list` 查看全部接口。Python 3.9 及以上版本可运行 `python3 -m pip install ./sdk/python` 安装。

[设备接入](docs/device-onboarding.md) · [操作与配置手册](docs/usage.md) · [部署与验收](docs/mvp.md) · [架构设计](docs/roce-fabric-design.md) · [开发计划](docs/TODO.md) · [项目目录说明](docs/project-structure.md)
