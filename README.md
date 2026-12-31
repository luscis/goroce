# GoRoCE

简体中文 | [English](README.en.md)

GoRoCE 是面向数据中心的 RoCE 网络自动化监控平台。

![GoRoCE1 双 Pod 立体拓扑，Z1 和 Z2 的 Core 交换机按 A、B 平面分别配对互联](docs/images/topology.png)

**GoRoCE1 · Core2Core** 通过 8 对 Core 交换机连接两个 Pod，A 平面连 A 平面，B 平面连 B 平面。256 台服务器共接入 2,048 张双口 HCA，使用 4,096 个端口。

## 使用场景

- **集群上线** · 按环境管理服务器和交换机，按轨道和平面查看规划。即使没有 Spine，也能在拓扑中查看双向 LLDP 确认的链路，逐口核对接线。
- **性能排障** · 在「实时性能」按环境查看真机端口速率、丢弃和 PFC 告警。选择「全部环境」可汇总各环境的结果。拥塞判定和路径溯源在各环境内独立进行。
- **配置变更** · 规划 Bond、VLAN、MTU 和 IP 地址，对比 ECN、PFC 的目标值与设备读数。在仿真环境中演练审批、执行和回滚，通过审计记录追溯操作。

## Docker 部署控制器

安装 Docker 和 Compose v2 后，在仓库根目录以发现模式启动。首次构建会下载基础镜像和 Go 依赖。

```sh
docker compose up -d --build --wait
docker compose exec goroce cat /data/admin.token
```

