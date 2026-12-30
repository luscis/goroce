# GoRoCE 双平面仿真

[167 八轨双平面操作手册](128x8.md)介绍 128 台服务器、每台 8 张 HCA、36 台交换机（每平面双 Spine）的参数录入、启动、扫描和验收。该实例使用独立目录 `/opt/goroce-lab-128`，与 167 上的三套规划不能同时占用 8083，本机 API 端口为 18083。

## 双轨双平面仿真

一套独立的 Compose 项目包含 32 台 SSH 服务器模拟器和 16 台 FakeNOS 交换机。每台服务器两张 HCA，R0 接 A，R1 接 B。每平面有 4 台 Leaf、4 台 Spine。Leaf 使用 Eth1/1–8 接服务器，leaf-a0 另用 Eth1/9 接聚合成员。Eth1/33–40 接 Spine，每个 Spine 两条等价链路。65 条接入加 64 条上联共 129 条物理链路、258 个受监控端点。端口速率按 100G 建模。服务器按编号交替模拟 CX-4 与 CX-5。

## VLAN 与连通性仿真

双卡用 R0/A/VLAN 120 和 R1/B/VLAN 121。八卡扩展至 R7，每轨 VLAN 为 120 + 轨道号，偶数归 A，奇数归 B。地址为 `10.<VLAN>.0.<主机序号>/24`，MTU 9000。接入和本轨道的 Leaf–Spine 链路两端均配置对应标签。node-004 的双口 Bond 共用一个 R0 地址，仅适用于双卡仿真。

在仓库根目录执行以下命令，无需 Docker。用例逐一比较仿真网卡、接入端口、上联两端的标签和规划 IP。检查同 Leaf、跨 Leaf、不同轨道隔离，并移除目的 Leaf 的全部上联验证中断。该测试不发送真实 IP 或 RDMA 报文。

```sh
python3 tests/lab/setup.py --profile 128x8 --model-only > /tmp/roce-model.json
go test ./internal/controller -run '^Test(LabVLANPaths|SinglePodLab|HCAEnvironments)$' -count=1 -v
```

## 拥塞快照

在新版 `leaf-a0` 仿真器中，`Eth1/33` 的发送量由 6 条独立的模拟路径累加。先等端口有至少 5 秒连续采样，再使用实验环境的 operator 令牌向 `POST /api/v1/lab` 提交以下请求。此示例在新版仿真器持续 60 秒，旧版仿真器可能忽略时限。

```json
{"Action":"inject","Name":"leaf-a0","Port":"Eth1/33","Fault":"congestion","Duration":60}
```

在「实时性能」点击「拥塞快照」。告警恢复后可从「告警与事件」打开同一份快照。使用 `Fault` 为 `normal` 的同一请求并移除 `Duration` 可提前结束演练。

