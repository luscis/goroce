# GoRoCE 节点上线与交换机注册

首次实施建议先接一台 Linux 节点、一台直连 Leaf 和一台相邻 Spine。确认 HCA、端口和 LLDP 接线后再扩大批次。本文对应 `serve -discover` 的实际发现视图。已有 167 Docker 环境见[仿真实施清单](deployment-checklist.md)。

| 对象 | 管理员在控制器操作 | 设备侧操作 | 完成标志 |
|---|---|---|---|
| Linux 节点 | 在「服务器」签发文件，或执行 `goroce invite` | 用采集账户执行一次 `goroce join -file ./node-001.join` | 控制器 SSH 回连成功，服务器列表出现「已接管 · SSH」及采集时间 |
| 交换机 | 在「交换机」新增并扫描，或执行 `goroce enroll -file switches.json -scan` | 预先启用管理 SSH、只读账号和所需的 LLDP 功能 | 列表出现采集时间，详情能看到接口和可用的邻居数据 |

同一设备在 Dashboard 和 CLI 中任选一种方式办理。签发文件只创建邀请，节点执行加入后才进入资产清单。交换机由控制器登记和采集，设备上无需部署 GoRoCE。

![节点向控制器注册，控制器向节点和交换机发起 SSH 采集](images/device-onboarding.svg)

## 1. 控制器准备

### 管理网和进程

示例控制器地址为 `10.20.0.10`，节点为 `10.20.0.21`，Leaf 为 `10.20.0.31`。换成实际管理地址。控制器需要能直接解析并访问节点的 SSH 地址。节点注册不读取控制器的 SSH 别名、跳板机或代理配置。

| 发起方 → 目的端 | 示例地址 | 用途 |
|---|---|---|
| 运维人员 → 控制器本机 | `127.0.0.1:8080` | Dashboard、管理 API 和 CLI |
| 节点 → 控制器管理口 | `10.20.0.10:8443` | HTTPS 校验文件和提交注册，只在加入时使用 |
| 控制器 → 节点 | `10.20.0.21:22` | SSH 首次采集、后续扫描 |
| 控制器 → 交换机 | `10.20.0.31:22` | SSH 读取接口和驱动支持的数据 |

**在控制器上**，从仓库根目录构建。下方第二个二进制用于 Linux x86-64 节点，ARM64 节点将 GOARCH 改为 arm64 并相应调整文件名。

```sh
umask 077
go build -o ./goroce ./cmd/goroce
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ./goroce-linux-amd64 ./cmd/goroce
./goroce serve -discover -db direct.db -port 8080 -join-addr 10.20.0.10:8443
```

