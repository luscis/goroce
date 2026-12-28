# GoRoCE 操作与配置手册

[返回项目首页](../README.md) · [English](usage.en.md)

以下命令均在仓库根目录执行。

## 运行基础控制台

需要 Go 1.23 或更高版本。

```sh
go test ./...
go build -o ./goroce ./cmd/goroce
./goroce help
./goroce help serve
./goroce version
./goroce check -inventory examples/pilot.yaml
./goroce serve -inventory examples/pilot.yaml -db goroce.db
```

本地控制台包含 [Dashboard](http://127.0.0.1:8080/)、[交换机](http://127.0.0.1:8080/switches)、[服务器](http://127.0.0.1:8080/servers)、[轨道与平面拓扑](http://127.0.0.1:8080/topology)、[实时性能](http://127.0.0.1:8080/performance) 和 [拓扑 JSON](http://127.0.0.1:8080/api/v1/topology)。管理页面默认仅监听回环地址。首次访问先[登录](http://127.0.0.1:8080/login)，[获取或重置管理员令牌](#设备管理令牌)。页面和数据接口均须认证。清单通过校验后替换 SQLite 中唯一一份规划。重启时省略 `-inventory` 读取上次规划。示例含 3 台服务器、6 台交换机，端口编号从 1 开始。每台主机的 card 字段应填写稳定的物理卡标识，同名的不同端口视为同一张卡。

如需从管理网直接访问，在原有 `serve` 参数后追加 `-https-addr 192.168.236.167:8082 -tls-cert /path/server.crt -tls-key /path/server.key`。将示例 IP 换成控制器的实际管理 IP，证书的 IP SAN 须包含该地址。使用受信任的证书访问 `https://192.168.236.167:8082/login`。实验室使用自签名证书时，先通过可信渠道核对证书指纹。该入口复用控制台认证、权限与审计。控制台与 Join 默认共用管理网 HTTPS 地址和证书。节点以一次性令牌注册，管理接口仍需控制台权限。`-port` 保留本地 HTTP 入口。显式指定不同的 `-join-addr` 可单独监听注册请求。切换地址或证书后，重启服务并重新签发待加入节点的脚本。

在有 RDMA 设备的 Linux 主机上运行 `./goroce probe -count 30 -interval 1s`。每次向标准输出写一行 JSON，包含设备、端口、GID 对应的网口和原始累计计数。缺失计数显示为 null，未知型号显示为 UNKNOWN。仅按 PCI ID 初步识别，不代表已通过真机兼容性验证。

接入设备与规划视图分别保存。LLDP 自动发现结果按快照展示，尚未自动与规划对账。隔离仿真环境可验证秒级告警和审批变更，网卡下发需独立授权和确认，尚未真机验收。

## 文档

- [GoRoCE MVP 部署实施与验收](mvp.md)
- [GoRoCE 独立部署与 RoCE 自动化架构设计](roce-fabric-design.md)
- [拓扑计算与拥塞推断](topology-and-congestion.md)

## 2048 台服务器的双平面规划

```sh
python3 examples/servers-2048.py --rails 8 > /tmp/goroce-2048.yaml
./goroce check -inventory /tmp/goroce-2048.yaml
./goroce serve -port 1080 -inventory /tmp/goroce-2048.yaml -db goroce-2048.db
```

默认每台服务器有 8 张 HCA。A 平面承载 R0、R2、R4、R6，B 平面承载 R1、R3、R5、R7。每条轨道有 64 台 64 口 Leaf，1–32 口接服务器，33–64 口连接本平面共用的 32 台 256 口 Spine。合计 512 台 Leaf、64 台 Spine、16384 条接入链路和 16384 条上联。生成时指定 `--rails 2` 可使用双卡规划。

[发现拓扑](http://127.0.0.1:8080/topology)和[规划拓扑](http://127.0.0.1:1080/topology)均默认纵向显示，按可用宽度自动缩放，最大为 100%。可手动放大。2048 台服务器分成 8 组居中排列，两个平面分列左右。可切换横向或点击「适应窗口」查看全图。选择[单台服务器](http://127.0.0.1:1080/topology?device=node-001)可核对各张 HCA 的轨道、网口和 Leaf 端口。点击「展开设备」可逐条查看物理接线。

## 512 张 HCA 的规划演示

```sh
./goroce serve -inventory examples/hca-512.yaml -db goroce-512.db
```

示例按 256 台服务器、每台两张独立 HCA 构造。每平面 8 台 Leaf、16 台 Spine，每对 Leaf 和 Spine 两条上联。拓扑中间按接入同一对 Leaf 的服务器分组。选择具体设备可高亮连线并查看端口明细。数据来自合成规划，尚未与 LLDP 核对。

## 只读 Driver

```sh
./goroce inspect -driver linux-local
./goroce inspect -driver linux-ssh -target node-001
./goroce inspect -driver sonic-ssh -target leaf-a01
./goroce inspect -driver onyx-ssh -target onyx-leaf
./goroce inspect -driver nxos-ssh -target nexus-leaf
```

目标使用本机 OpenSSH 配置中的主机别名。预先验证主机密钥，使用只读账号和非交互认证。远程 Linux 需在 PATH 中提供 goroce，SONiC 适配器使用 show interfaces counters 并按列解析物理端口。CLI 输出统一的能力声明与端口快照。SSH 为单次采集，驱动已用模拟输出测试，尚未真机验证。Web 页面将接入设备及其快照与规划清单分开展示。

规划清单的 netdev 为主机接口名，例如 enp65s0f0。card 保存独立物理卡标识。示例交换机使用 `naming: nexus-nxos`，按 Cisco Nexus 固定式设备的未拆分端口显示为 `Eth1/1` 至 `Eth1/64`。未指定命名方案时显示通用编号 P1、P2 等。端口名称与速率无关，采集结果保留设备原始接口名。该命名方案仅用于规划展示。

## 录入设备与 LLDP 发现

实网使用 `./goroce serve -discover -db direct.db -https-addr 10.20.0.10:8082 -tls-cert console.crt -tls-key console.key`，替换为控制器管理 IP。Linux 同架构节点可直接拉取控制器自身程序。macOS 控制器或混合架构集群须按[上线手册](device-onboarding.md)准备 Linux 程序，并指定 `-node-bin-dir ./node-binaries`。

1. **接入服务器**。使用「设置 → 凭据管理」中的共享 SSH 凭据直接添加。主动加入时在「服务器 → 签发节点脚本」下载，或在控制器执行 `./goroce invite -name node-001 -target 10.20.0.21`。将生成的 `node-001.py` 安全送达目标节点，以采集账号执行 `python3 ./node-001.py`。批量签发使用 `./goroce invite -file nodes.json`，每台节点独立脚本。
2. **交换机注册**。在「交换机 → 新增交换机」填写名称、Driver 和 SSH 目标，保存并扫描。批量方式在控制器执行 `./goroce enroll -file switches.json -scan`。
3. **核对接线**。在设备详情核对接口和 LLDP 邻居，改线后重扫两端，在「拓扑」点击「重新计算」。

在「设置 → 凭据管理 → 新增凭据」选择「SSH 私钥」，可生成独立的 Ed25519 密钥，或上传、粘贴无口令的 OpenSSH / PEM 私钥。保存后下载对应公钥或复制导入命令，在目标设备授权后即可通过「已有凭据」绑定服务器和交换机。

- `linux-enrolled` 使用 `./goroce enroll -file nodes.json` 预录入服务器。清单示例为 `[{"Name":"node-001","Target":"10.20.0.21"}]`。在服务器列表勾选待加入的节点，点击「下载 Join 脚本」，或执行 `./goroce invite -file nodes.json`。录入无需 SSH 凭据，网卡和 LLDP 邻居在注册后自动扫描。
- `Plan.Interfaces` 和 `Plan.Connections` 可选填[规划网卡与对端](../examples/enroll-nodes.json)。在「服务器 → 规划核对」对照采集结果，逐口确认修订。清单和扫描均不会自动覆盖已有规划。
- `linux-managed` 绑定节点上报的 SSH 主机公钥。脚本内含一次性凭据，1 小时有效，可从待加入列表撤销。新节点需要 SSH 和 Python 3。脚本上报主机名、系统版本、架构及 SSH 身份，从控制器拉取并校验对应的 Linux 程序，安装至 `~/.local/bin/goroce`。运行 `~/.local/bin/goroce join` 可重复检查 lldpd 和各 RoCE 端口的邻居，并通知控制器重扫本节点。仅检查本机时使用 `--local-only`。旧版节点须先执行一次新版升级脚本以启用通知。加上 `--install-lldpd` 后，程序按顺序检测 `yum`、`dnf`、`apt-get`、`apt`，使用首个可用命令安装软件包，并通过 systemd 启用服务。
- `linux-inventory` 通过 OpenSSH 远程运行只读 Python 3 代码，无需安装 probe。使用 `./goroce inspect -driver linux-inventory -target user@host`。读取设备网口、RDMA 映射、计数及优先级 3 统计。Linux 节点统一通过 lldpd 的 `lldpcli -f json0 show neighbors` 采集 LLDP。未收到邻居时不推断连接。
- `fakenos` 使用 SSH 交互终端，适配 FakeNOS 1.2.1 内置 cisco_nxos，读取 show interface status 和 show lldp neighbors。使用 `host:port`，在服务进程设置 GOROCE_FAKENOS_USER、GOROCE_FAKENOS_PASSWORD、GOROCE_FAKENOS_KNOWN_HOSTS。此样本仅验证命令交互及解析，无真实 PFC/ECN 计数。
- 接入清单 API 为 `GET/POST /api/v1/devices`、`PUT/DELETE /api/v1/devices/{id}` 和 `POST /api/v1/devices/{id}/scan`。CLI 读写请求均携带 `Authorization: Bearer <token>`，设备字段为 Name、Driver、Target 和可选的 CredentialID。仅限可信本地单用户试验，扫描使用服务账户的 SSH 权限，勿对外代理。

### 本地 FakeNOS 联调

在仓库根目录构建 Go 二进制后执行。独立演示模式需要先释放本机 8080 与 26401 端口。

```sh
python3.13 -m venv .venv
.venv/bin/python -m pip install fakenos==1.2.1 pydantic==2.11.7
.venv/bin/python tests/fakenos/smoke.py
.venv/bin/python tests/fakenos/smoke.py --demo
```

演示模式生成临时 SSH 凭据和独立主机密钥，启动回环地址的模拟器和 GoRoCE。在交换机页录入 fakenos、127.0.0.1:26401。内置样本有 54 个以太网接口和 3 条 LLDP 记录，独立于 512 HCA 规划。

### 多轨道、多平面

运行 `./goroce serve -inventory examples/multirail.yaml -db rails.db -port 8081`，打开[拓扑](http://127.0.0.1:8081/topology)，按 Rail 和 Plane 筛选接线。独立数据库保留原有规划。详见[组网约束和扩容计算](roce-fabric-design.md#多轨道与多平面)。

### 左下角设置

展开左下角菜单可切换仪表盘的简体中文和英文。浏览器按实例记住语言，收起侧栏后仍可从同一位置打开菜单。「关于 GoRoCE」显示实例地址、数据来源、服务器和交换机数量、轨道与平面、构建环境及许可证。

### 设备管理令牌

首次启动 serve 时自动生成 32 字节随机令牌，文件权限为 0600。服务端与 enroll 默认按端口使用同一个文件，macOS 为 `~/Library/Application Support/GoRoCE/8080.token`，Linux 为 `~/.config/GoRoCE/8080.token`。可用 `-token-file` 或 `GOROCE_TOKEN_FILE` 指定，命令行选项优先。自定义值至少 32 个字符。更换令牌文件后重启服务。

打开 [登录页](http://127.0.0.1:8080/login)，展开「获取初始令牌」。控制面根据启动配置生成读取和重置命令，使用服务端的 `-token-file`、`GOROCE_TOKEN_FILE` 或默认路径。相对路径按服务的工作目录解析。登录页会显示自定义路径，请避免在路径中包含敏感信息。

| 部署方式 | 在哪里获取令牌 |
| --- | --- |
| 本机启动 | 用启动服务的账号执行页面命令。macOS 复制到剪贴板，Linux 在私密终端查看。 |
| 远程 HTTPS 或 SSH 隧道 | 在控制器上执行。默认文件名取自 `serve -port`，即使浏览器使用不同的 HTTPS 或转发端口。 |
| 容器 | 在控制面容器内用服务账号执行。宿主机的挂载路径可能不同。 |

如果工作站能通过 SSH 直接读取控制器上的文件，可在 `serve` 参数中加 `-login-ssh ops@controller`。登录页会向访客显示该 SSH 目标和文件路径。仅在允许公开这些信息时启用。此选项只生成命令，不会开通 SSH 权限。没有读取权限时，请管理员签发授权令牌。

例如，控制器使用 `-token-file /opt/goroce-lab/device.token -login-ssh ops@controller`，且 ops 能读取该文件时，在 Mac 工作站上执行以下命令即可粘贴登录。

```sh
ssh ops@controller 'cat /opt/goroce-lab/device.token' | pbcopy
```

在控制器安装目录可用 `./goroce token path -port 8080` 查询默认路径。手工查询或重置自定义路径时，须传入与服务一致的 `-token-file` 或设置相同的环境变量。

管理员令牌文件还在时可直接读取。文件丢失或凭据泄露时，按登录页「恢复访问」中的路径执行重置（默认实例可用 `./goroce token reset -port 8080`），然后重启对应实例。命令原子替换权限为 0600 的文件，只输出路径。重启前旧管理员令牌仍有效。重启后重新取值登录，原会话全部失效。操作不会更改控制器 SSH 密钥、设备清单或独立签发的授权令牌。授权令牌丢失时，请管理员在「设置 → Token 与权限」撤销并重新签发。

网页和数据 API 均要求认证。未登录的页面跳转到登录页，API 缺少有效凭据返回 401，权限不足返回 403。设备侧 SSH 凭据与实验变更审批令牌各自独立。

只有管理员可列出、签发、编辑权限和撤销令牌。新令牌的有效期为 1–365 天，明文只显示一次，数据库只存摘要及管理信息。撤销对后续请求立即生效。

- `devices` 允许录入、修改和删除设备。
- `credentials` 管理与使用 SSH 凭据。签发、撤销脚本和绑定凭据还需 `devices`。
- `apply` 与 `qos` 一起允许显式下发真实网卡 ECN / PFC。
- `scan` 允许扫描设备。需要录入后自动扫描时，同时授予 `devices` 和 `scan`。
- `network` 允许保存网卡、交换机端口、VLAN 和地址目标，预览仿真端口变更。
- `qos` 允许保存无损参数及预览仿真变更。
- `audit` 允许查看审计记录，不授予写入权限。

管理员使用 `GET /api/v1/tokens` 查询列表，使用 `POST /api/v1/tokens` 提交 `{"Name":"运维","Days":30,"Permissions":["scan"]}`。使用 `PATCH /api/v1/tokens/{id}` 提交完整的 `Permissions` 数组，使用 `DELETE /api/v1/tokens/{id}` 撤销。仿真审批、执行和回滚仍使用独立角色令牌。

### Token 登录与审计

输入管理员令牌或已签发的授权令牌后，浏览器返回原页面。同一浏览器的标签页通过 HttpOnly、SameSite=Strict 会话 Cookie 共享登录状态，令牌明文不写入浏览器存储。服务端每次请求检查权限。会话最长 8 小时，令牌到期、撤销、从左下角设置退出或服务重启时失效。控制台仅供可信本机使用。不同端口使用独立会话名称，浏览器仍会把同主机 Cookie 发送到该主机的其他端口。使用仿真预览不会获得审批或执行权限。

「实时性能」汇总全网端口、拥塞告警、事件和仿真变更。未启用采集的实例显示采集状态。服务器与交换机详情各有「实时性能」标签，仅订阅当前页面所需的实时视图。端口可按设备、接口、对端、平面或状态搜索。事件在最近 100 条全网记录中按设备、接口、时间或告警类型搜索，设备详情只展示本设备的匹配结果。关键词以空格分隔。

在服务器或交换机详情的「诊断」页，可以同时查看设备上报的所有接口、链路状态和 LLDP 邻居。已断开的接口默认折叠，展开后可查看历史增量。链路恢复时，接口自动移回主列表。有 `scan` 权限时，页面每 2 秒采样一次。首轮建立基线，此后显示相邻两次采样的差值。折线保留最近 30 个周期，优先显示收发字节数。展开「计数器」可查看各项累计值、增量和趋势。计数器缺失或归零时，该项增量显示为「—」。切到后台时暂停采样，返回后重新建立基线。实时采样不覆盖扫描快照。没有扫描权限时仅显示已保存的快照。

启用采集后，菜单「实时性能」旁的数字表示全网尚未恢复的拥塞端口数。每个端口只计一次，采样中断时保留已触发的告警。数字大于 0 时标红，悬停可查看有效采样端口数。没有未恢复告警且所有采样均无效，或统计接口不可用时，显示「—」。

展开「告警与事件」可查看触发时间、设备和接口。红色「持续拥塞」表示最新有效采样仍在同一次告警中，绿色「拥塞已恢复」表示已找到对应的恢复记录，灰色「拥塞状态未知」表示无法确认。采样中断时，未关闭的告警仍计入菜单。悬停在绿色状态上可查看确认恢复时间。选择[仅看拥塞](http://127.0.0.1:8080/performance?alerts=congestion)可查看全网最近 100 次拥塞的触发记录，包括已恢复的告警。点击有快照的记录中的「拥塞快照」可回看当时的端口流量和推断依据。设备详情页的「当前拥塞」只统计本设备，菜单仍统计全网。

「拥塞快照」顶部显示告警时间、设备与对端、ECN 标记率、队列深度和收发速率。控制台将设备名大写并用方括号标识，用中点连接设备与接口，例如 `[NODE-001] · enp65s0f0` 和 `[LEAF-A0] · Eth1/33`。搜索时可直接粘贴该格式。录入设备时可粘贴完整编号，也可只填后缀。服务器固定使用 `NODE-`，交换机可选 `LEAF-`、`SPINE-` 或 `CORE-`。连续 3 次采样满足 ECN 标记率 ≥ 10% 且队列深度 > 0 时触发告警。仿真器可直接注入 ECN 和队列积压，即使平均发送利用率很低也能触发。该告警无法证明物理链路已满载。

每级默认列出前三条可能的上游路径，编号表示排查顺序，不代表概率。点击证据标签查看收发重叠、其他出口流量和贡献范围。点击路径可在拓扑中定位，橙色标出告警链路，黄色虚线标出该分支上游。→ 表示流量方向，⇢ 表示推测的机内转发。接线已变化时，页面会提示无法核对。

点击「展开上游」追溯到上一台交换机。从告警交换机算起最多三级，到达物理网卡即停止。展开「交换机端口流量」或「服务器网卡流量」可核对所有监控端口的平均 RX、TX 和对端。计数不完整的端口显示为「—」，不计入总量。服务器本机告警只比较网卡流量。历史快照缺少同期统计时不使用实时数据补齐。

点击右上角「全屏」可以放大快照。浏览器不支持全屏时，快照会铺满当前窗口。点击「退出全屏」或按 Esc 返回，已展开的明细保持打开。再按 Esc 关闭快照。

错峰采样时，各级比较使用共同分析窗口，原告警端口详情仍保留截至触发时刻的统计。仅在单播转发、无丢包、缓存总量不变等假设下计算贡献范围。如果各端口收发总量无法平衡、链路两端计数不一致或计数不完整，则不显示相应范围。不同候选路径的范围不可相加。详见[仿真示例](../tests/lab/README.md#拥塞快照)。

三层规划支持 `role: core`。上联的 `leaf`、`leafport` 始终填写下级设备和接口，`spine`、`spineport` 填写上级设备和接口。Spine 连接 Core 时分别填写 Spine 和 Core。自动发现按双向 LLDP 识别层级，未见主机或 Leaf 邻居、且确认的交换机邻居均为 Spine 并至少有两台时推测为 Core。接线证据不完整时需核对设备角色。

### 拓扑环境与接线

在左上角 GoRoCE 标识旁选择环境。仪表盘、服务器、交换机和拓扑沿用所选范围。选择「全部环境」恢复全网视图。选定一个环境后，点旁边的铅笔可编辑整组设备的标签。拓扑全屏时，选择器移到工具栏，退出后保留最后的选择。实时性能仅在所选范围覆盖采集网络时显示，菜单拥塞统计为全网统计。

- **先分组再接线。** 新增或编辑服务器、交换机时选择或输入环境标签。也可以在设备列表勾选多台设备，点「环境标签」批量设置。两类设备使用相同标签就会出现在同一张环境图里。未接线的设备列在「待接线」中。标签不能代替物理接线证据。
- **接线后自动分组。** 留空表示根据当前接线归组。未标记的一组设备仅连接一个已命名环境时，默认继承该标签。连接多个环境时需人工核对。跨环境接线会提示核对，控制器保留双方已有的标签。
- **查看实测接线。** 即使没有 Spine 或未划分平面，双向确认的 LLDP 链路也会在图里单独绘制。点击端口可查看对端网卡；点击设备可核对所有相关端口。环境分组不会下发设备配置或修改监控路径。

全网视图的「游离节点」列出未指定环境且当前拓扑中没有任何接线的设备，包括未扫描、未发现邻居、接线待确认或没有规划接线的服务器和交换机。点击节点或在设备选择器中定位它，可打开「设备详情」核对扫描结果。按轨道或平面筛选时隐藏游离节点，点击「全网」恢复。游离节点计入设备总数，接线数和候选路径数不变。

拓扑的物理链路表每条接线计一次，折叠的「接线发现 · 原始邻居记录」按上报方向计数，双向通告会有两条记录。「LLDP 核对」按主机名和两端端口双向确认，区分已匹配、单向上报和未匹配。「Fabric 接线」单独显示接线是否已纳入规划或平面推导。双向确认的实网接线可以在仿真规划之外。可按本端和对端设备编号、主机名、地址、接口及匹配状态搜索。「待确认」列表可按设备、管理地址、接口、物理卡或原因查询。两个列表独立筛选，空格分隔的关键词需同时匹配，查询覆盖所有分页。

管理员或持有 `audit` 权限的用户可在「设置 → 审计」按时间范围、操作分类、成功或失败、令牌名及设备名筛选。点击记录查看审计编号、本地和 UTC 时间、操作人、来源 IP、访问方式、操作标识、对象和 HTTP 结果。支持按 IP 或 web、cli、api、node 查询。来源 IP 取控制器直接连接的对端，使用 SSH 隧道时通常是 127.0.0.1。访问方式依据会话类型、GoRoCE 命令行标记或节点注册入口区分，仅供排查。升级前的记录显示「未记录」。关闭详情后保留查询条件和当前页。登录、退出、令牌变更、设备录入与扫描、注册、网络与无损参数保存及仿真变更均有记录。不记录认证请求头、令牌、完整请求正文或设备凭据。操作记录从启用该版本开始保存在本机 SQLite 中，原有仿真变更历史仍在仿真页面查看。

- `POST /api/v1/session` 以 Bearer 令牌登录。使用响应的 `Session` 作为 `Authorization: Session <会话凭据>`，通过 `GET /api/v1/session` 核对身份，`DELETE /api/v1/session` 退出。
- `GET /api/v1/operations` 返回最近 25 条记录，使用返回的 `Before` 作为 `before` 查询更早的记录。支持 `group`、`result`、`q` 和 `since`（起始时间，含该秒的 Unix 时间戳）筛选。

### 搜索与接线发现

交换机和服务器列表的搜索框同时匹配接入设备和规划清单或发现接线，支持名称、管理地址、接口、对端及空格分隔的多个关键词。完整名称优先，清空搜索可恢复原列表。筛选后不再匹配的勾选会取消。中文界面使用「接线发现」，英文界面保留 LLDP。点击设备列表中的邻居数量进入「网络接口」。服务器和交换机按物理端口显示对端设备及端口，Bond 成员分别展示。点击对端可跳转并高亮对应接口。未录入的邻居只显示名称。

### Docker 集成环境

[本机 8080 逐台接入、LLDP 推导与 Bond 实施清单](deployment-checklist.md)

[部署说明和验收步骤](../tests/lab/README.md)涵盖 32 台服务器、16 台 FakeNOS 交换机和独立的实验数据库。旧模拟器首次录入需要临时以 `-allow-legacy-ssh` 启动控制器。使用 `goroce enroll -port 18082 -file devices.json -scan` 通过本机 API 录入并扫描。命令遇到重名且目标不一致时停止，已成功录入的记录保留。仿真故障注入和修复仅在显式启用 `-lab-dir` 时开放。

## 开发计划

[TODO · 规划与实际部署](TODO.md)

## 设备规格和占用

交换机与服务器列表显示最近一次扫描的总数、已使用和空闲数量。点击设备名称进入概览，选择交换机端口查看链路状态和 LLDP 对端。服务器按物理卡标识、PCI 插槽或 RDMA 设备去重。同一卡任一端口在线即计入已使用，全部离线才计入空闲。无法确认的状态单独列出。链路离线仍可能有物理接线。

Linux 服务器重新扫描后显示逻辑 CPU 数量和短时占用率、系统内存、已挂载本地可写文件系统的容量及挂载点。内存按 MemAvailable 计算可用量，磁盘按文件系统去重，空闲量含保留块。linux-ssh 的硬件采集需要目标机提供 Python 3，缺失时仍可读取原有 RDMA 快照。标有“仿真示例”的旧模拟节点使用示例硬件数据。

规划文件可选用 `serverdefaults` 设置默认服务器规格，或用单个主机的 `spec` 替换默认规格。字段为 `cpus`、`memorygib`、`diskgib` 和 `hcas`。规划使用量来自接线，缺少总容量时显示“—”。参见 [32 台服务器示例](../examples/lab-32x16.yaml)。

[自动化场景与运行方法](../tests/README.md)覆盖双卡、8 卡多轨、LACP、主备、拓扑显示及监控告警。

## 交换机端口

在「交换机 → 已接入设备 → 网络接口」选择一个或多个物理口，点击「配置端口」。LLDP 支持开启收发和关闭。LACP 支持 Active、Passive 和关闭，聚合组编号范围为 1–4096。Access 需要单个 VLAN，Trunk 可填写 `120,130-135` 等列表，VLAN ID 范围为 1–4094。选择「保持不变」保留该项原有目标。清除目标不会修改设备。

例如，在 leaf-a0 选中 Eth1/4 和 Eth1/9，启用 LLDP，选择 LACP Active、聚合组 10、Trunk 和 VLAN 120，对应 node-004 的 bond0。一个聚合组至少需要两个成员，成员的 LACP 模式和 VLAN 配置必须一致。

「保存目标」使用 `network` 权限，记录到本机 SQLite 和审计。真机驱动仅采集，不下发交换机端口配置。支持配置回读的 A 平面 FakeNOS 端口可生成仿真变更，在「实时性能」单独审批、排空确认后执行和回滚。关闭 LLDP 后重新扫描可更新邻居记录。仿真端口计数器中的对端仍按模拟接线核对。

## 网卡、VLAN 和地址

「添加配置」中填写 VLAN ID 后，可指定 VLAN 设备名称（`VLANDevice`），例如 `ipsan-0`。留空时按 `父接口.VLAN ID` 命名，例如 `bond1-roce.852`。名称在同一服务器内唯一，限 1–15 个英文字母、数字、下划线、点或短横线，首字符不能是点或短横线。默认名称过长时需自行指定短名称。未打标签的接口不填写此项。保存只更新目标，另行下发 Bond 时才使用目标名称创建 VLAN 子接口。

在服务器详情的「网络接口」中查看物理口、HCA 和 Bond 成员，并为物理网卡或 Bond 主接口添加配置。非无损接口的 VLAN 留空表示不打标签，标签范围是 1–4094。同一父接口可添加多条不同的 VLAN 记录。每条记录可独立设置管理状态、MTU，以及逗号分隔的 IPv4/IPv6 CIDR 地址。Linux inventory 和已更新的托管节点通过 `ip -j -d address show` 读取最近的网络配置。未采集到数据时显示无回读。

目标保存在本地 SQLite 中，不修改设备。每份规划内部、已接入服务器之间分别检查重复 IP，当前按单一地址空间校验，不区分 VRF。检查范围限已保存的目标。GET 和 PUT 使用 `/api/v1/network?id=5&name=node-001` 或 `/api/v1/network?plan=dual-plane-2048-8rail&name=node-001`。使用具备 network 权限的会话或令牌提交上次读取的 Revision 以及完整 Links 数组。VLAN 为 0 表示不打标签，MTU 为 0、Up 为 null 分别表示保持对应设置。清空目标传空数组。版本或其他服务器的目标地址冲突返回 409，保留旧记录。

## 无损参数

服务器启用无损必须使用 VLAN 1–4094。先在节点实际启用 VLAN，再保存网络目标。对于已绑定 SSH 凭据的 Linux 采集节点，排空业务后单独确认「下发网卡配置」。下发仅支持优先级 3 的 mlx5 物理网卡，含 Bond 成员。控制器核验 VLAN、配置 DSCP 信任、ECN、CNP DSCP 48、ToS 106 和指定的 PFC 动作，并回读核验。详见[运维和下线手册](device-onboarding.md)。

进入交换机或服务器详情的 **无损参数** 页签，设置整台设备的 RDMA 优先级、ECN 和可选 PFC。可按接口核对 LLDP 对端、实际回读与已保存目标。RDMA 优先级（UP）取值 0–7，默认 3。选择优先级不会自动开启 PFC，也不会修改 DSCP 或硬件队列映射。当前采集和仿真使用 DSCP 26、优先级 3、队列 3 的基线。其他优先级只保存目标，核对显示未知。

- 有 `scan` 权限时，打开已托管节点或 Linux inventory 节点的「无损参数」页及点击「重新读取」都会从节点读取优先级 3 的 NP、RP 和 PFC。页面分别显示当前值、读取时间和已保存目标。各卡值不一致或缺少回读时，核对下方逐口明细再选择。回读不保存目标，也不下发配置。
- 同一节点的所有 RoCE 网卡共用 NP 通知和 RP 响应设置，包含 Bond 的各个 RDMA 成员口。Linux inventory 尝试读取 [MLNX_EN 的 ECN sysfs 开关](https://docs.nvidia.com/networking/display/mlnxenv23102131201lts/ethernet-network.pdf#page=58)和 [dcb pfc](https://man7.org/linux/man-pages/man8/dcb-pfc.8.html) 的优先级 3 状态。
- 交换机统一配置 ECN 标记开关、Kmin 和 Kmax（KiB）及标记概率（1–100%）。RDMA / ECN 和 PFC 分别选择优先级和端口。未选 RDMA / ECN 的端口关闭 ECN 标记。未选 PFC 的端口保留原有 PFC 配置。复制当前 RDMA 端口选择只复制一次，之后两组选择互不影响。SONiC 驱动尝试读取 [QoS 表](https://github.com/sonic-net/sonic-buildimage/blob/master/files/build_templates/qos_config.j2) 中端口的 PFC 掩码、队列 3 对应的 WRED 绿色曲线。缺失、不支持或不能精确表示为 KiB 的参数显示为未知。
- 使用 `nxos-ssh` 接入 [Cisco Nexus 93180YC-FX3](device-onboarding.md#交换机准备)。打开页面或重新读取时，控制器查询 CoS 3 的 PFC 和 QoS 组 3 的出口 ECN 策略。
- 展开「等价命令」查看设备回读、当前表单或核对命令。可切换到单个端口并复制。修改表单后自动切换至表单预览。Onyx 命令依赖实际 TC 映射。NX-OS 预览需核对现有策略绑定。SONiC 显示 CONFIG_DB 片段，规划设备和 FakeNOS 显示 NX-OS 示例。复制不会保存目标或执行命令。
- 对 Onyx 交换机，有 `scan` 权限时，打开「无损参数」或点击「重新读取」会读取优先级 3 的当前配置。ECN 和 PFC 分别勾选运行中启用的端口，逐口表显示信任模式、TC、阈值及 PFC 管理模式和运行状态。各端口阈值不同时请查看明细。相对阈值保留百分比，标记概率未回读时留空。设备允许两个阈值相同，保存本地目标仍需 Kmin 小于 Kmax 并填写概率。可点击「载入已保存目标」切换至本地配置。
- 其余设备的 PFC 默认保持原配置。显式选择开启或关闭才设置所选优先级的 PFC 目标。配置状态和 PFC 帧计数分别展示。
- 使用具备 qos 权限的会话或令牌保存目标，每台设备共享一份参数和一个版本号。规划与已接入设备分别存储，不会自动修改硬件。GET 和 PUT 使用同一地址，例如 `/api/v1/qos?id=5&name=node-001`。PUT 需传入上次读取的 Revision、整机 RDMAPriority 和 QoS 对象。旧客户端省略 RDMAPriority 时保留原值。交换机还需提交 EnabledPorts 数组，空数组表示全不启用 RDMA / ECN。显式设置 `QoS.PFC` 时同时提交 `PFCPriority`（0–7）和非空的 `PFCPorts` 数组。省略 `QoS.PFC` 表示保持设备原配置。并发冲突返回 409。旧版各端口参数有差异时，需重新确认整机参数并保存。
- 仅提供完整配置基线的 [A 平面实验室仿真端口](../tests/lab/README.md)支持生成变更，执行前需要独立审批与排空确认。旧版节点可保存目标，无法回读时不执行。