- 先查看同一窗口内设备所有监控端口的平均 RX、TX 和对端。点击端口只定位对应接线。窗口不完整的端口保留在表内，缺失速率显示为「—」。服务器网卡独立收发，不推测网卡之间的转发。
- 交换机按秒检查接线匹配的入口 RX 与告警出口 TX 是否在同一时段出现，排除同端口回送、非活动成员、Leaf 上联之间的转发以及 Spine 回到同一 Leaf 的路径。优先比较未见其他可用出口发送的重叠时长，再比较总重叠时长，同分按端口顺序排列，默认展示前三例，可展开其余入口。其他端口的计数或接线不完整时，不能把告警口当作唯一出口。
- 选择「展开上游」，沿对端接口继续查看上游交换机的全部端口。告警交换机算第一级，最多回溯 5 台交换机，遇到网卡停止。输入与输出需要有贯穿该分支的共同活跃时段。点选某条路径，拓扑仅高亮告警链路与这条推测分支。
- 可将同一请求改为 `spine-a0 Eth1/3`，验证 Spine → Leaf → 网卡。改为 `leaf-a1 Eth1/1`，可分别查看同 Leaf 入口和跨 Leaf 的三级推测。三级网络中的 Core 由独立测试拓扑覆盖。
- 条件范围基于窗口内单播流量守恒。按可转发关系求解入口到出口矩阵的上下界，再沿共享链路计算交集范围。缺样、丢包、矩阵不可行或相邻收发总量不一致时不传播数值范围。编号不表示概率。
- 在 32 台主机的示例中，`leaf-a0` 的 17 个端口采用本机收发总量平衡的合成计数。6 条模拟流同时计入对应接入口 RX 和 `Eth1/33` TX。其他设备仍独立采样，未模拟跨设备逐包同步。
- 快照显示模拟链路速率与触发时的收发速率，按各方向速率除以链路速率计算利用率。旧快照按原仿真规格 100 Gbps 展示。累计流量使用 GB 或 MB，逐秒速率使用 Gbps。
- 首次出现 ECN 标记正增量就触发快照，连续 1、2、3 个有效标记周期分别为 L1、L2、L3。每秒显示 RX 和 TX 平均速率，跨秒采样按重叠时长分摊。数据不足时只显示连续有效时长。
- 「模拟器逐路径计数」默认折叠，仅供对照。点击其中的路径可在拓扑上核对模拟接线。两端网卡按监控拓扑匹配，多个活动成员无法区分时显示「网卡待确认」。候选入口推测不使用这些模拟标签或发送量。
- 拓扑推算基于监控启动时的组网，按同轨同平面的活动端口及并行上联计算，正反方向合计一次。变更接线或 Bond 后须更新监控拓扑。
- `GET /api/v1/events` 返回最近 100 条事件。使用事件的 `EventID` 打开 `/performance?snapshot=<EventID>` 或通过 `GET /api/v1/events/<EventID>` 回看历史数据。

## 同卡双口 LACP

[节点 Bond 编辑、切换主备与回滚步骤](../../docs/bonds.md)

在服务器 node-004 的「网卡」页检查下表。两张物理卡共三个端口，第一张卡的两个活动成员共用 R0、bond0 和 VLAN 120，MTU 为 9000。第二张卡独立走 R1。

| PCI | 网口 | 聚合 | LLDP 对端 |
|---|---|---|---|
| 0000:41:00.0 | enp65s0f0 | bond0 · 802.3ad | leaf-a0 Eth1/4 |
| 0000:41:00.1 | enp65s0f1 | bond0 · 802.3ad | leaf-a0 Eth1/9 |
| 0000:81:00.0 | enp129s0f0 | 独立 | leaf-b0 Eth1/4 |

点击 LLDP 对端可核对交换机物理口。实时性能按物理口分别采样，VLAN 和 IP 在 bond0 上配置。仿真器提供聚合成员状态、双向 LLDP 和合成计数器，未实现 LACP 协议协商、流量哈希或故障切换。

在新版 leaf-a0 的「网络接口」页核对 Eth1/4 与 Eth1/9 的 LLDP 开启状态、Active · Po10 和 Trunk · 120。选择两个端口保存目标，生成仿真变更后从「实时性能」审批、执行和回滚。模拟器先检查所有端口的原值，再整组更新。关闭 LLDP 会影响后续交换机扫描的邻居列表，独立的接线和计数器仍可用于核对和回滚。旧镜像未返回端口配置时只可保存目标。

## 初始化

在 Linux Docker 主机创建私有目录 /opt/goroce-lab，权限 0700。在仓库根目录执行 `make release` 和 `make verify`，选择与控制器架构匹配的包。复制本目录的 Python 脚本、解压后的 `goroce` 和完整的 `node-binaries/` 到该目录，进入目录执行。需要 Docker Compose、Python 3、ssh-keygen 和 OpenSSH 客户端。脚本使用 UID 1001 运行容器，由 root 初始化挂载卷的权限。所有端口只发布在本机回环地址。

