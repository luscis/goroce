# GoRoCE 节点上线与交换机注册

| 接入方式 | 适用场景 | 操作 |
|---|---|---|
| 预录入 | 尚未建立 SSH 信任 | 在「新增服务器」保存名称和管理地址，勾选服务器下载 Join 脚本 |
| SSH 直连 | 已有统一采集账号和主机信任 | 在「设置 → 凭据管理」保存凭据，在「服务器 → 新增服务器」选择 `linux-inventory` 和已有凭据，测试并扫描 |
| 节点主动加入 | 需要批量分发或逐机绑定主机公钥 | 在「服务器 → 签发节点脚本」或控制器 CLI 生成脚本，在对应节点执行一次 |
| 交换机 | SONiC、FakeNOS | 在「交换机 → 新增交换机」中选择驱动、凭据和端口，测试并扫描 |

![节点主动加入、控制器 SSH 采集与交换机接入](images/device-onboarding.svg)

## 1. 控制器准备

在控制器管理 IP 为 `10.20.0.10` 的示例中执行下列命令。请替换为本机实际地址。

```sh
umask 077
go build -o ./goroce ./cmd/goroce
./goroce serve -discover -db direct.db -port 8080 -join-addr 10.20.0.10:8443
```

[管理页面](http://127.0.0.1:8080/login)仅监听回环地址。远程管理可使用 `ssh -NT -L 8080:127.0.0.1:8080 admin@10.20.0.10`。用同一账户读取[管理员令牌](../README.md#设备管理令牌)。控制器需能直连目标 SSH 端口。主动加入还需要节点能访问控制器的 HTTPS 注册入口，示例使用 8443，仅对管理网开放。不指定 `-join-addr` 时使用回环动态端口，仅供本机测试或 SSH 隧道。

**节点程序准备**。Linux amd64 或 arm64 控制器默认分发自身程序，适合同架构节点。macOS 控制器或混合架构部署可在源码目录按需交叉编译。下面的启动命令替代上面的 `serve` 命令。

```sh
mkdir -p node-binaries
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags='-s -w' \
    -o "node-binaries/goroce-linux-$arch" ./cmd/goroce || exit 1
done
./goroce serve -discover -db direct.db -port 8080 -join-addr 10.20.0.10:8443 \
  -node-bin-dir ./node-binaries
```

指定目录后只分发该目录的构建。控制器启动时检查 Go 程序路径及目标系统、架构并载入内存。目录仅允许可信发布人员写入。发布新构建需重启并重新签发脚本。已注册节点不会被自动升级。

控制器私钥默认位于 `direct.db.controller-key`，可通过 `-controller-key` 指定，权限 0600。请将数据库和对应私钥分别受控备份。控制器使用派生密钥加密保存密码和 SSH 私钥。页面可下载公钥、核对指纹，无法查看或导出已保存的私钥。更换或丢失控制器密钥会导致旧凭据无法解密，节点也不会信任新的控制器公钥。

### 独立 SSH 私钥凭据

在「设置 → 凭据管理 → 新增凭据」选择「SSH 私钥」，填写凭据名称和 SSH 用户名。可让控制器生成一对独立的 Ed25519 密钥，或上传无口令的 OpenSSH、PEM 私钥文件（最大 64 KiB）。也可以直接粘贴私钥。

保存后展开「查看公钥」，下载该凭据的 `goroce-key-编号.pub`，或复制导入命令在 Linux 目标账号下执行。交换机按设备支持的方式导入公钥。然后在服务器或交换机的 SSH 直连表单中选择「已有凭据」并测试连接。直接在设备表单生成密钥时，点击「生成并保存凭据」后会自动选中新凭据。

编辑时默认保留原私钥。轮换多台设备共用的密钥时，建议先新增凭据并在各设备授权新公钥，验证连接并切换绑定后，再移除旧授权。

## 2. Linux 节点上线

使用专用低权限采集账户，例如 `collector`。准备 Python 3、iproute2、RDMA 驱动及 SSH。Linux 节点统一通过 `lldpd` 发现邻居。`linux-inventory` 直连无需安装 GoRoCE。主动加入由注册脚本下载并安装。旧版固定命令授权仍依赖原节点上的 `goroce collect`。

### 2.1 已有 SSH 信任时直接接入

1. 在「设置 → 凭据管理」新增凭据。选择控制器密钥、密码或无口令 SSH 私钥，填写采集账号。可在设备表单中同时创建并绑定凭据。
2. 选择控制器密钥时，下载 `goroce-controller.pub` 并核对指纹，或复制页面生成的导入命令，在节点以采集账号执行。使用下载文件时，先安全传到采集用户的主目录，执行以下命令。

```sh
set -eu
umask 077
ssh-keygen -lf "$HOME/goroce-controller.pub"
mkdir -p "$HOME/.ssh"
touch "$HOME/.ssh/authorized_keys"
chmod 700 "$HOME/.ssh"
chmod 600 "$HOME/.ssh/authorized_keys"
pub=$(cat "$HOME/goroce-controller.pub")
grep -Fq -- "$pub" "$HOME/.ssh/authorized_keys" ||
  printf '\nrestrict %s GoRoCE-controller\n' "$pub" >> "$HOME/.ssh/authorized_keys"
```

3. 在控制器侧通过可信渠道核验设备 SSH 主机公钥，录入服务账户的 `~/.ssh/known_hosts` 或 `GOROCE_SSH_KNOWN_HOSTS` 指定的文件。非默认端口使用 `[地址]:端口`。直连凭据使用实际主机名或 IP，端口单独填写。测试连接仅采集，不保存资产。
4. 在「新增服务器」选择 `linux-inventory` 和已有凭据，填写名称及地址，测试通过后保存并扫描。批量方式使用 `./goroce enroll -file servers.json -scan`，清单示例为 `[{"Name":"node-001","Driver":"linux-inventory","Target":"10.20.0.21:22","CredentialID":1}]`。编号以凭据管理页面为准。

### 2.2 主动加入与批量分发

在「服务器 → 新增服务器」选择「先录入，等待 Join」，填写节点名和管理地址，端口默认 22。保存后显示「已录入 · 待加入」。点击「下载 Join 脚本」，也可以勾选多台服务器下载 ZIP。直接签发新节点脚本时，选择「签发节点脚本」，每行填写节点名和管理地址，用空格分隔。

控制器 CLI 支持同一份 JSON 清单先录入再签发。只提供 `Name` 和 `Target` 时，`enroll` 使用 `linux-enrolled`，无需 SSH 凭据。`-scan` 会跳过待加入的节点。注册完成后控制器自动回连，采集 RoCE 网卡和 LLDP 邻居。

已通过 SSH 凭据接入的服务器可在详情页下载 Join 脚本。名称和管理地址必须与已有记录一致。成功注册后沿用原设备 ID，保留网络目标、QoS 配置及审计记录。旧凭据解除关联，共享凭据仍可供其他设备使用。首次回连失败时保留并标记托管前的快照，检查 SSH 并重扫成功后才可下发配置。修改名称、管理地址或驱动以及删除设备会撤销已签发的脚本。

```sh
umask 077
./goroce invite -name node-001 -target 10.20.0.21
scp ./node-001.sh collector@10.20.0.21:~/

cat > nodes.json <<'NODES'
[{"Name":"node-002","Target":"10.20.0.22"},{"Name":"node-003","Target":"10.20.0.23:2222"}]
NODES
./goroce enroll -file nodes.json
./goroce invite -file nodes.json
unzip goroce-nodes.zip -d node-scripts
```

单台默认输出 `节点名.sh`，多台输出 `goroce-nodes.zip`，每台节点只接收自己的脚本。使用 `-out` 可改变输出路径，已有文件不会被覆盖。脚本含一次性注册凭据，签发后 1 小时内有效。不要提交到仓库、粘贴到工单或用 shell 跟踪模式运行。重签相同名称或地址会作废旧凭据。未用的脚本可在「签发节点脚本 → 待加入」撤销。控制器重启导致注册证书或地址变化时请重新签发。

在目标节点以实际采集账号执行。默认读取 `/etc/ssh/ssh_host_ed25519_key.pub`，自定义路径可作为第一个参数传入。

```sh
sh ./node-001.sh
```

脚本使用内嵌证书校验 HTTPS 入口，先上报主机名、发行版、版本、CPU 架构、采集账号和 SSH 主机公钥。节点私钥留在本机。核对邀请绑定后，从控制器下载匹配的程序，校验长度和 SHA-256，执行版本及 `join` 检查。检查通过后原子替换当前用户的 `~/.local/bin/goroce`，导入控制器公钥，最后提交注册确认。控制器核销邀请并通过 SSH 执行 `"$HOME/.local/bin/goroce" collect`。在「设置 → 凭据管理 → 主动加入的节点」核对上报的系统和身份信息。

**LLDP 与 RoCE 检查**。默认只检查 lldpd 的安装、运行、开机启用和当前账户的读取状态，未安装或暂未收到邻居仍可登记。需要在首次注册时同时安装和启用服务，可用 `sh ./node-001.sh --install-lldpd` 替代上述命令。CentOS Stream 9 使用 dnf，Debian 使用 apt-get。安装或启用服务需要管理员权限，普通采集账号尝试 `sudo -n`。也可由管理员提前安装并执行 `systemctl enable --now lldpd`。发现 lldpad 服务或套接字活跃时跳过服务变更，先核实 DCBX 管理方。保留系统现有接口范围和通告配置。

已安装的节点可随时重新检查，无需再次使用邀请。

```sh
~/.local/bin/goroce join
# 可选，补装和启用 lldpd 后再检查
~/.local/bin/goroce join --install-lldpd
```

示例输出如下。只列出 RDMA 链路层为 Ethernet 的物理网口，按本地接口显示邻居，Bond 成员分别列出。

```text
lldpd: installed active enabled
lldpcli: readable
RoCE interfaces
NETDEV  RDMA/PORT  STATE  MAC  BOND  LLDP NEIGHBOR / PORT
enp65s0f0  mlx5_0/1  up  02:00:00:00:01:01  -  leaf-a0 / Eth1/1
enp129s0f0  mlx5_1/1  down  02:00:00:00:01:02  -  no neighbor
```

`no neighbor` 表示读取成功但该口未发现对端。服务刚启动时等一个交换机通告周期再检查。`LLDP unavailable` 表示数据源不可用，以同一采集账号运行 `/usr/sbin/lldpcli -f json0 show neighbors` 检查套接字权限和输出。重新检查只显示本机结果，更新控制器快照请在设备页重扫。

看到 `Registered` 和 `Scan OK` 后清理脚本及中转副本。下载或校验失败时不会核销邀请，可在有效期内重试。若登记成功但扫描失败，修复 SSH 和程序路径后直接重扫，勿重复使用脚本。

`restrict` 限制 SSH 转发和终端分配，仍允许以采集账户运行命令。请限制账户权限和控制器密钥访问。在已有统一公钥分发体系的环境中可使用 2.1 的方式，省去节点注册入口。

### 2.3 网卡与接线规划核对

预录入时可附带 `Plan`，参见 [JSON 示例](../examples/enroll-nodes.json)。使用 `./goroce enroll -file examples/enroll-nodes.json` 导入，替换示例中的地址、网卡和对端信息后再使用。

- `Plan.Interfaces` 每项用 `Name` 指定本端网卡，可选填 `MAC`、`PCI` 和 `RDMA` 设备名。
- `Plan.Connections` 每项用 `Local`、`Remote`、`Port` 指定本端网卡、对端设备和端口。只提供接线时会从 `Local` 提取网卡名。同时提供两份清单时，每条接线都要对应已列出的网卡。
- 规划独立保存在控制器上，不写入 Join 脚本、扫描快照、发现拓扑或设备配置。重复导入相同规划不会改变记录。若清单与已保存的规划冲突，命令会停止并保留原规划。修订后请同步更新所维护的 JSON 清单。

进入「服务器 → 服务器详情 → 规划核对」。按本端接口对照规划和最近扫描。LLDP 不可用、尚未收到邻居和已发现不同对端分别显示。多个邻居需要人工核实。托管前的旧快照不参与核对。

新增或修订时，点击输入框可选择候选项，也可输入关键词筛选或手动填写。本端网卡可按接口名、RDMA 设备名、MAC 或 PCI 地址查找。对端设备可从当前网卡的 LLDP 邻居和已录入设备中选择。更换对端设备后，请重新选择或填写该设备的端口。

1. 如果现场接线错误，保留规划，修复实际接线后重扫两端并重新计算拓扑。
2. 如果规划错误，点击「处理冲突」，逐项修订。托管节点可以带入采集值，只有唯一 LLDP 邻居会被填入对端字段。缺失的值不会清空原规划。
3. 点击「核对修改」，检查原规划、最近采集和新规划。选择「确认修订规划」才写入。移除已有规划也需确认。设备管理权限允许修订，审计记录操作人、来源、设备和端口。若核对期间发生重扫或其他编辑，请刷新后重新核对。

### 2.4 日常运维和网卡变更

- 在服务器详情核对最近成功采集时间、HCA、Bond 成员和对端端口。改线后复扫两端，重新计算拓扑。扫描失败保留上次成功快照。
- 在凭据管理查看引用数量。修改共享凭据会影响所有关联设备的后续连接。分批轮换时先创建新凭据，逐台编辑、测试连接并复扫，确认旧凭据引用为零后再删除。主动加入的主机密钥变更时，先通过独立渠道核验新身份，再下线旧记录并重新签发。
- 每个启用无损的物理口或 Bond 主接口必须有 VLAN 1–4094。网络目标仅保存到控制器，实际 VLAN 需提前在节点配置并启用。若没有保存网络目标，控制器使用扫描到的 VLAN。
- 在「无损参数」选择优先级 3、ECN NP/RP 和 PFC，保存后排空流量，确认设备及接口，再选择「下发网卡配置」。需同时具有 `qos` 和 `apply` 权限。仅支持已绑定凭据的 `linux-inventory` 和支持远程命令的主动加入节点。节点账户需具备实际配置权限及 `mlnx_qos`、`cma_roce_tos`、iproute2 和 mlx5 sysfs 支持。控制器不会自动提权。
- 控制器逐卡核对 PCI、驱动、Bond 和实际 VLAN。启用时设为 DSCP 信任，按目标配置优先级 3 的 NP/RP，开启 ECN 时设置 CNP DSCP 48 和 ToS 106。显式修改 PFC 时仅修改优先级 3，保留其他优先级。写后核验，失败尝试逆序恢复。若连接中断或结果未知，应先重扫并人工核对。运行时参数重启后需重新验证。尚未进行真机验收。

## 3. 交换机注册

### 交换机准备

推荐在「新增交换机」选择已有凭据或新建密码、私钥或控制器密钥凭据，填管理 IP 和 SSH 端口后点击「测试连接」。直连主机信任要求见 2.1。下列示例适用于选择「控制器现有 SSH 配置 / 环境变量」的设备。在控制器服务账户下选择对应驱动，先用 `inspect` 验证只读访问。此命令只输出快照，不写入清单。

| 驱动 | 接入目标 | 当前可验收范围 |
|---|---|---|
| `sonic-ssh` | OpenSSH 别名 `leaf-a0` 或 `user@host` | SONiC 接口状态、计数及可用的 QoS 数据。当前驱动未采集 LLDP，无法单靠此驱动推导完整交换机互联 |
| `fakenos` | `127.0.0.1:27001` | 167 实验隧道下的 NX-OS 模拟设备。支持接口和 LLDP 验证，不能代表真实交换机调优能力 |

**SONiC 示例**。先将核验过的交换机主机公钥放入服务账户的 known_hosts。使用现有只读身份，在该账户的 `~/.ssh/config` 中配置别名。

```sshconfig
Host leaf-a0
    HostName 10.20.0.31
    User readonly
    Port 22
    IdentityFile ~/.ssh/goroce_switch
    IdentitiesOnly yes
    StrictHostKeyChecking yes
```

```sh
./goroce inspect -driver sonic-ssh -target leaf-a0
```

**FakeNOS 示例**。以下依赖[仿真实施清单](deployment-checklist.md)中的隧道与凭据文件。在启动 serve 的同一终端设置，已启动的服务需通过其启动配置注入相同变量。

```sh
lab="$HOME/Library/Application Support/GoRoCE/pilot/direct"
export GOROCE_FAKENOS_USER=pilot
export GOROCE_FAKENOS_KNOWN_HOSTS="$lab/known"
export GOROCE_FAKENOS_PASSWORD="$(cat "$lab/auth")"
export GOROCE_FAKENOS_LAB=1
./goroce inspect -driver fakenos -target 127.0.0.1:27001
```

### 3.1 Dashboard 注册

1. 打开[交换机](http://127.0.0.1:8080/switches) →「新增交换机」。
2. 设备名称填 `leaf-a0`，Driver 选 `sonic-ssh`，接入目标填 `leaf-a0`。使用 167 模拟设备时改选 `fakenos`，目标填 `127.0.0.1:27001`。设备名要与邻居通告匹配。
3. 点击「保存并扫描」。进入设备详情的「网络接口」核对端口和状态。对于支持 LLDP 的驱动，在同一行查看「接线发现 · 对端设备 / 端口」，点击对端链接可跳转并高亮相应接口。
4. 依次接入其他 Leaf 和 Spine。仿真示例中 `spine-a0` 的目标为 `127.0.0.1:27005`，核对 Leaf 的 Eth1/33 与 Spine 的 Eth1/1。

### 3.2 CLI 注册

在控制器上准备 JSON 数组。每台设备一项，名称、Driver 和接入目标与页面相同。下面示例为一台 SONiC 交换机。

```sh
cat > switches.json <<'JSON'
[
  {"Name":"leaf-a0","Driver":"sonic-ssh","Target":"leaf-a0"}
]
JSON
./goroce enroll -port 8080 -file switches.json -scan -parallel 2
```

如选择 167 仿真环境，改用以下清单。

```sh
cat > sim-switches.json <<'JSON'
[
  {"Name":"leaf-a0","Driver":"fakenos","Target":"127.0.0.1:27001"},
  {"Name":"spine-a0","Driver":"fakenos","Target":"127.0.0.1:27005"}
]
JSON
./goroce enroll -port 8080 -file sim-switches.json -scan -parallel 2
```

CLI 打印各设备 ID 和名称。重复执行会复用同名且驱动、目标一致的记录，带 `-scan` 会再次采集。遇到同名但配置不同的记录会停止，保留之前成功的设备。扫描并发支持 1–6，建议从 2 开始。

## 4. 联合验收、重试和下线

### Dashboard 核对顺序

1. 在[首页](http://127.0.0.1:8080/)核对接入总数、服务器数、交换机数和 LLDP 邻居数。设备列表每页 16 行，支持勾选后「批量扫描」。
2. 在设备列表点「更多 → 接口」查看快照，点设备名查看详情。「更多 → 扫描」更新单台设备。最近采集时间代表上次成功快照，不代表设备持续在线。
3. 打开[拓扑](http://127.0.0.1:8080/topology) →「接线发现」→ 核对本端接口、对端设备与端口 →「重新计算」。改线后先扫描两端，再重新计算。平面和轨道按接线证据推导，无需录入。
4. 仿真样例核对 `node-001/enp65s0f0 ↔ leaf-a0/Eth1/1`。若只有单侧信息，先查待确认项，再补齐双向 LLDP。拓扑内设备数可能小于接入清单。

### CLI 核对与单台重扫

在控制器上运行。先查看实际 ID，再将下方 5 替换为目标 ID。管理令牌路径按部署调整。

```sh
api=http://127.0.0.1:8080/api/v1
token_file="$(./goroce token path -port 8080)"
controller_request() {
  printf 'Authorization: Bearer %s\n' "$(cat "$token_file")" | curl -fsS -H @- "$@"
}
controller_request "$api/devices" | python3 -c '
import json, sys
for d in json.load(sys.stdin):
    print(d["ID"], d["Name"], d["Driver"], d["Target"], (d["Snapshot"] or {}).get("Time", "待扫描"))'
id=5
controller_request -X POST "$api/devices/$id/scan" | python3 -m json.tool
controller_request "$api/topology" | python3 -m json.tool
```

| 现象 | 操作 |
|---|---|
| 401 或文件已失效 | Dashboard 重新验证对应端口的管理令牌。节点侧先查设备是否已登记，未登记才重新签发 |
| 节点连接超时或证书不匹配 | 核对注册入口、管理路由、时钟、控制器指纹及是否重启。保持证书验证开启 |
| 已登记但 SSH 回连失败 | 核对回程端口、采集用户、sshd 实际主机公钥、authorized_keys、Python 3 和主机公钥路径。旧版固定命令节点还需检查 goroce 路径 |
| 交换机保存后采集失败 | 用同一服务账号和环境运行 inspect，检查主机密钥、只读命令权限、SSH 别名或模拟隧道。修复后重扫原记录 |
| 设备名称或目标冲突 | 先查现有资产。已托管节点只允许修改名称。更换管理地址或主机密钥需核实设备身份，旧记录下线后重新加入 |

### 下线和重新加入

1. 确认业务已迁移并排空，记录已保存的配置和接线。未登记的节点在「签发节点脚本」中撤销待加入项。
2. 在节点用采集账号核对控制器公钥指纹，备份 `~/.ssh/authorized_keys`，仅移除与该控制器公钥匹配的 `GoRoCE-controller` 或旧版 `GoRoCE-managed` 授权。若使用共享账号密码或其他密钥，按实际授权范围撤销访问。保留独立运维通道。
3. 在「服务器 → 更多 → 删除」核对设备名并确认。删除清单、快照、本机网络与无损目标、凭据关联和主机绑定。保留审计记录和共享凭据。删除不会清理节点授权或回滚已执行的网卡配置。
4. 复扫对端并重新计算拓扑。重新加入时核验节点身份，使用新的脚本或选择已有凭据。交换机同样需在设备侧回收相应访问权限。