- `-join-addr` 填控制器本机已配置的具体管理 IP 和端口。只向节点管理网开放。省略时注册服务监听回环地址的动态端口，适合本机测试。远端使用时可按签发窗口给出的 SSH 转发命令建立隧道。控制器到节点的回程仍需可达。
- 保持服务运行，命令行管理另开终端。使用同一工作目录、数据库和密钥重启。若控制器重启，尚未使用的文件需重新签发。不要同时运行两个服务占用同一端口。
- 已部署服务直接核对启动参数。使用 FakeNOS 时先按[交换机准备](#交换机准备)设置服务进程环境。

### 控制面认证

打开 [登录页](http://127.0.0.1:8080/login)，选择「获取初始令牌」查看控制器本机命令。输入管理员令牌或授权令牌后再进入「服务器」或「交换机」。读取设备、拓扑、实时性能也需要认证。可从左下角设置退出。丢失令牌时按[管理员恢复步骤](../README.md#设备管理令牌)操作。远程运维可在工作站运行 `ssh -NT -L 8080:127.0.0.1:8080 admin@10.20.0.10` 后访问同一网址。

| 文件 | 存放与用途 |
|---|---|
| 管理令牌 | 首次启动自动生成。Linux 默认 `~/.config/GoRoCE/8080.token`，macOS 默认 `~/Library/Application Support/GoRoCE/8080.token`。CLI 按端口自动读取。若自定义 `-token-file`，serve、invite、enroll 使用同一路径 |
| 控制器私钥 | 默认 `direct.db.controller-key`，可用 `-controller-key` 指定。权限 0600，与数据库一起受控备份。丢失后新密钥不能接管原节点 |
| 单节点注册文件 | 包含注册地址、TLS 证书、控制器 SSH 公钥、指纹、设备名、管理目标和一次性凭据。按敏感文件交付，禁止提交仓库或粘贴到工单。管理令牌和控制器私钥始终留在控制器 |

## 2. Linux 节点上线

### 2.1 准备节点

选用可通过 SSH 公钥登录的低权限采集账户，例如 `collector`。确保 sshd 提供 Ed25519 主机密钥、支持 authorized_keys 的 restrict 和强制命令，且采集账户能读网卡信息。建议先核实节点时钟、Python 3、RDMA 驱动和 LLDP 服务。

在控制器上通过已验证的管理通道交付 Linux 二进制。下列 scp 示例假定已有运维登录权限，也可由节点管理员通过软件分发系统安装。

```sh
scp ./goroce-linux-amd64 admin@10.20.0.21:~/
```

在节点上由管理员安装到固定位置。

```sh
sudo install -m 0755 ./goroce-linux-amd64 /usr/local/bin/goroce
python3 --version
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
/usr/local/bin/goroce collect
```

`collect` 只在本机输出采集 JSON，可检查 Interfaces、RDMA、Neighbors 和 LLDP。邻居为空时先确认本机 lldpcli 或 networkctl 能读取 LLDP 信息。

### 2.2 签发一份注册文件

**Dashboard 路径**。控制器打开[服务器](http://127.0.0.1:8080/servers) →「签发注册文件」→ 填写下表 →「下载注册文件」。保留「等待节点加入」窗口，可复制命令并展开「控制器公钥与指纹」。

| 表单 | 示例 | 说明 |
|---|---|---|
| 节点管理地址 | `10.20.0.21` | 默认端口 22。自定义端口写 `10.20.0.21:2222`。登录用户名由节点运行 join 的账户确定 |
| 设备名称 | `node-001` | 留空默认取管理地址。建议与 LLDP 系统名一致，便于匹配接线 |

**CLI 路径**。在控制器上执行以下等效命令。输出文件必须是新路径。

```sh
./goroce invite -port 8080 -name node-001 -target 10.20.0.21 -out node-001.join
```

每份文件绑定一个名称和管理地址，有效期 10 分钟，只能成功登记一次。再次签发同名或同目标文件会撤销旧邀请。下载和命令行生成二选一。浏览器下载时以实际保存的文件名为准。

### 2.3 交付并主动加入

通过可信渠道把注册文件送到对应节点。以下在持有注册文件的机器上执行，浏览器下载时先切换到下载目录。

```sh
chmod 600 node-001.join
scp ./node-001.join collector@10.20.0.21:~/
```

在节点上以 **collector** 登录，核对控制器启动日志或签发窗口中的指纹。不要用 sudo 执行 join，否则授权会落到 root 账户。可用以下命令查看文件里的指纹并执行加入。

```sh
python3 -c 'import json; print(json.load(open("node-001.join"))["Fingerprint"])'
goroce join -file ./node-001.join
```

如果 sshd 使用其他位置的 Ed25519 主机公钥，在 join 命令后追加 `-host-key /实际路径/ssh_host_ed25519_key.pub`。只提供公钥。完成登记后清理节点、下载目录和中转目录里的注册文件。

**执行后发生什么**

1. 节点通过文件中的证书验证控制器，预检邀请及目标绑定。节点将控制器公钥追加到当前账户的 `~/.ssh/authorized_keys`，标记为 `GoRoCE-managed`。这条授权仅允许执行固定路径的 `goroce collect`。
2. 节点提交 SSH 用户和主机公钥。控制器一次性消费邀请，保存设备 ID 和主机公钥，使用 `linux-managed` 驱动发起 SSH 回连。节点无需常驻注册进程，也无需持有管理令牌。
3. 控制器核验 SSH 主机公钥并读取 HCA、网口、Bond、LLDP 和硬件快照。当前管理范围为首次自动采集和后续按需扫描。注册不会自动修改 PFC、ECN 或 Bond，也不会开启秒级监控。

### 2.4 验收与重扫

- **节点终端**应显示设备 ID 和「控制器 SSH 回连成功，首次采集完成」。
- **Dashboard** 在等待窗口点「查看节点」，或进入「服务器」→ 点击设备名 →「概览」的 HCA 卡片或「网络接口」。核对 enp 接口、PCI、HCA、RDMA 端口、Bond 模式和交换机端口。
- **已登记 · 待回连** 表示控制面尚未得到第一份快照。检查 SSH 回程和采集账户，随后点「更多 → 扫描」。已经登记的设备无需再运行 join。

## 3. 交换机注册

### 交换机准备

在控制器服务账户下选择对应驱动，先用 `inspect` 验证只读访问。此命令只输出快照，不写入清单。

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
| 已登记但 SSH 回连失败 | 核对回程端口、采集用户、sshd 实际主机公钥、authorized_keys、二进制路径及 Python 3。先在节点以采集用户执行 `goroce collect`，再由控制器重扫 |
| 交换机保存后采集失败 | 用同一服务账号和环境运行 inspect，检查主机密钥、只读命令权限、SSH 别名或模拟隧道。修复后重扫原记录 |
| 设备名称或目标冲突 | 先查现有资产。已托管节点只允许修改名称。更换管理地址或主机密钥需核实设备身份，旧记录下线后重新加入 |

**下线**。在服务器或交换机列表点「更多 → 删除」并确认，移除控制器的设备记录及快照。Linux 节点还需由采集账户核对并移除 `~/.ssh/authorized_keys` 中对应的 `GoRoCE-managed` 行，保留其他授权。若加入中途被中断且决定放弃接入，也应检查该行。交换机侧按运维流程回收专用凭据。