```sh
umask 077
export LAB_IMAGE=python:3.13-slim
mkdir -p vendor
docker run --rm -v "$PWD/vendor:/deps" "$LAB_IMAGE" python -m pip install --target /deps fakenos==1.2.1
chmod -R a+rX vendor
chmod 644 node.py
python3 setup.py
docker compose -f compose.json --parallel 4 up -d
./goroce check -inventory plan.yaml
set -a
. ./env
set +a
export GOROCE_TOKEN_FILE="$PWD/device.token"
./goroce serve -allow-legacy-ssh -port 18082 -inventory plan.yaml -db lab.db &
pid=$!
sleep 3
./goroce enroll -file devices.json -scan -port 18082
kill "$pid"
wait "$pid" || true
GOROCE_LAB_SSH=1 ./goroce serve -port 18082 -db lab.db -lab-dir . -node-bin-dir ./node-binaries
```

旧 Docker 节点没有 join 命令，首次录入时临时使用 `-allow-legacy-ssh`。录入后启动常驻服务时移除该开关。新 Linux 节点按[节点上线与交换机注册](../../docs/device-onboarding.md)操作。

实验室 systemd 服务通过 `GOROCE_SSH_KNOWN_HOSTS=/opt/goroce-lab/known` 指定直连凭据使用的 SSH 主机公钥文件，服务进程无需设置 `HOME`。手动启动时可在 `serve` 前执行 `export GOROCE_SSH_KNOWN_HOSTS="$PWD/known"`。测试连接时填写实际地址和端口，例如仿真节点 `node-003` 使用 `127.0.0.1:27019`。接入其他设备前须通过可信渠道核验主机公钥。重新运行 `setup.py` 会重建 `known`，请先备份额外的已核验记录。

服务首次启动生成私有设备管理令牌文件 device.token，CLI 通过 Bearer 认证调用设备 API。新终端需重新设置 GOROCE_TOKEN_FILE 或传入 `-token-file /opt/goroce-lab/device.token`。首次启动等容器就绪，扫描失败可重跑 enroll。命令先 GET /api/v1/devices，按名称核对 Driver 与 Target，缺失时 POST 创建，然后并发调用 POST /api/v1/devices/{id}/scan。命令不打开数据库。规划清单独立导入，不会自动创建资产。实际 167 环境复用已有 Python 3.13 容器镜像和独立依赖挂载，运行服务为 goroce-lab，数据目录为 /opt/goroce-lab。

167 的 systemd 服务给 `serve` 添加 `-https-addr 192.168.236.167:8082 -tls-cert /opt/goroce-lab/console-tls/server.crt -tls-key /opt/goroce-lab/console-tls/server.key`。控制台和 Join 共用 8082，省略 `-join-addr`。其他部署请替换为实际管理地址和对应的证书。更新并重启服务后重新签发脚本，确认下载页面显示该地址。将文件交给对应节点的采集账号，执行 `python3 ./节点名.py`。管理控制台端口和节点的 SSH 端口各自独立。

## 观测

本地用 SSH 转发 8082 至目标主机回环地址的 18082。拓扑页可以选择源和目标主机，交换方向，核对同轨的所有候选 Spine 及端口。设备列表「更多」中的星标可以收藏一个操作。登录后在「实时性能」查看全网采样和事件。设备详情的「实时性能」显示仿真端口和告警。展开「接口计数器」可查看采样速率、累计值和增量。

- 服务器通过 SSH 返回模拟 Linux 设备快照，容器内的仿真探针提供秒级计数。FakeNOS 每台交换机维持一个 SSH 会话，通过实验命令 show goroce telemetry 采集。连接异常后重连。
- 读取接口需要控制面令牌或登录会话。运行 latency.cjs 时将本机 GOROCE_TOKEN_FILE 指向该控制器签发的授权令牌文件。操作与审批密钥留在实验主机上。
- GET /api/v1/performance 返回最新状态，/api/v1/performance/stream 用 SSE 推送增量。GET /api/v1/events、/changes、/audit 分别读取最近 100 条事件、变更和审计。密钥、数据库和生成的配置均留在实验目录。
- 计数回退、缺失或采样间隔异常显示未知。丢弃增长立即告警，单次 PFC 单列事件。ECN 标记增长即告警，连续 1、2、3 个及以上有效周期对应 L1、L2、L3。连续三个有流量且无新增标记的有效周期恢复。

