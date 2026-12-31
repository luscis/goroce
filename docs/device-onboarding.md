# GoRoCE 节点上线与交换机注册

| 接入方式 | 适用场景 | 操作 |
|---|---|---|
| 主动加入（推荐） | 批量部署、长期管理、配置下发 | 在「新增服务器」保存管理地址，下载 Join 脚本并在节点执行。批量接入可勾选多台服务器下载 ZIP，或使用「签发节点脚本」 |
| SSH 直连 | 已有服务器、快速接入、免安装 GoRoCE | 在「服务器 → 新增服务器」选择「SSH 直连」，选择或创建凭据，测试连接后保存并扫描 |
| 交换机 | H3C Comware 7、NetworkOS E550 24T16X、Huawei S5720S-28P-SI-AC、迈普 NSS5820-54XQFP(V1)、NVIDIA MSN2010-CB2F、Cisco Nexus 93180YC-FX3、SONiC、FakeNOS | 在「交换机 → 新增交换机」中选择驱动、凭据和端口，测试并扫描 |

![节点主动加入、控制器 SSH 采集与交换机接入](images/device-onboarding.svg)

## 设备编号和主机名

在控制台新增或编辑设备时，可只填写编号后缀，也可粘贴完整编号。

- 服务器固定使用 `NODE-`，输入 `001` 或 `15-3` 即可。手工批量签发节点脚本时也可省略 `NODE-`。
- 交换机默认使用 `LEAF-`，可切换到 `SPINE-` 或 `CORE-`。后缀可用平面字母加数字（如 `A0`）或一段或多段数字（如 `15-3`）。粘贴 `[SPINE-B0]` 会自动选中 `SPINE-` 并填入 `B0`。

补全的编号按小写保存，完整编号保留原始大小写。页面以大写加方括号预览编号，设备清单内不区分大小写判重。

留空时，系统在首次 Join 或扫描后用设备上报的主机名作为默认编号。主机名保留原始大小写。默认编号不符合规范时会提示，可在「编辑」中改为规范编号。主机名重复时请指定唯一编号。扫描不会覆盖已确定的编号。编号、主机名、管理地址和数据库记录 ID 分开显示，修改编号不会修改设备的系统主机名。

「网络接口」按物理端口显示所属接口或 Bond 上的 VLAN 和 IPv4、IPv6 地址。Bond 的多条成员记录可显示相同地址，最近扫描的网络配置按逻辑接口统计一次。配置目标单独保存，扫描不会修改目标。

「网络配置目标」在 VLAN ID 旁显示实际子接口名和 Linux 接口别名（`ifalias`）。父接口和 VLAN ID 唯一匹配时，页面按子接口名展示最近扫描的 IPv4 主路由表中由内核生成、带首选源地址的直连路由（`proto kernel scope link`）。旧版托管节点缺少这些字段时，控制器在重扫时通过 SSH 补读。无法读取或匹配不唯一时保留原扫描结果。

例如，VLAN 852 的设备名为 `ipsan-0`，直连路由为 `9.9.9.0/24 dev ipsan-0 proto kernel scope link src 9.9.9.13`。`9.9.9.0/24` 是目的网段，地址框按接口上报的地址和前缀长度填写 `9.9.9.13/24`。扫描预填时保留 `ipsan-0`。添加配置时可以指定设备名，留空则使用父接口名加点号和 VLAN ID，例如 `bond1-roce.852`。别名和直连路由只读。

物理接口表默认折叠链路已断开、无 VLAN、无 IP、无 LLDP 邻居且未加入 Bond 的网卡。按端口跳转时自动展开。网络配置区单独折叠未配置 VLAN 或可配置地址、也没有保存目标的独立网卡，并标明其中链路 UP 的数量。展开后即可添加配置。

## 1. 控制器准备

在控制器管理 IP 为 `10.20.0.10` 的示例中执行下列命令。请替换为本机实际地址。

```sh
umask 077
go build -o ./goroce ./cmd/goroce
./goroce serve -discover -db direct.db -port 8080 -https-addr 10.20.0.10:8082 -tls-cert console.crt -tls-key console.key
```

