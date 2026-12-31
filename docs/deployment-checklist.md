# GoRoCE 部署与验收清单

| 目标 | 从哪里开始 |
|---|---|
| 新 Linux 节点上线 | [首次接入](#首次接入) |
| 核对已有服务器的网卡和连接 | [规划核对与人工确认](#规划核对与人工确认) |
| 检查本机 8080 演示 | 直接运行[只读验收](#只读验收)，无需重启、导入或重扫 |
| 从零复现 167 仿真 | [167 仿真环境复现](#167-仿真环境复现)，使用独立目录和空库 |
| 开通 GoRoCE 双 Pod | [地址、VLAN、BGP 与回退](goroce-deployment.md) · [逐端口工作簿](goroce-deployment.xlsx) |
| 在 167 切换五套 AI 网络规划 | [8083 控制台](https://192.168.236.167:8083/topology) · [配置与验收](docker.md#167-上的仿真与规划环境) |
| 在独立主机模拟 128 台八卡服务器 | [八轨双平面仿真](../tests/lab/128x8.md)，含参数录入、交换机和服务器启停、扫描与验收 |

## 首次接入

### 控制器与节点准备

- [ ] 按[上线手册](device-onboarding.md#1-控制器准备)构建控制器。独立发现模式用 `-discover`，不能同时指定 `-inventory`。升级前备份 SQLite 数据库，另行保管匹配的控制器私钥，默认是 `<db>.controller-key`。
- [ ] 配置 `-https-addr 管理IP:8082`、`-tls-cert` 和 `-tls-key`，控制台、管理 API 和 Join 共用 HTTPS 入口。确认节点能通过 TLS 1.3 访问该地址，控制器能回连节点的 SSH 端口。需要独立注册入口时才指定不同的 `-join-addr`。
- [ ] 在「服务器 → 签发节点脚本」核对注册地址和 Linux 架构。Linux 同架构控制器可分发自身程序。macOS 或混合架构环境按需构建 `goroce-linux-amd64`、`goroce-linux-arm64`，启动时指定 `-node-bin-dir ./node-binaries`。
- [ ] 准备 Linux 节点、专用采集账号、Python 3、iproute2、RDMA 驱动、SSH 和可读的 Ed25519 主机公钥。核对交换机端口是否发送 LLDP 通告。
- [ ] 用 `./goroce token path -port 8080` 定位令牌文件。登录后核对左下角用户与权限。预录入和修订规划需要 `devices`，签发脚本还需要 `credentials`，手动扫描需要 `scan`，查看审计需要 `audit`。

### 预录入与托管

将 [JSON 示例](../examples/enroll-nodes.json) 另存为 `nodes.json`，替换为本批节点的名称、管理地址和规划。示例节点与本机仿真设备重名，勿直接向演示库导入。

| 步骤 | 操作 | 通过条件 |
|---|---|---|
| 1. 预录入 | 在控制器运行 `./goroce enroll -file nodes.json`，或在「新增服务器」选「主动加入（推荐）」 | 仅需 `Name`、`Target`。显示「已录入 · 待加入」，无需 SSH 凭据，`-scan` 跳过待加入节点 |
| 2. 签发 | 在服务器列表勾选节点并点击「下载 Join 脚本」，或在控制器运行 `./goroce invite -file nodes.json` | 单台下载 `节点名.py`，多台下载 ZIP。每个脚本仅分发给对应节点，1 小时内单次使用，重签使旧脚本失效 |
| 3. 注册 | 在目标节点以采集账号执行 `python3 ./node-001.py`，替换为实际文件名 | 先上报主机、系统、架构和 SSH 身份，再下载并校验程序，安装到 `~/.local/bin/goroce`，导入控制器公钥并完成注册 |
| 4. 回连 | 核对脚本结果和「服务器」状态 | `Registered` 和 `Scan OK`，原设备 ID、规划不变，显示「已托管 · SSH」。若为「已登记 · 待回连」，检查 SSH 和程序路径，修复后重扫，勿重复执行已核销的脚本 |
| 5. 接入交换机 | 「交换机 → 新增交换机 → 保存并扫描」，或在控制器运行 `./goroce enroll -file switches.json -scan -parallel 2` | 核对端口状态和驱动能力。目前 `sonic-ssh` 不采集 LLDP，完整互联推导需要交换机侧邻居证据 |
| 6. 验收 | 「服务器 → 规划核对」逐口复核，再到「拓扑 → 重新计算」 | 分别核对规划差异、实际接线、平面和轨道。记录未解决项及原因 |

无需预录入时，可直接在「服务器 → 签发节点脚本」输入名称和管理地址，或运行 `./goroce invite -name node-001 -target 10.20.0.21`。脚本注册完成后创建设备记录。

已有统一 SSH 信任时，也可以用 [`linux-ssh` 和已保存的凭据直接采集](device-onboarding.md#21-已有-ssh-信任时直接接入)。此时显示「已连接 · SSH」。后续可为名称和管理地址一致的服务器签发脚本，原地转为托管。成功后解除原凭据关联，保留共享凭据、网络目标和 QoS 配置。

### LLDP 与 RoCE 验收

- [ ] 节点脚本默认检查 `lldpd`。需要同时安装和启用时，首次执行改用 `python3 ./node-001.py --install-lldpd`，需要管理员权限。若 `lldpad.service` 或 `lldpad.socket` 活跃，程序跳过服务变更，先核对 DCBX 管理方。
- [ ] 注册后用采集账号运行 `~/.local/bin/goroce join`，核对服务安装、运行、开机启用、读取权限以及各 RoCE 口的网卡名、RDMA 端口、MAC、Bond 和邻居。确认出现 `Controller scan OK`，并核对控制器快照时间。只做本地检查时使用 `join --local-only`。
- [ ] `LLDP unavailable` 时以同一账号检查 `/usr/sbin/lldpcli -f json0 show neighbors`。出现 `no neighbor` 时检查对端通告并等待一个周期。登记和 SSH 采集成功后仍需单独验收接线。排障后在控制器重扫。

## 规划核对与人工确认

`enroll` 可携带 `Plan.Interfaces` 和 `Plan.Connections`。网卡按 `Name` 标识，选填 `MAC`、`PCI`、`RDMA`。接线用 `Local`、`Remote`、`Port` 表示本端网卡、对端设备和对端端口。仅提供接线时从 `Local` 提取网卡名。规划只用于核对，不写入采集快照，不用于推导拓扑或下发配置。

| 页面提示 | 含义与处理 |
|---|---|
| 待采集 | 等待首次成功扫描。托管前保留的旧快照不参与核对 |
| 未规划 | 已发现的接口尚未列入网卡规划。点「纳入规划」预填网卡名 |
| 接线未规划 | 已规划网卡且已发现邻居，但未保存该口的对端。点「修订」，同时填写对端设备和端口。两项都留空只保存网卡 |
| 网卡一致 | 已填写的网卡属性与采集结果相符。该口没有规划对端，也没有可核对的邻居 |
| LLDP 不可用 / 未发现邻居 | 已有接线规划，当前缺少可比对的证据。检查服务、读取权限或对端通告后重扫 |
| 待确认冲突 | 核对未发现的网卡、属性不符、接线不符或多个邻居。逐口处理，导入不会覆盖已有规划 |
| 一致 | 该口已填写的网卡属性和规划对端均与采集结果相符 |

- [ ] 在「服务器 → 服务器详情 → 规划核对」检查本端和对端。真实托管节点可点「带入本端采集值和唯一 LLDP 邻居」预填，仍需审核。仿真节点手工填写。例如 `node-002 / enp129s0f0` 显示「接线未规划」时，先核对 LLDP 的 `leaf-b0 / Eth1/2`，再决定是否录入该对端。
- [ ] **规划有误**时点「处理冲突 → 核对修改」，比较原规划、最近采集和新规划。点击「确认修订规划」后才写入。若只需演示，选择「返回修改」并关闭窗口，保留原记录。移除已有规划也要逐口确认。期间发生重扫或其他编辑时，刷新后重新核对。同步维护源 JSON 清单。
- [ ] **现场接线有误**时保留规划，人工修复接线后重扫两端，再重新计算拓扑。重复导入不同规划会报冲突，已成功录入的其他设备仍保留。
- [ ] 在「设置 → 审计」搜索节点名或来源 IP，点击记录查看操作人、来源 IP、访问方式、对象和结果。核对修订记录中的确认端口。经过本机隧道时，来源 IP 可能是 `127.0.0.1`。
- [ ] 在「拓扑」分别搜索「接线发现 · 原始邻居记录」与「待确认」。这里的待确认反映拓扑证据不足，和服务器页的规划冲突分开统计。

## 167 仿真环境复现

以下为独立实验环境的复现步骤。32 台 Linux SSH 模拟器与 16 台 FakeNOS 交换机通过管理隧道接入，不导入规划 YAML，也不读取 8082 的资产或拓扑。模拟器通过 SSH 提供快照，不执行 Linux 注册脚本。

**已有 8080 实例**使用 `~/Library/Application Support/GoRoCE/pilot/direct.db` 和 `lacp8080` 目录。其 `leaf-a0` 和 `sim-node-004` 的 SSH 端口分别为 29001、29020。下面的生成脚本使用标准映射 27001、27020，只用于新环境。请勿覆盖现有配置或重复启动 8080。

### 1. 准备管理访问

- [ ] 核对设备名称、管理端口和 SSH 主机密钥。设备名称须能与 LLDP 的对端系统名称对应。首次测试优先选择一台服务器、一台直连 Leaf 和一台相邻 Spine。
- [ ] 使用独立的工作目录和空库，确认服务端口和 SSH 转发端口未被占用。
- [ ] 167 的 Docker 管理端口只监听回环地址。本机 SSH 隧道直达容器端口。27001–27016 为交换机 SSH，27017–27048 为服务器 SSH，28001–28048 是可选的仿真采样及演练接口。

新环境按 [Docker 环境说明](../tests/lab/README.md) 准备设备。以下命令在仓库根目录执行。模拟器的管理端口顺序由 tests/lab/setup.py 定义。生成脚本只根据管理地址分配表生成目标，名称中的 a、b 和角色前缀不参与拓扑识别。

```sh
set -eu
umask 077
go build -o ./goroce ./cmd/goroce
lab="$HOME/Library/Application Support/GoRoCE/lab-167"
mkdir -p "$HOME/Library/Application Support/GoRoCE"
mkdir "$lab"
export LAB_HOST=root@goroce-lab  # 替换为实验主机的 SSH 用户和可解析的主机名或 IP
script="$PWD/tests/lab/local-inventory.py"
(cd "$lab" && python3 "$script")
```

由实验环境管理员将本实验专用的 SSH 客户端密钥 client、已核验的主机公钥清单 known、FakeNOS 密码文件 auth 放到该私有目录。私钥和密码文件权限 0600，不提交仓库。真实服务器使用自己的 SSH 账户与主机密钥。新建隧道时分别启动三个独立会话，隔离主机扫描、交换机和探针流量，本机已有 local.goroce.direct.* 任务时不要重复占用端口。

```sh
for group in switches metrics servers; do
  (ulimit -Sn 4096 && exec ssh -NT -F "$lab/forward.conf" "goroce-sim-167-$group") &
done
wait
```

上面的终端留给隧道运行。另开终端，在仓库根目录启动控制器。三个隧道共需监听 96 个端口，并承载 SSH 会话及探针请求。macOS 的 launchctl 默认软限制可能只有 256。若日志出现 `Too many open files`，为隧道进程单独设置上述限制，保留系统全局配置。

### 2. 启动仿真发现模式

- [ ] 新环境用空库启动。只有旧模拟器首次录入时临时开启 `-allow-legacy-ssh`。
- [ ] 初次接入不启用实验写入，不指定 inventory。每次打开拓扑时，控制面从本地扫描快照重新计算。

```sh
lab="$HOME/Library/Application Support/GoRoCE/lab-167"
export GOROCE_SSH_CONFIG="$lab/ssh_config"
export GOROCE_FAKENOS_USER=pilot
export GOROCE_FAKENOS_KNOWN_HOSTS="$lab/known"
export GOROCE_FAKENOS_PASSWORD="$(cat "$lab/auth")"
export GOROCE_FAKENOS_LAB=1
./goroce serve -discover -port 8080 -db "$lab/direct.db" -allow-legacy-ssh
```

#### 2.1 验证设备管理令牌

- [ ] 本机 8080 设备管理令牌保存在 `~/Library/Application Support/GoRoCE/8080.token`。打开 [登录页](http://127.0.0.1:8080/login)，输入令牌，检查「服务器」「交换机」「拓扑」导航。需要启用仿真监控后才有实时采样。退出后确认再次访问需要登录。可用下方命令复制，使用后清空剪贴板。
- [ ] `enroll`、`invite` 默认读取对应端口的令牌。自定义路径时，为控制器与 CLI 指定相应的 `-token-file` 或 `GOROCE_TOKEN_FILE`。167 的 systemd 服务单独使用 `/opt/goroce-lab/device.token`，无需复制到本机。
- [ ] CLI 和下方 API 示例使用 Bearer 头，网页登录后使用会话 Cookie。旧的 X-GoRoCE 请求头不能授权设备操作。令牌错误返回 401。GET 只读接口也要求认证，设备 SSH 认证独立。

```sh
token_file="$(./goroce token path -port 8080)"
pbcopy < "$token_file"
# 粘贴完成后执行
# pbcopy < /dev/null
```

**恢复访问**　管理员令牌默认有效 30 天。到期、丢失或泄露时，用服务账号在控制器上执行 `./goroce token recover -port 8080`。主动轮转用 `./goroce token rotate -port 8080`。请使用实际端口或对应的 `-token-file`。旧值和对应会话立即失效，无需重启。授权令牌可在「Token 与权限」中轮转。

### 3. 逐台录入仿真服务器

- 新 Linux 节点通过[节点脚本主动加入](device-onboarding.md#2-linux-节点上线)。以下流程只用于使用预置 SSH 别名的旧模拟器。临时控制面启动时显式指定 `-allow-legacy-ssh`，首批直录完成后移除开关并重启。日常扫描原有设备无需打开。
- [ ] 仿真节点 node-001 的 Driver 为 linux-ssh，目标 sim-node-001 由 ssh_config 映射至 127.0.0.1 的 27017 端口。用下方 CLI 或 API 登记后打开[服务器](http://127.0.0.1:8080/servers)。
- [ ] 从「更多 → 接口」核对 enp65s0f0、enp129s0f0、PCI、RDMA 端口、Bond 及成员状态。查看 LLDP 邻居，记录交换机名称和远端接口。此时不手填 Plane 或 Rail。
- [ ] 接入其余服务器。只有服务器快照时，交换机互联尚未确认，拓扑显示待确认。

在另一个终端进入仓库根目录。可直接运行下方的整批 CLI 命令。若要先通过 API 测试一台，使用以下命令创建尚未录入的设备，按返回的 ID 扫描。

```sh
api=http://127.0.0.1:8080/api/v1/devices
token_file="$(./goroce token path -port 8080)"
device_request() {
  printf 'Authorization: Bearer %s\n' "$(cat "$token_file")" | curl -fsS -H @- "$@"
}
device_request -X POST "$api/auth"
add_and_scan() {
  id=$(device_request -H 'Content-Type: application/json' \
    -d "$1" "$api" | python3 -c 'import sys,json;print(json.load(sys.stdin)["ID"])') || return 1
  device_request -X POST "$api/$id/scan"
}
add_and_scan '{"Name":"node-001","Driver":"linux-ssh","AccessMethod":"ssh","Target":"sim-node-001"}'
```

CLI 调用相同的本机 API，默认并发 6 个扫描。共享实验机复扫建议使用 2 个并发。先执行服务器批次，检查快照后再继续下一步。

```sh
lab="$HOME/Library/Application Support/GoRoCE/lab-167"
./goroce enroll -parallel 2 -port 8080 -file "$lab/servers.json" -scan
```

### 4. 逐台录入交换机

- [ ] 打开[交换机](http://127.0.0.1:8080/switches)，点「新增交换机」。名称填 leaf-a0，Driver 选 fakenos，目标填 127.0.0.1:27001（新环境标准映射）。保存并扫描，核对 Eth1/1 的邻居是 node-001 的 enp65s0f0。
- [ ] 同样录入 spine-a0，目标为 127.0.0.1:27005。核对 Leaf Eth1/33 与 Spine Eth1/1 的双向 LLDP。按实际邻居逐步补齐其余交换机。只有一端的交换机互联信息时不合并平面。
- [ ] 完成第二批录入。若先用页面或 API 测试单台，整批执行时 CLI 会复用名称、驱动和目标一致的记录。指定 `-scan` 仍会扫描。冲突时先人工核对，失败重扫保留上次成功快照。

```sh
# 可选，沿用上一节的 API 函数，仅创建尚未录入的设备
# add_and_scan '{"Name":"leaf-a0","Driver":"fakenos","Target":"127.0.0.1:27001"}'
# add_and_scan '{"Name":"spine-a0","Driver":"fakenos","Target":"127.0.0.1:27005"}'
# 整批接入
lab="$HOME/Library/Application Support/GoRoCE/lab-167"
./goroce enroll -parallel 2 -port 8080 -file "$lab/switches.json" -scan
```

服务器与交换机录入后，停止本次前台控制器。在保留第 2 节环境变量的终端，使用相同数据库重新启动，移除兼容开关。

```sh
./goroce serve -discover -port 8080 -db "$lab/direct.db"
```

### 5. 计算平面、轨道和 Bond

如需主动创建、编辑或解除节点聚合，参见[节点 Bond 配置](bonds.md)。

打开[拓扑](http://127.0.0.1:8080/topology)，按「服务器扫描 → 交换机扫描 → LLDP 接线 → 推导结果」核对。重新计算使用最新快照。调整布线后先重扫相关设备。

1. **交换网络**。仅将双方端口互相确认的交换机 LLDP 邻接用于计算连通分量。各分量按设备名排序临时标为 A、B 等。服务器双归属不会将两个分量合并。
2. **角色**。当前针对两层 Leaf–Spine 和 Eth1/n 端口。直连已识别 HCA 的交换机判为 Leaf，同一分量其他交换机暂按 Spine 处理。LLDP 不完整、跨平面互联、MLAG peer-link 或 Core 可能改变推导，结果需现场确认。
3. **HCA 与轨道**。优先使用采集到的物理卡标识，缺失时依次使用去掉功能号的 PCI BDF 和 RDMA 设备名。按平面内物理卡标识排序，轨道候选编号为平面序号加卡序号乘以平面数，均从 0 起。双卡双平面示例为 R0/A 和 R1/B。编号是快照推导值，实际 GPU 亲和性、跨主机卡序和布线需复核。
4. **Bond**。Linux 读取物理口 master、bonding/mode、active_slave 及 bonding_slave 状态。同一物理卡双口保留两条接线、一个 HCA 和一条 Rail。802.3ad 显示 LACP 成员，active-backup 区分活动与备用。路径候选排除非活动成员。静默备用口可用唯一交换机侧邻居补证，否则保留待确认。不能仅凭 Bond 名判定两个物理口属于同一张卡。
5. **边界**。发现模式不自动创建 Bond，也不下发交换机聚合配置。LACP 需另核对交换机聚合组和多机箱聚合域。单卡双口仍共享同一物理卡故障域。

## 只读验收

以下基线适用于带 `node-004` 双口 LACP 的[新版实验拓扑](../tests/lab/README.md#同卡双口-lacp)。旧版双独立口样例只有 64 条接入。下面的检查会把缺少 LACP 成员报告为差异。

| 核对项 | 新版 48 台仿真设备 | 本机 8080 快照（2026-12-27） |
|---|---|---|
| 资产与拓扑 | 32 台服务器、16 台交换机 | 50 台资产，其中 48 台进入拓扑 |
| 物理资源 | 2 个平面、2 条轨道、64 张 HCA | 同左 |
| 物理链路 | 65 条接入、64 条上联，共 129 条 | 同左 |
| 原始 LLDP 记录 | 双向共 258 条 | 261 条，`lab-nxos` 另有 3 条 |
| 拓扑待确认 | 完整仿真组网无待确认项 | `ubu24-2 / ens9` 缺少接线证据，`lab-nxos` 缺少交换机互联证据 |

- [ ] 在 `node-004` 核对 `enp65s0f0` 和 `enp65s0f1`。两口属于同一张 HCA，共用 `bond0` 和 R0，接入 `leaf-a0` 的 `Eth1/4` 和 `Eth1/9`。另一个独立口走 R1。多出一个物理接入口，物理卡总数不变。
- [ ] 本机 8080 可在 `node-001` 查看已录入的示例规划。新建仿真库只包含扫描数据，需另行录入规划。规划数量和冲突数随人工操作变化，不作为固定拓扑断言。
- [ ] 在控制器仓库根目录运行下面的检查。脚本仅 GET 资产和拓扑，按仿真设备名称限定基线，单独打印全库统计与待确认原因。

```sh
token_file="$(./goroce token path -port 8080)"
python3 - "$token_file" <<'PY'
import json, sys, urllib.request
from pathlib import Path

token = Path(sys.argv[1]).read_text().strip()
def get(path):
    req = urllib.request.Request('http://127.0.0.1:8080/api/v1/' + path,
                                 headers={'Authorization': 'Bearer ' + token})
    with urllib.request.urlopen(req, timeout=10) as response:
        return json.load(response)

devices = get('devices')
topology = get('topology')
assert topology['source'] == 'discovered', '请核对 -discover'
fabric = topology['fabric']
hosts = {f'node-{n:03}' for n in range(1, 33)}
switches = {f'{role}-{plane}{i}' for role in ('leaf', 'spine') for plane in 'ab' for i in range(4)}
servers = [h for h in fabric['Hosts'] or [] if h['Name'] in hosts]
fabric_switches = [s for s in fabric['Switches'] or [] if s['Name'] in switches]
links = [(h['Name'], c) for h in servers for c in h['Connections']]
uplinks = [u for u in fabric['Uplinks'] or [] if u['Leaf'] in switches and u['Spine'] in switches]
cards = {(host, c['Card']) for host, c in links}
reports = {d['Name']: len((d['Snapshot'] or {}).get('Neighbors') or []) for d in devices}
counts = (len(servers), len(fabric_switches), len(cards), len(links), len(uplinks))
print('全库资产', len(devices), '原始邻居', sum(reports.values()), '拓扑待确认', fabric.get('Issues') or [])
print('仿真服务器、交换机、HCA、接入、上联', counts)
assert counts == (32, 16, 64, 65, 64), counts
assert {s['Plane'] for s in fabric_switches} == {'A', 'B'}
assert {c['Rail'] for _, c in links} == {'0', '1'}
assert sum(reports[name] for name in hosts | switches) == 258, '请核对双向 LLDP'
members = {(c['Netdev'], c['Leaf'], c['LeafPort'], c['Card']) for host, c in links
           if host == 'node-004' and c['Bond'] == 'bond0' and c['BondMode'] == '802.3ad'
           and c['Rail'] == '0' and c['MemberState'] == 'active'}
assert len({m[3] for m in members}) == 1, members
assert {m[:3] for m in members} == {('enp65s0f0', 'leaf-a0', 4), ('enp65s0f1', 'leaf-a0', 9)}, members
PY
```

## 监控与恢复

- [ ] 仿真监控在发现完成后启用。准备 `endpoints.json`、`auth` 和分开保管的 `operator`、`reviewer` 令牌。新环境在第 2 节的终端执行 `export GOROCE_LAB_SSH=1`，用相同数据库启动，追加 `-lab-dir "$lab"`。该选项同时开启实验变更接口，仅在隔离的实验环境使用。
- [ ] 本机 pilot 由 `local.goroce.pilot` 管理。启动器检查 `direct/monitor` 标记，实际参数为 `-lab-dir lacp8080 -node-bin-dir lacp8080/bin`。SSH 配置和采样端点来自 `lacp8080`。本机注册入口仍为回环地址。
- [ ] 交换机通过 SSH 长连接采集，服务器通过独立仿真探针采集。恢复隧道后先重扫受影响设备，重新计算拓扑。设备范围、接线或 Bond 变化后，核对并重启监控以加载新拓扑。
- [ ] 回退时恢复匹配的控制器程序、数据库、控制器私钥和启动配置。保留变更前后的备份及审计记录。仿真验收不涵盖真机 LACP 协商、故障切换和吞吐。