## 变更与验收

仅在隔离仿真环境运行。管理员或拥有 qos 权限的用户可在「实时性能」预览队列修复，也可从设备详情「无损参数」生成仿真变更。预览使用登录会话调用 `POST /api/v1/lab/preview`，只允许 plan，核对 A 平面端口，记录待审批或无需变更的结果，不写入设备。审批、执行、回滚仍通过原有 `POST /api/v1/lab` 校验角色令牌。操作人与审批人的令牌分别在 operator 和 reviewer 文件中，分开保管。浏览器输入后不持久化。仅允许修改规划 A 平面端口的模拟 DSCP 26 队列、ECN 和可选 PFC。写入前人工确认排空、检查邻居与原值，保存预期值和逆操作，提交后回读。断连时先回读，无法确认则保留未知状态。按单端口变更，同一规则适用于服务器和交换机。回滚会恢复审批时的原值，包括原来的错误映射。

使用 `python3 verify.py` 通过 API 验证接入、错接、漂移、拒绝未授权与自审批、重复应用、回滚、响应丢失、丢弃、PFC、持续拥塞和断流。运行前确保无其他演练，脚本会修改模拟 A 平面。使用 `LAB_HOST=root@goroce-lab node tests/lab/latency.cjs` 在已配置 8082 转发、Chrome 和 playwright-core 的客户端测量告警。请将 `root@goroce-lab` 替换为实验主机的 SSH 用户及地址。每组四个端点，五组共 20 次。两个演练不要同时运行。

仿真脚本不向真实硬件下发命令。P99、吞吐和重传为合成数据，时延测试只覆盖仿真告警链路。真机仍需按 [MVP 验收](../../docs/mvp.md) 测量并独立签收。

## 保留环境和恢复

[32 台服务器与 16 台交换机的固定规划](../../examples/lab-32x16.yaml)可单独加载。首次完成 API 录入后，停止临时控制面，将本目录的 goroce-lab.service 安装到 /etc/systemd/system/，执行 `systemctl daemon-reload` 和 `systemctl enable --now goroce-lab`。服务从 lab.db 读取规划。容器使用 unless-stopped，手动停止的容器需用 `docker compose -f compose.json up -d` 恢复。

在 Docker 主机执行 backup.sh 会将 SQLite 在线备份、仿真节点状态、凭据、依赖和运行文件保存在独立的私有目录。归档不含 Docker 基础镜像，恢复时需保留 compose.json 指定的镜像。备份前暂停变更演练。恢复时先在备份目录执行 `sha256sum -c SHA256SUMS`，停止控制面和仿真容器，保留原目录，在空的 /opt/goroce-lab 中解包 runtime.tar.gz 并复制备份的 lab.db，恢复容器后启动服务。不要把运行归档上传至仓库。


## 无损参数变更

新版 node.py 的每条端口样本带有 QoS 字段。模拟网卡初始 NP/RP 均开启，交换机标记阈值为 64–256 KiB，概率 10%，两端初始 PFC 关闭。以上数值仅用于仿真。故障注入仍由独立的合成计数器驱动，不能用于评估参数对吞吐或拥塞的影响。

在设备详情选择「无损参数」，保存整机目标后为存在差异且支持回读的 A 平面端口生成变更。同一节点所有 RoCE 网卡共用一套参数，同一交换机各端口只选择是否启用整机参数。整机目标版本更新后，旧变更需重新生成。原有 DSCP 队列修复独立执行。生成配置变更时检查邻居和队列 3，保留未指定的 PFC 值。仿真节点在写入时再次比较原队列和完整配置。回滚恢复审批前的配置，操作记录保存在 changes 和 audit 中。

旧节点若没有 QoS 字段，需在实验室维护窗口更新挂载的 node.py 并重建仿真容器后才能使用回读与执行。接口配置保存及浏览器回归无需重启实验室。