在私密终端读取令牌，打开[本地控制台](http://127.0.0.1:8080/login)登录。端口被占用时，在启动命令前加 `GOROCE_PORT=18080`，浏览器改用对应端口。Compose 只向宿主机回环地址发布 HTTP。容器中的 `-http-all` 用于端口转发，请勿将明文端口对外开放。

命名卷 `goroce-data` 挂载到 `/data`，保存 SQLite 数据库、控制器私钥、令牌和 SSH 主机公钥。升级时先停服备份整个卷，再执行上面的启动命令。用 `docker compose down` 停服并保留数据，添加 `-v` 会删除数据卷。

镜像支持 Linux AMD64 和 ARM64，包含两种架构的 Join 程序。跨主机 Join 需配置管理网 HTTPS。参见[Docker 部署和验收](docs/docker.md)。

## 体验 GoRoCE1 的 3D 拓扑

安装 Go 1.23 或更高版本，在仓库根目录启动 [GoRoCE1 独立规划](examples/goroce.yaml)，无需连接真实设备。

```sh
go build -o ./goroce ./cmd/goroce
./goroce check -inventory examples/goroce.yaml
./goroce serve -inventory examples/goroce.yaml -sync-interval 0 -db goroce1-demo.db
```

打开[本地 3D 拓扑](http://127.0.0.1:8080/topology?view=3d)，按「获取初始令牌」的提示登录。点击图中的 Node 组框可展开该组的 32 台服务器。点击「选择对端 Pod」，查看 `node-001` 到 `node-129` 的跨区路径。其中一条路径经过配对的 `core-a01` 和 `core-a05`。

## 对比 AI 训练与推理网络

[五种 2,048 卡方案的性能、扩容与施工对比](docs/goroce-comparison.md) · [采购测算表](docs/goroce-2048.xlsx)

167 的 8083 可直接查看 [GoRoCE1 · Core2Core](https://192.168.236.167:8083/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g1-a01) 和 [GoRoCE2 · Core2Spine](https://192.168.236.167:8083/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-ha-a01)。两种方案各按双 Pod 合计 2,048 张 HCA 部署，最高规划到 [8,192 张 HCA](docs/goroce-comparison.md#后续扩容)。

使用上面构建的程序和 Python 3.9 以上版本可在本地生成[五套对照环境](examples/ai-topologies.md)。每个 Pod 有 128 台八卡服务器，共 1,024 张物理 HCA。双口卡只计一次。

| 模型 | Pod 数 | 物理 HCA | 接入方式 |
| --- | ---: | ---: | --- |
| GoRoCE1 | 2 | 2,048 | 两区各 8 台 Core，跨区仅同侧 Core 配对互联 |
| GoRoCE2 | 2 | 2,048 | Z1 的 8 台 Core 直连 Z2 同侧 Spine |
| HPN | 1 | 1,024 | 双口接入两台独立 Leaf，模拟业务 /32 路由与邻居接管 |
| ROFT | 1 | 1,024 | 单平面，每台 Leaf 使用独立 VLAN，跨 Leaf 经 Spine 路由 |
| Rail-only | 1 | 1,024 | 每轨一台专用交换机，同轨二层直达 |

```sh
mkdir -p build/ai-topologies
python3 examples/ai-topologies.py --showcase > build/ai-topologies/showcase.yaml
./goroce check -inventory build/ai-topologies/showcase.yaml
./goroce serve -inventory build/ai-topologies/showcase.yaml -sync-interval 0 \
  -port 18086 -db build/ai-topologies/showcase.db -token-file build/ai-topologies/showcase.token
```

要复现首图，打开[本地 GoRoCE1 立体拓扑](http://127.0.0.1:18086/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g1-a01)，点击「全屏」，将水平视角调到 10°。对照环境中，GoRoCE1 的服务器名以 `node-g1-` 开头，GoRoCE2 以 `node-ha-` 开头。

**Z 表示 Pod，P 表示平面，R 表示轨道**。总览按 Pod 分组，Z1 下是 Z1-PA、Z1-PB，Z2 下是 Z2-PA、Z2-PB。

点击 Leaf、Spine 或服务器分组只展开该组，其余分组保持原状。点击「全网」恢复总览。

1. 默认源和目标都是 001，拓扑不高亮。把目标选为 002，平面图和立体图会高亮 001 到 002 的路径。将目标改回 001 即可清除高亮。
2. 选择 `Z2-R0`，查看 129–256 号服务器的 R0 接线。再选 `Z2-PA` 可单独查看 A 侧。
3. 点击「全网」，再点击「选择对端 Pod」。查看 `NODE-G1-001` 到 `NODE-G1-129` 经过配对 Core 的同轨路径，以及跨 Pod 单向出口估算。
4. 在「模拟离线」选择 `Z1-PA`，观察跨 Pod 路径切换到 B 侧。Z2 的 A 侧仍可用于本地通信。跨轨流量由端节点内部中转。

以上操作仅按规划推演，不修改设备。参见[按交换机规格生成拓扑](examples/topology-tool.md) · [四平面路由核查](docs/goroce-route-audit.md) · [部署手册](docs/goroce-deployment.md) · [地址规划](docs/goroce-address-plan.md) · [VLAN](docs/goroce-vlan.md) · [BGP](docs/goroce-bgp.md) · [GoRoCE1 逐端口工作簿](docs/goroce-core-core.xlsx) · [GoRoCE2 逐端口工作簿](docs/goroce-deployment.xlsx)。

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

[项目目录说明](docs/project-structure.md)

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
| `sonic-ssh` | SONiC | 暂不支持 | 状态和计数器。有权读取 QoS 表时，可采集优先级 3 的 PFC 和队列 3 的 WRED 绿色曲线 |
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

## 当前版本 · 1.0.2-beta

本次测试版支持对比 GoRoCE1 和 GoRoCE2 的跨 Pod 接线，按设备查看 HCA 与端口数，并模拟单个平面或端口离线。`inspect` 支持 SSH 用户名、密码和指定的 `known_hosts` 文件。

[下载 Linux 安装包](https://github.com/luscis/goroce/releases/tag/1.0.2-beta) · [版本说明](docs/1.0.2-beta.md) · [升级指南](docs/release.md)

- **交换机** · 在「无损参数 → 等价命令 → 核对命令」执行固定的只读查询，查看 Onyx、NX-OS 和 SONiC 的输出。已绑定 SSH 凭据的 Onyx 交换机还可预览并确认下发优先级 3 的端口变更。NX-OS 和 SONiC 的配置命令仅供预览。NX-OS 驱动已通过模拟 SSH 会话测试，待真机验收。
- **Linux 网卡** · 首批适配目标为 NVIDIA/Mellanox ConnectX-4 和 ConnectX-5，待真机验收。仅绑定凭据的直连节点和支持远程命令的主动加入节点可下发[网卡无损配置](docs/device-onboarding.md#24-日常运维和网卡变更)或 [Bond 配置](docs/bonds.md)。执行前需单独授权、排空业务并确认。

## 相关文档

- [API 接口速查](docs/api-reference.md) · 按功能查找 HTTP 路径、CLI、Python 方法、权限和常用参数。

- [CLI 与 Python SDK](docs/api-clients.md) · 运行 `./goroce api list` 查看全部接口。Python 3.9 及以上版本可运行 `python3 -m pip install ./sdk/python` 安装。

[设备接入](docs/device-onboarding.md) · [操作与配置手册](docs/usage.md) · [部署与验收](docs/mvp.md) · [架构设计](docs/roce-fabric-design.md) · [开发计划](docs/TODO.md)