将示例 IP 换成节点可达的管理地址，证书的 IP SAN 须包含该地址。[管理页面](https://10.20.0.10:8082/login)和 Join 默认共用 HTTPS 端口及证书。用服务账户读取[管理员令牌](usage.md#设备管理令牌)。节点需支持 TLS 1.3，控制器需能回连节点的 SSH 端口。变更地址或证书后，重启服务并重新签发待加入节点的脚本。

本地 HTTP 管理入口仍为 `127.0.0.1:8080`。如需单独配置注册监听地址，显式指定不同的 `-join-addr`。未设置 `-https-addr` 和 `-join-addr` 时，Join 使用回环动态端口，仅供本机测试或 SSH 隧道。

**节点程序准备**。在仓库根目录运行 `make release` 和 `make verify`。根据控制器架构选择 `dist/` 中的压缩包，x86_64 对应 amd64，aarch64 对应 arm64。每个包都包含 `goroce` 和两种 Linux 架构的节点程序。解压并进入目录，运行 `sha256sum -c SHA256SUMS` 校验文件。已有控制器只需构建节点程序时，在源码目录运行 `make node-binaries`，将整个 `node-binaries/` 目录复制到控制器上。

启动时指定节点目录，systemd 部署请使用绝对路径。Linux 控制器省略此参数时只能提供自身架构的程序。下面的启动命令替代上面的 `serve` 命令。

```sh
./goroce serve -discover -db direct.db -port 8080 -https-addr 10.20.0.10:8082 -tls-cert console.crt -tls-key console.key \
  -node-bin-dir ./node-binaries
```

指定目录后只分发该目录的构建。控制器启动时检查 Go 程序路径及目标系统、架构并载入内存。目录仅允许可信发布人员写入。更新程序后重启控制面，确认签发页列出 `amd64` 和 `arm64`。如果仅因缺少对应架构而在预检时失败，注册地址与证书未变且邀请仍有效时，可直接重试原脚本。已注册节点不会被自动升级。

控制器私钥默认位于 `direct.db.controller-key`，可通过 `-controller-key` 指定，权限 0600。请将数据库和对应私钥分别受控备份。控制器使用派生密钥加密保存密码和 SSH 私钥。页面可下载公钥、核对指纹。管理员或持有 `credential_export` 权限的用户重新验证登录令牌后，可加密下载独立 SSH 私钥。控制器私钥需单独备份。更换或丢失控制器密钥会导致旧凭据无法解密，节点也不会信任新的控制器公钥。

### 独立 SSH 私钥凭据

在「设置 → 凭据管理 → 新增凭据」选择「SSH 私钥」，填写凭据名称和 SSH 用户名。可让控制器生成一对独立的 Ed25519 密钥，或上传无口令的 OpenSSH、PEM 私钥文件（最大 64 KiB）。也可以直接粘贴私钥。

保存后展开「查看公钥」，下载该凭据的 `goroce-key-编号.pub`，或复制导入命令在 Linux 目标账号下执行。交换机按设备支持的方式导入公钥。然后在服务器或交换机的 SSH 直连表单中选择「已有凭据」并测试连接。直接在设备表单生成密钥时，点击「生成并保存凭据」后会自动选中新凭据。

Linux 导入命令默认使用 `restrict`。如果要用这把独立密钥打开交互式 Console，复制命令前勾选「导入时允许 Console 分配终端（PTY）」。导入命令仅在新增公钥时使用 `restrict,pty`。已安装时请先备份 `~/.ssh/authorized_keys`，核对指纹，仅在匹配的公钥行将 `restrict` 改为 `restrict,pty`，保留其他限制。控制器采集密钥的导入方式不变。

编辑时默认保留原私钥。轮换多台设备共用的密钥时，建议先新增凭据并在各设备授权新公钥，验证连接并切换绑定后，再移除旧授权。

## 2. Linux 节点上线

使用专用低权限采集账户，例如 `collector`。准备 Python 3、iproute2、RDMA 驱动及 SSH。Linux 节点统一通过 `lldpd` 发现邻居。`linux-ssh` 直连无需安装 GoRoCE。主动加入由注册脚本下载并安装。旧版固定命令授权仍依赖原节点上的 `goroce collect`。

### 2.1 已有 SSH 信任时直接接入

1. 在「设置 → 凭据管理」新增凭据。选择控制器密钥、密码或无口令 SSH 私钥，填写采集账号。服务器也可在录入表单中同时创建并绑定凭据。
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

3. 直连凭据使用实际主机名或 IP，端口单独填写。管理员点击「测试连接」或单台设备的「重新扫描」后，首次连接会显示地址、算法和 SHA256 指纹。先通过设备控制台或可信的运维记录核对，匹配后点击「信任并重试」。取消不会添加主机密钥。密钥变化时连接会被阻止，请核实设备身份和换钥记录。测试连接不保存资产。
4. 在「新增服务器」选择「SSH 直连」和已有凭据，填写名称及地址，测试通过后保存并扫描。批量方式使用 `./goroce enroll -file servers.json -scan`，清单示例为 `[{"Name":"node-001","Driver":"linux-ssh","AccessMethod":"ssh","Target":"10.20.0.21:22","CredentialID":1}]`。编号以凭据管理页面为准。

服务器和交换机的 SSH 直连都使用控制器服务账户的 `~/.ssh/known_hosts` 或 `GOROCE_SSH_KNOWN_HOSTS` 指定的文件。控制器需要写权限才能在网页确认。批量接入可预先录入核验过的主机公钥，非默认端口使用 `[地址]:端口`。也可通过 [CLI 或 Python SDK](api-clients.md) 核对单台设备。

### 2.2 主动加入与批量分发

在「服务器 → 新增服务器」选择「主动加入（推荐）」，填写节点名和管理地址，端口默认 22。保存后显示「已录入 · 待加入」。点击「下载 Join 脚本」，也可以勾选多台服务器下载 ZIP。直接签发新节点脚本时，选择「签发节点脚本」，每行填写节点名和管理地址，用空格分隔。

控制器 CLI 支持同一份 JSON 清单先录入再签发。只提供 `Name` 和 `Target` 时，`enroll` 默认使用 `linux-ssh` 驱动并将 `AccessMethod` 设为 `join`，无需 SSH 凭据。`-scan` 会跳过待加入的节点。注册完成后控制器自动回连，采集 RoCE 网卡和 LLDP 邻居。

已通过 SSH 凭据接入的服务器可在详情页下载 Join 脚本。名称和管理地址必须与已有记录一致。成功注册后沿用原设备 ID，保留网络目标、QoS 配置及审计记录。旧凭据解除关联，共享凭据仍可供其他设备使用。首次回连失败时保留并标记托管前的快照，检查 SSH 并重扫成功后才可下发配置。修改名称、管理地址或驱动以及删除设备会撤销已签发的脚本。

```sh
umask 077
./goroce invite -name node-001 -target 10.20.0.21
scp ./node-001.py collector@10.20.0.21:~/

cat > nodes.json <<'NODES'
[{"Name":"node-002","Target":"10.20.0.22"},{"Name":"node-003","Target":"10.20.0.23:2222"}]
NODES
./goroce enroll -file nodes.json
./goroce invite -file nodes.json
unzip goroce-nodes.zip -d node-scripts
```

单台默认输出 `设备编号.py`，CLI 省略 `-name` 时输出 `join.py`，多台输出 `goroce-nodes.zip`，每台节点只接收自己的脚本。使用 `-out` 可改变输出路径，已有文件不会被覆盖。脚本含一次性凭据，签发后 1 小时内有效。不要提交到仓库、粘贴到工单或在调试日志中输出脚本内容。重签相同名称或地址会作废旧凭据。未用的脚本可在「签发节点脚本 → 待执行脚本」撤销。控制器重启导致注册证书或地址变化时请重新签发。

在目标节点以实际采集账号执行。默认读取 `/etc/ssh/ssh_host_ed25519_key.pub`，自定义路径可作为第一个参数传入。

```sh
python3 ./node-001.py
```

脚本使用内嵌证书校验 HTTPS 入口，先上报主机名、发行版、版本、CPU 架构、采集账号和 SSH 主机公钥。节点私钥留在本机。核对邀请绑定后，从控制器下载匹配的程序，校验长度和 SHA-256，执行版本及 `join` 检查。检查通过后原子替换当前用户的 `~/.local/bin/goroce`，导入控制器公钥，最后提交注册确认。控制器核销邀请并通过 SSH 执行 `"$HOME/.local/bin/goroce" collect`。在「设置 → 凭据管理 → 主动加入的节点」核对上报的系统和身份信息。

**升级已托管节点**

在「服务器」中打开节点详情，选择「下载升级脚本 → 生成并下载」。也可勾选多台服务器批量下载，或用原名称和管理地址重新执行 `goroce invite`。新脚本在一小时内有效，成功执行后即失效。以原采集账号运行新文件，例如：

```sh
python3 ./node-001.py --install-lldpd
```

无需安装 lldpd 时省略 `--install-lldpd`。控制器在下载前和提交时都核对原 SSH 主机公钥和采集账号，主机密钥不匹配时停止。升级脚本校验下载的 SHA-256 和程序版本输出，在本机检查成功后原子替换 `~/.local/bin/goroce`，保留 `authorized_keys`、设备 ID、接线规划和策略。控制器更新安装记录并重新扫描。出现 `Upgraded` 即表示升级已登记，若回连失败，可修复 SSH 后重新扫描。

#### 网络服务与 RoCE 检查

首次加入、升级和执行 `~/.local/bin/goroce join` 时，程序会检查节点上的无损配置服务。

- 有 `roce-checker.service` 时保留原服务。服务空闲且定时器运行时，概览显示「等待触发」，并列出上次执行结果和定时器的开机状态。
- 确认没有 `roce-checker.service` 时检查 `goroce.service`。已有单元保持原样。两者都没有时，Join 在节点安装并启用 `goroce.service`。安装需要 root 或非交互式 sudo，权限不足会中止本次 Join。无法查询 systemd 时提示并跳过安装。
- 只读检查用 `goroce join --local-only`。如需安装服务但跳过控制器通知，可用 `goroce join --local-only --install-service`。

**为存量节点安装无损服务**

1. 在「设备管理 → 服务器」打开节点，点击「重新扫描」。已绑定 SSH 凭据或通过 Join 托管的 Linux 节点，在确认两项服务均不存在时显示「安装服务」。状态未知、已有服务或仿真节点不显示此操作。
2. 从「概览」「网络接口」或「无损参数」点击「安装服务」，核对管理地址和 CPU 架构。安装需要管理员或同时具有 devices、scan、qos、apply 权限的令牌。节点需有 systemd、Python 3 和 root 或非交互式 sudo 权限。
3. 安装服务无需 RDMA 网卡、网卡配置工具或已保存的策略。没有可用的 RDMA 物理口或无损目标时，点击「确认安装」。有可用目标时，可选「仅安装」。这两种方式都会写入空配置，不修改网卡。要同时应用目标，先核对 NP、RP、PFC、策略版本和物理口，确认网卡工具可用并排空相关端口的流量，再点击「安装并下发」。
4. 控制器通过已绑定的 SSH 连接传输 Linux 程序、systemd 单元及配置。节点校验程序 SHA-256，安装到 `/usr/local/libexec/goroce`，写入 `/etc/systemd/system/goroce.service` 和 `/etc/goroce/lossless.json`，随即启用并启动服务。若目标文件已存在，安装会停止并保留原文件。
5. 在任务中心确认服务已运行且开机启用。选择「安装并下发」时还会回读网卡参数。失败时，查看任务中的错误日志。服务启动失败时，安装器会在清理本次新建的文件前读取 systemd 状态和本次启动的无损配置检查结果。任务只保存已识别的错误字段，不保存原始 SSH 输出或完整系统日志。

例如，`Status=preflight Port=1 Stage=NP Reason=missing` 表示预览中第一个物理口缺少优先级 3 的 ECN NP 接口。任务会显示网口名和对应的 sysfs 路径。此时预检尚未写入网卡配置。若连接中断或未取得检查结果，先重新扫描，并在节点执行 `systemctl status goroce.service` 和 `journalctl -u goroce.service -b` 核对结果。

`goroce.service` 在网络上线后执行一次 `/usr/local/libexec/goroce restore-lossless`。Join 自动安装时没有策略，不修改网卡。使用「无损参数」确认下发且物理口回读验证通过后，节点将配置原子写入 `/etc/goroce/lossless.json`。仅保存控制器目标不会更新该文件。开机时重新核对网卡名、PCI、驱动、RDMA 设备和 Bond 成员关系，检查失败则停止恢复。若后来安装了 `roce-checker.service`，GoRoCE 跳过恢复。此服务只处理无损参数，保留原有 ifcfg、Bond、VLAN 和地址配置。

`goroce join --local-only` 和服务器完整扫描会检查 network.service、NetworkManager 和 lldpd 的运行状态和开机启用状态，并分别检查当前账号能否通过 `nmcli` 和 `lldpcli` 读取数据。无法查询 systemd 时显示未知。服务未运行或尚未收到 LLDP 邻居时仍可登记。检查不会启动或修改 NetworkManager。

部分节点通过传统网络脚本启动。若 `network.service` 显示 `active (exited)`，表示启动流程已执行完成。NetworkManager 已屏蔽时无需为采集而启用它。请单独检查 LLDP 服务、接口状态、地址和路由。`generated` 表示服务单元由系统动态生成，控制器会另查 `systemctl is-enabled network.service`。无法确认时提示人工核对。可在「网络接口」中[核对并导入已有 ifcfg](bonds.md#核对并导入已有-ifcfg)。

服务器「概览」顶部和「网络接口」显示最近一次完整扫描的服务状态，点击「重新扫描」更新。旧版 Join 节点未上报服务状态时，控制器通过 SSH 补读，读取失败时概览显示「未采集」。SSH 直连节点使用控制器内置的采集脚本。

需要在首次注册时同时安装和启用服务，可用 `python3 ./node-001.py --install-lldpd` 替代上述命令。安装时依次查找 `yum`、`dnf`、`apt-get`、`apt`，使用首个可用命令，不按发行版或系统版本筛选。APT 安装前会刷新软件包索引。安装或启用服务需要管理员权限，普通采集账号尝试 `sudo -n`。也可由管理员提前安装并执行 `systemctl enable --now lldpd`。发现 lldpad 服务或套接字活跃时跳过服务变更，先核实 DCBX 管理方。保留系统现有接口范围和通告配置。

看到 `Registered` 后，一次性邀请已经核销，即使首次 SSH 扫描失败也无需重新注册。补装 LLDP 时，以原采集账号执行下面的本机命令。安装需要系统已配置的软件源提供 `lldpd` 包。新版节点在检查完成后通知控制器通过 SSH 重扫本机。

```sh
~/.local/bin/goroce join
# 可选，补装和启用 lldpd 后再检查
~/.local/bin/goroce join --install-lldpd
# 仅检查本机，不通知控制器
~/.local/bin/goroce join --local-only
```

示例输出如下。只列出 RDMA 链路层为 Ethernet 的物理网口，按本地接口显示邻居，Bond 成员分别列出。

```text
NetworkManager: active enabled
nmcli: readable
lldpd: installed active enabled
lldpcli: readable
RoCE interfaces
NETDEV  RDMA/PORT  STATE  MAC  BOND  LLDP NEIGHBOR / PORT
enp65s0f0  mlx5_0/1  up  02:00:00:00:01:01  -  leaf-a0 / Eth1/1
enp129s0f0  mlx5_1/1  down  02:00:00:00:01:02  -  no neighbor
```

`no neighbor` 表示读取成功但该口未发现对端。服务刚启动时等一个交换机通告周期再检查。`LLDP unavailable` 表示数据源不可用，以同一采集账号运行 `/usr/sbin/lldpcli -f json0 show neighbors` 检查套接字权限和输出。看到 `Controller scan OK` 表示控制器已保存新快照。若 LLDP 可读且有链路 UP 的 RoCE 端口缺少邻居，控制器将在 35 秒后尝试补扫一次。已有更新的快照时跳过补扫。

新版脚本在采集账号下保存 `~/.local/share/goroce/scan.json`（权限 `0600`），其中包含控制器地址、证书和仅供该节点请求重扫的凭据。请勿外发。升级时自动轮换凭据，删除节点后失效。旧版安装没有这个文件，需以原采集账号执行一次新版升级脚本。控制器地址或证书变化时也需重新签发并执行升级脚本。

看到 `Registered` 和 `Scan OK` 后清理脚本及中转副本。下载或校验失败时不会核销邀请，可在有效期内重试。若登记成功但扫描失败，修复 SSH 和程序路径后直接重扫，勿重复使用脚本。

<a id="join-console"></a>

**Join 节点的 Console 登录**　Join 新增控制器公钥时默认写入 `restrict,pty`，允许分配交互终端，同时保留 SSH 转发等限制。持有 Console 权限的用户可以注册账号的身份登录。请使用权限适当的采集账号，若使用 root 注册，Console 用户也将获得 root 终端。

若希望禁用控制器密钥的 PTY，首次加入时运行 `python3 ./node-001.py --no-pty`。新公钥将使用 `restrict`，仍可执行采集命令。此时可在 Console 选择「临时账号和密码」。已有公钥和升级节点的授权保持不变。

旧节点需要开启 PTY 时，由节点管理员在「设置 → 凭据管理」核对控制器公钥指纹，备份注册账号的 `~/.ssh/authorized_keys`，只将匹配公钥行的 `restrict` 改为 `restrict,pty`，保留其他限制，并确认 SSH 服务允许该账号分配 PTY。重新连接即可，无需重新 Join。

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

- 在「网络接口 → 网络配置目标」查看各网卡或 Bond 的已有配置。首次打开时，表单按最近扫描的 VLAN 和 IP 地址预填管理状态、MTU 和地址，链路本地地址仅供查看。点击「保存网络目标」后才写入控制器。已有目标时，输入框显示保存值，旁边列出最近扫描值。主动清空并保存的目标也会保留为空。
- 在服务器详情核对最近成功采集时间、HCA、Bond 成员和对端端口。改线后复扫两端，重新计算拓扑。扫描失败保留上次成功快照。
- 在凭据管理查看引用数量。修改共享凭据会影响所有关联设备的后续连接。分批轮换时先创建新凭据，逐台编辑、测试连接并复扫，确认旧凭据引用为零后再删除。主动加入的主机密钥变更时，先通过独立渠道核验新身份，再下线旧记录并重新签发。
- 无损配置直接作用于 RoCE 物理口（PF），包括 Bond 的成员口，跳过 VF。无需先保存网络目标或启用 VLAN。下发无损配置时保留现有 VLAN 和 IP 地址。
- 在「无损参数」核对固定的 RDMA 优先级 3 和 CNP 优先级 6，配置 ECN NP/RP 和 PFC，保存后排空流量，确认设备及接口，再选择「下发网卡配置」。需同时具有 `qos` 和 `apply` 权限。仅支持已绑定凭据的直连节点和支持远程命令的主动加入节点。节点账户需具备实际配置权限及 `mlnx_qos`、`cma_roce_tos`、iproute2 和 mlx5 sysfs 支持。控制器不会自动提权。
- 控制器逐卡核对 PF 身份、PCI、mlx5 驱动、RDMA 设备和 Bond 成员关系。启用 NP、RP 或 PFC 时设为 DSCP 信任，自动配置 DSCP 26 → UP 3、DSCP 48 → UP 6。NP/RP 按 RDMA 数据优先级 3 配置，保留优先级 6 的开关。开启 NP 或 RP 时设置 CNP DSCP 48 和 ToS 106。显式修改 PFC 时仅修改优先级 3，保留其他优先级。写后核验，失败尝试逆序恢复。若连接中断或结果未知，应先重扫并人工核对。运行时参数重启后需重新验证。尚未进行真机验收。

## 3. 交换机注册

### 交换机准备

在「设备信息」选择驱动，在「连接与认证」选择管理协议、填写接入目标并选择认证方式。所有交换机驱动均支持 SSH 和 Telnet，设备端需开启所选服务。新增表单默认选择 SSH，编辑时显示已保存的协议。连接失败时不会切换协议。

- SSH 默认端口为 22。Telnet 默认端口为 23，仅支持已保存的用户名和密码凭据。Telnet 明文传输，请仅在隔离管理网使用。
- 批量录入、测试连接和设备 API 使用 `AccessMethod` 指定协议。例如 `[{"Name":"leaf-1","Driver":"h3c-comware7","AccessMethod":"telnet","Target":"192.0.2.10:2323","CredentialID":1}]`。旧清单省略协议时，华为 S5720S 沿用 Telnet，其他型号沿用 SSH。
- 单台检查可使用 `inspect -protocol ssh` 或 `inspect -protocol telnet`。Telnet 账号和密码由环境变量 `GOROCE_TELNET_USER` 和 `GOROCE_TELNET_PASSWORD` 提供。

点击「测试连接」后，结果卡片显示设备报告的型号、系统版本、主机名和接口数。驱动匹配以各驱动的机型和版本校验为准。型号不匹配时可核对识别结果与驱动支持范围。设备未返回可识别的型号时，页面显示「无法确认驱动匹配」。SONiC 和 FakeNOS 使用通用驱动，不核对固定机型。测试不会将设备写入清单。

SSH 交换机只能选择已有凭据，或使用控制器已配置的 SSH 证书或密钥免密登录。密码、私钥和控制器密钥凭据请先在「设置 → 凭据管理」中创建。选择已有凭据时填写管理 IP 和 SSH 端口，点击「测试连接」。直连主机信任要求见 2.1。下列 SSH 别名示例适用于选择「SSH 证书 / 密钥免密」的交换机。在控制器服务账户下选择对应驱动，先用 `inspect` 验证只读访问。此命令只输出快照，不写入清单。

| 驱动 | 接入目标 | 当前可验收范围 |
|---|---|---|
| `h3c-comware7` | 管理地址和端口，或 SSH 别名 | 自动识别 S6520-24S-SI、S7503E-M、S5560X-54C-EI、MSR36-40 和 WX2510H。路由器和无线控制器只读 |
| `networkos-e550-24t16x` | 管理地址和端口，或 SSH 别名 | E550 24T16X，NetworkOS 7.2.5.r1。40 个物理口，只读 |
| `huawei-s5720s-28p-si-ac` | 管理地址和端口，或 SSH 别名 | Huawei S5720S-28P-SI-AC，VRP 5.170。物理端口、累计计数和 LLDP |
| `maipu-nss5820-54xqfp` | 管理 IP 和端口，或 OpenSSH 别名 | 迈普 NSS5820-54XQFP(V1)，MyPower 9.7.1.11。采集端口状态、实际速率、计数器、LLDP 和可确认的 QoS 数据 |
| `cisco-93180yc-fx3` | 管理 IP 和端口，或 OpenSSH 别名 | Cisco Nexus 93180YC-FX3，独立 NX-OS 模式。版本、端口、速率、累计计数、LLDP、CoS 3 的 PFC 和 QoS 组 3 的 ECN。已用模拟 SSH 会话验证，待实机验收 |
| `nvidia-msn2010-cb2f` | 管理 IP 和端口，或 OpenSSH 别名 | NVIDIA MSN2010-CB2F，Onyx 3.10.4006。主机名、版本、端口状态和速率、收发计数、丢弃、错误、暂停帧、ECN 标记、优先级 3 的 PFC 和 ECN 配置及 LLDP 邻居 |
| `sonic-ssh` | 管理地址和端口，或 SSH 别名 | SONiC 需提供 POSIX Shell。采集接口状态、计数及可用的 QoS 数据。当前驱动未采集 LLDP，无法单靠此驱动推导完整交换机互联 |
| `fakenos` | `127.0.0.1:27001` | 167 实验隧道下的 NX-OS 模拟设备。支持接口和 LLDP 验证，不能代表真实交换机调优能力 |

迈普、Cisco 和 NVIDIA 三款硬件驱动在每个会话首次采集、核对或下发前校验型号。迈普读取 `show version` 的 Hardware Model，Cisco 读取 `show version | json` 的 chassis_id，NVIDIA 读取 `show inventory` 的 CHASSIS 料号。Onyx 的 `x86onie` 无法区分机型。旧名称 `nxos-ssh`、`onyx-ssh` 分别兼容上述 Cisco 和 NVIDIA 型号，也执行型号校验。无需重建已有设备。

完整扫描会尝试读取本端物理接口 MAC。H3C、NetworkOS、Huawei 和 Cisco 使用已有的接口输出。Onyx 另读 `show interfaces ethernet`，迈普另读 `show interface switchport`，SONiC 另读 `ip -j link show`。这些附加查询不用于周期采样。设备不支持、命令权限不足或无法识别时，MAC 留空。迈普的地址字段仍需按实际固件输出核对。

H3C 的三款交换机以及 Huawei、迈普、Onyx 和 Cisco 支持[端口 LLDP、LACP 和 VLAN 配置](usage.md#交换机端口)。采集使用只读权限即可，下发时账号需要对应的配置权限。已在 S7503E-M 的一个空闲 DOWN 端口回读验证 Access 与 Trunk 切换、允许列表增删、PVID 修改与恢复、LLDP 关闭与开启、动态聚合组加入与移出以及 Active 和 Passive 切换。测试完成后已恢复端口配置并移除临时组。未验证物理链路协商和其他机型的真实下发。命令核对资料包括 [Huawei LLDP](https://info.support.huawei.com/network/ptmngsys/Web/tsrev_s/en/content/s/38_edesk_lldp_neighbors_failing/edesk_lldp_neighbors_failing_edesk002.html)、[Cisco NX-OS LLDP](https://www.cisco.com/c/en/us/td/docs/dcn/nx-os/nexus9000/103x/configuration/system-management/cisco-nexus-9000-series-nx-os-system-management-configuration-guide-103x/m-configuring-lldp.pdf#page=7)、[NVIDIA Onyx 手册](https://docs.nvidia.com/networking/display/nvidia-onyx-user-manual-v3-10-4706-lts-2022-lts-u7.4706%20LTS%20%282022%20LTS%20U7%29.pdf#page=890) 和迈普的第三方 [LLDP](https://cnttshop.vn/docs/configure-lldp-basic-functions-example)、[VLAN](https://cnttshop.vn/blogs/chuyen-muc-ve-maipu/cau-hinh-vlan-trunking-dhcp-server-tren-switch-maipu-bang-cli) 示例。

**端口聚合只读核对**

| 驱动 | LACP 弹窗使用的查询 |
|---|---|
| [Onyx](https://docs.nvidia.com/networking/display/nvidia-onyx-user-manual-v3-10-4706-lts-2022-lts-u7.4706%20LTS%20%282022%20LTS%20U7%29.pdf#page=879) | `show interfaces port-channel summary` 查询成员和组号，对 LACP 成员用 `show lacp interfaces ethernet` 查询本端模式 |
| [Cisco NX-OS](https://www.cisco.com/c/en/us/td/docs/dcn/nx-os/nexus9000/104x/configuration/interfaces/cisco-nexus-9000-series-nx-os-interfaces-configuration-guide-release-104x.pdf#page=234) | 用 `show running-config interface` 核对 `channel-group` 的组号和模式 |
| [迈普 MyPower 配置示例](https://cnttshop.vn/blogs/chuyen-muc-ve-maipu/huong-dan-cau-hinh-link-aggregation-tren-switch-maipu) | 用 `show running-config interface` 核对 `link-aggregation` 成员模式 |
| [Huawei VRP](https://info.support.huawei.com/network/ptmngsys/Web/tsrev_ce/en/content/ce/02_edesk_dc_trunk_down/edesk_dc_trunk_down_edesk004.html) | 用 `display current-configuration interface` 查询物理口及其所属 Eth-Trunk，同组只查一次 |

**H3C Comware 7 与 NetworkOS E550 接入**

1. 在「交换机 → 新增交换机」选择「H3C Comware 7」或「NetworkOS E550 24T16X」。选择管理协议和凭据后测试连接。使用 SSH 时请核对主机指纹。
2. 扫描后在「端口」查看物理口和 LLDP 邻接。H3C 通过 `display version` 识别机型，保留完整的槽位和端口名称。E550 通过 `show version` 同时核对平台和硬件类型，端口为 `eth-0-1` 到 `eth-0-40`。
3. 点击相应端口的 LLDP、VLAN 或 LACP 即时回读。以下为实机只读验证范围。端口数量来自测试设备的现有板卡。

| 型号 | 版本 | 物理口 | 端口功能 |
| --- | --- | ---: | --- |
| S6520-24S-SI | 7.1.070 R1110P01 | 24 | LLDP、VLAN、LACP 回读和预览下发 |
| S7503E-M | 7.1.070 R7596P07 | 28 | 同上，按槽位区分端口 |
| S5560X-54C-EI | 7.1.070 R1119P11 | 52 | 同上，Hybrid VLAN 只读。全端口采样耗时可能超过 2 秒 |
| MSR36-40 | 7.1.064 R0809P34 | 3 | 路由器，物理口和 LLDP 只读 |
| WX2510H | 7.1.064 R5437P01 | 5 | 无线控制器，有线口、LLDP、VLAN、LACP 只读 |
| E550 24T16X | 7.2.5.r1 | 40 | 物理口、LLDP、VLAN、聚合状态只读。实测全局 LLDP 关闭且没有聚合组，非空邻接和聚合组仍待实机验证 |

H3C 下发命令通过模拟 SSH 会话验证，实机验证仅执行读取。命令参考 H3C 的 [VLAN](https://www.h3c.com/en/Support/Resource_Center/EN/Home/Switches/00-Public/Reference_Guides/Command_References/H3C_S6520X-HI%5BEI%5D%5BSI%5D_CR-R63xx-6W101/03/202011/1352453_294551_0.htm)、[LLDP](https://www.h3c.com/en/Support/Resource_Center/EN/Home/Switches/00-Public/Configure___Deploy/Configuration_Guides/H3C_S6520X-HI%5BEI%5D%5BSI%5D_CG-R63xx-6W101/03/202011/1352628_294551_0.htm) 和[链路聚合](https://www.h3c.com/en/Support/Resource_Center/EN/Home/Switches/00-Public/Configure___Deploy/Configuration_Guides/H3C_S6520X-HI%5BEI%5D%5BSI%5D_CG-R63xx-6W101/03/202011/1352619_294551_0.htm) 指南。首次下发前请按具体版本复核预览。

**Huawei S5720S-28P-SI-AC 接入**

1. 在「交换机 → 新增交换机」选择「Huawei S5720S-28P-SI-AC · VRP」。填写管理地址和端口。使用 Telnet 时选择已保存的「用户名和密码（SSH / Telnet）」凭据。可以和 SSH 设备选择同一条凭据，更新密码会影响所有绑定设备。Telnet 明文传输用户名和密码，仅在隔离管理网使用。SSH 私钥、控制器密钥和别名不能用于 Telnet。
2. 点击「测试连接」。驱动在用户视图用 `display version` 核对完整机型。通过后执行 `screen-length 0 temporary` 关闭本次会话的分页，再读取 `display interface` 和 `display lldp neighbor`。已在 VRP 5.170（V200R011C10SPC600）验证。
3. 保存并扫描。物理端口范围为 `GigabitEthernet0/0/1` 至 `GigabitEthernet0/0/28`。诊断读取收发字节、包数、丢弃、错误、CRC 和普通暂停帧。此驱动不提供 PFC、ECN 核对或无损参数下发。

**迈普 NSS5820-54XQFP(V1) 接入**

1. 在「交换机 → 新增交换机」选择「Maipu NSS5820-54XQFP(V1) · MyPower」。账号登录后应直接进入 `#` 提示符。可使用密码凭据，或通过已配置的免交互 SSH 别名执行 `./goroce inspect -driver maipu-nss5820-54xqfp -target maipu-leaf`。
2. 驱动读取 `show interface switchport brief` 和 `show interface switchport statistics`，自动翻页，诊断间隔至少 5 秒。未拆分端口依次为 `te0/1` 至 `te0/48`、`40ge0/49` 至 `40ge0/50`、`100ge0/51` 至 `100ge0/54`。规划可设置 `naming: maipu-nss5820-54xqfp`。
3. `show lldp` 显示关闭时标为 `disabled`。已开启时查询 `show lldp neighbors`。扫描不会修改 LLDP。实机验收时 LLDP 关闭，非空邻居表仅通过样例测试。
4. 使用 `show priority-flow-control` 核对 CoS 3，只有表头时保留未知。仅在 `show ecn` 明确返回 `ecn disenable` 时标记全部端口关闭，其他情况无法确认逐队列状态。无损参数仅保存本地目标，不下发设备。
5. 完整扫描将 `show interface switchport brief` 中的 PVID 与 `show running-config interface switchport` 中的模式、允许列表交叉核对。VLAN 列显示最近扫描值，打开配置弹窗后实时回读。MyPower 会省略默认端口，只有整表读取成功、该端口出现在摘要且 PVID 为 1 时，才将省略的端口显示为 Access VLAN 1。读取失败或 PVID 冲突时保留未知。

**迈普 LLDP 命令授权排查**

能登录 SSH、看到 `#` 或进入 `configure terminal`，只说明这些步骤已获准。如果 `lldp run` 返回 `You may not be authorized`，先退出配置模式，执行 `show lldp` 核对全局状态。若 `enable 15` 提示 `meaningless for role user`，说明当前账号使用[角色授权](https://cnttshop.vn/docs/configure-the-role)，切换级别不会改变角色权限。

请管理员核对账号对[全局和端口 LLDP 命令](https://cnttshop.vn/docs/configure-lldp-basic-functions-example)的授权。也可以由管理员单独开启全局 LLDP，GoRoCE 只用具备端口配置和回读权限的账号。在「交换机 → 编辑接入设备」选择对应的已有凭据，重新读取端口并预览。下发遇到授权拒绝时立即停止，先前命令可能已生效。

**Cisco Nexus 93180YC-FX3 接入**

1. 在控制器上核验并固定 SSH 主机公钥。打开「交换机 → 新增交换机」，选择 `Cisco Nexus 93180YC-FX3 · NX-OS`。选用登录后直接进入 `#` 提示符的只读账号，测试连接后保存并扫描。使用 SSH 别名时可先执行 `./goroce inspect -driver cisco-93180yc-fx3 -target nexus-leaf`。
2. 会话使用 `terminal length 0` 关闭分页。需允许 `show version | json`、[`show interface | json`](https://www.cisco.com/c/en/us/td/docs/dcn/nx-os/nexus9000/102x/command-reference/show/b_n9k_show_commands_1021/m_i_showcmds.pdf#page=107)、`show lldp neighbors detail | json`、`show interface priority-flow-control | json` 和 `show running-config ipqos`。最后一条仅查询 QoS 配置，控制器不保存原始命令输出。
3. 「实时性能」以 2 秒为周期读取物理以太网口和计数器，邻居来自最近一次扫描。无损页按 CoS 3 核对 [PFC 运行状态](https://www.cisco.com/c/en/us/td/docs/dcn/nx-os/nexus9000/103x/configuration/qos/cisco-nexus-9000-nx-os-quality-of-service-configuration-guide-103x/m-configuring-priority-flow-control.html)。ECN 仅识别出口队列策略中标准的 `c-out-8q-q3` 和 `c-out-q3` 类。端口显式绑定优先于系统策略。缺少绑定、厂商未返回的数据和无法识别的分类显示为未知。请在设备上核验实际入口分类。
4. 「等价命令」可切换设备回读、当前表单和核对命令，并筛选单个端口。表单示例使用同号的 UP 和 QoS 组，WRED 权重取 0。应用前请核实全局无损类、缓冲和端口策略的影响范围。有 `scan` 权限时可执行核对命令，配置命令仅供预览。

**NVIDIA Onyx 接入**

1. 在控制器服务账户的 `known_hosts` 或 `GOROCE_SSH_KNOWN_HOSTS` 文件中固定已核验的交换机主机公钥。选择「交换机 → 新增交换机 → NVIDIA MSN2010-CB2F · Onyx」。使用管理 IP、SSH 端口和凭据管理中的账号。密码凭据支持键盘交互式登录。使用 `inspect` 时，可通过 OpenSSH 别名免交互登录，或指定管理地址并使用 [SSH 密码登录](usage.md#只读-driver)。
2. 账号需要有权进入 `enable`，不支持单独的二次提权口令。驱动在当前会话关闭分页，执行 `show version`、`show interfaces ethernet status`、`show interfaces ethernet counters` 和 `show lldp remote`。无需获取运行配置。
3. 如果 LLDP 端口 ID 为 MAC 地址，驱动通过 `show lldp interfaces ethernet 1/17 remote` 等逐端口查询补充物理网卡名。仅在远端系统名和端口 ID 匹配，且端口描述为唯一接口名时采用，否则保留原端口 ID。接线发现支持按唯一主机名匹配设备编号。发现单台交换机和服务器的接线不会凭空生成 Spine 或平面。
4. 扫描和「无损参数」回读还需允许 `show dcb priority-flow-control`、`show qos` 和按端口范围执行的 [`show interfaces ethernet 1/1-1/22 congestion-control`](https://docs.nvidia.com/onyx-eth-v3-10-4504-um.pdf#page=495)。控制器根据各端口优先级 3 的实际 TC 映射读取 ECN，按全局 PFC、优先级列表和每个端口的运行状态判断 PFC。保留端口管理模式、运行状态及原始阈值。未读到的概率留空。
5. 「实时性能」默认每 2 秒读取接口状态和计数器，邻居来自最近一次扫描。累计暂停帧不等于某优先级的 PFC 帧，缺失的数据不填零。诊断和定时扫描不会修改交换机配置。
6. 「重新读取」会尝试在配置模式查询 `maximum-absolute ?` 的参数范围，不提交该配置行。无权限时仍可查看常规回读值。要修改端口，请先[核对目标和下发范围](usage.md#无损参数)，排空相关业务后再确认。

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

### 诊断页的长连接

同一控制器上，多人查看同一设备的「实时性能」时，共享一条连接和一个只读采集会话。每次请求仍需扫描权限。Linux、SONiC、NX-OS 和 Onyx 默认约每 2 秒采样一次。并发请求返回同一份数据和采样时间，重复样本不计入速率。实时读数不会覆盖资产快照。

- Linux 和 SONiC 使用固定的远端命令循环。两种 Linux 接入方式均通过 SSH 运行 Python 3 采集接口计数器，无需在节点新增常驻服务。Onyx 和 NX-OS 在同一终端内反复读取状态和计数器。
- 页面隐藏或关闭后，该页面停止请求。没有其他查看者时，控制器停止采样，最后一次请求 60 秒后关闭会话。连接每 30 秒尝试保活。
- 采集超时或断线后，控制器丢弃会话。后续请求按 1、2、4、8、16、30 秒退避重连，最长等待 30 秒后允许再次尝试。保存设备、删除设备或修改关联凭据时，控制器释放已有会话。
- 手动扫描、Join 回调扫描、凭据测试和配置下发独立建立连接，仍会产生登录记录。排查时可对比同一设备连续采样期间的 SSH 源端口和节点审计日志中的登录次数。

### Dashboard 核对顺序

1. 在[首页](http://127.0.0.1:8080/)核对接入总数、服务器数、交换机数和 LLDP 邻居数。设备列表默认每页 10 行，支持勾选后「批量扫描」。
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
| `AttributeError: module 'ssl' has no attribute 'TLSVersion'` | 更新控制器后重新签发脚本。Python 3.6.8 可使用支持 TLS 1.3 的 OpenSSL 完成注册。旧脚本可在有效期内改用支持 TLS 1.3 的新版 Python 执行 |
| `Join requires TLS 1.3` | 执行 `python3 -I -c 'import ssl; print(ssl.OPENSSL_VERSION)'` 查看该解释器的 SSL 库，换用支持 TLS 1.3 的解释器，并检查注册入口是否支持 TLS 1.3 |
| 节点连接超时或证书不匹配 | 核对注册入口、管理路由、时钟、控制器指纹及是否重启。保持证书验证开启 |
| 已登记但 SSH 回连失败 | 核对回程端口、采集用户、sshd 实际主机公钥、authorized_keys、Python 3 和主机公钥路径。旧版固定命令节点还需检查 goroce 路径 |
| 交换机保存后采集失败 | 用同一服务账号和环境运行 inspect，检查主机密钥、只读命令权限、SSH 别名或模拟隧道。修复后重扫原记录 |
| 设备名称或目标冲突 | 先查现有资产。已托管节点只允许修改名称。更换管理地址或主机密钥需核实设备身份，旧记录下线后重新加入 |

### 下线和重新加入

1. 确认业务已迁移并排空，记录已保存的配置和接线。未登记的节点在「签发节点脚本」中撤销待加入项。
2. 在节点用采集账号核对控制器公钥指纹，备份 `~/.ssh/authorized_keys`，仅移除与该控制器公钥匹配的 `GoRoCE-controller` 或旧版 `GoRoCE-managed` 授权。若使用共享账号密码或其他密钥，按实际授权范围撤销访问。保留独立运维通道。
3. 在「服务器 → 更多 → 删除」核对设备名并确认。删除清单、快照、本机网络与无损目标、凭据关联和主机绑定。保留审计记录和共享凭据。删除不会清理节点授权或回滚已执行的网卡配置。
4. 复扫对端并重新计算拓扑。重新加入时核验节点身份，使用新的脚本或选择已有凭据。交换机同样需在设备侧回收相应访问权限。
