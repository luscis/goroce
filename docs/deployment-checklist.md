# GoRoCE 实施清单

## 首次接入

完整的 [节点上线与交换机注册操作手册](device-onboarding.md) 包含控制器启动、双向管理网、驱动准备、Dashboard 和 CLI 两套操作、扫描验收与下线。

| 操作 | Dashboard | CLI 与执行位置 |
|---|---|---|
| 1. 签发 | 服务器 → 签发节点脚本 → 填管理地址和名称 → 下载脚本 | 在控制器执行 `./goroce invite -name node-001 -target 10.20.0.21` |
| 2. 加入 | 待加入 → 刷新 → 查看节点 | 在节点采集账户执行 `sh ./node-001.sh`。核对下载校验、lldpd 状态及 RoCE 邻居，确认控制器 SSH 采集成功 |
| 3. 交换机注册 | 交换机 → 新增交换机 → 填名称、Driver、接入目标 → 保存并扫描 | 在控制器执行 `./goroce enroll -file switches.json -scan -parallel 2` |
| 4. 验收 | 设备详情 → 网络接口中的接线发现 → 拓扑 → 重新计算 | 在控制器读取 `/api/v1/devices` 和 `/api/v1/topology` |

## 167 仿真环境复现

本次在本机 127.0.0.1:8080 独立接入 167 上的 32 台模拟服务器和 16 台 FakeNOS 交换机。旧模拟器仅提供 SSH 快照，使用显式兼容开关批量录入。已录入设备升级后可直接重扫。**先录入，再扫描，最后计算平面与轨道。** 不导入规划 YAML，也不读取 8082 的资产或拓扑。

## 1. 准备管理访问

- [x] 核对设备名称、管理端口和 SSH 主机密钥。设备名称须能与 LLDP 的对端系统名称对应。首次测试优先选择一台服务器、一台直连 Leaf 和一台相邻 Spine。
- [x] 保留原控制面和数据库备份。本机演示目录为 `~/Library/Application Support/GoRoCE/pilot`。本次使用录入前包含两台设备的备份创建独立 direct.db。旧库未覆盖。
- [x] 167 的 Docker 管理端口只监听回环地址。本机 SSH 隧道直达容器端口。27001–27016 为交换机 SSH，27017–27048 为服务器 SSH，28001–28048 是可选的仿真采样及演练接口。

新环境按 [Docker 环境说明](../tests/lab/README.md) 准备设备。以下命令在仓库根目录执行。模拟器的管理端口顺序由 tests/lab/setup.py 定义。生成脚本只根据管理地址分配表生成目标，名称中的 a、b 和角色前缀不参与拓扑识别。

```sh
set -eu
umask 077
go build -o ./goroce ./cmd/goroce
lab="$HOME/Library/Application Support/GoRoCE/pilot/direct"
mkdir -p "$lab"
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

本次隧道需要监听 96 个端口，并承载 SSH 会话及探针请求。macOS 的 launchctl 默认软限制可能只有 256。若日志出现 `Too many open files`，为隧道进程单独设置上述限制，保留系统全局配置。

## 2. 启动实网发现模式

- [x] 新环境用空库启动。现有本机 pilot 已由 tests/fakenos/smoke.py 启动，保留原有本机 FakeNOS，勿再启动第二个 8080 进程。
- [x] 初次接入不启用实验写入，不指定 inventory。每次打开拓扑时，控制面从本地扫描快照重新计算。

```sh
export GOROCE_SSH_CONFIG="$lab/ssh_config"
export GOROCE_FAKENOS_USER=pilot
export GOROCE_FAKENOS_KNOWN_HOSTS="$lab/known"
export GOROCE_FAKENOS_PASSWORD="$(cat "$lab/auth")"
export GOROCE_FAKENOS_LAB=1
./goroce serve -discover -port 8080 -db direct.db -allow-legacy-ssh
```

### 2.1 验证设备管理令牌

- [x] 本机 8080 设备管理令牌保存在 `~/Library/Application Support/GoRoCE/8080.token`。打开 [登录页](http://127.0.0.1:8080/login)，输入令牌，检查「服务器」「交换机」「拓扑」「实时性能」导航。退出后确认再次访问需要登录。可用下方命令复制，使用后清空剪贴板。
- [x] enroll 默认读取本机相同端口的令牌文件。自定义路径需为 serve 和 enroll 同时指定 `-token-file`。167 的 systemd 服务单独使用 `/opt/goroce-lab/device.token`，无需复制到本机。
- [x] 新增、编辑、删除和扫描均使用标准 Bearer 头。旧的 X-GoRoCE 请求头不能授权设备操作。令牌错误返回 401。GET 只读接口也要求认证，设备 SSH 认证独立。

```sh
token_file="$HOME/Library/Application Support/GoRoCE/8080.token"
pbcopy < "$token_file"
# 粘贴完成后执行
# pbcopy < /dev/null
```

**恢复访问**　文件仍在时按上方步骤取回。仅在管理员令牌丢失或泄露时，用服务账号从项目目录运行以下命令，重启将结束所有会话。

```sh
./goroce token reset -port 8080
launchctl kickstart -k gui/$(id -u)/local.goroce.pilot
pbcopy < "$HOME/Library/Application Support/GoRoCE/8080.token"
```

8081 规划实例对应 `8081.token` 和 `local.goroce.rails`，1080 对应 `1080.token` 和 `local.goroce.1080`。其他部署按服务实际路径重置并重启对应服务。授权令牌由管理员在「Token 与权限」撤销和补发。

## 3. 逐台录入仿真服务器

- 新 Linux 节点通过[节点脚本主动加入](device-onboarding.md#2-linux-节点上线)。以下流程只用于使用预置 SSH 别名的旧模拟器。临时控制面启动时显式指定 `-allow-legacy-ssh`，首批直录完成后移除开关并重启。日常扫描原有设备无需打开。
- [x] 仿真节点 node-001 的 Driver 为 linux-inventory，目标 sim-node-001 由 ssh_config 映射至 127.0.0.1 的 27017 端口。用下方 CLI 或 API 登记后打开[服务器](http://127.0.0.1:8080/servers)。
- [x] 从「更多 → 接口」核对 enp65s0f0、enp129s0f0、PCI、RDMA 端口、Bond 及成员状态。查看 LLDP 邻居，记录交换机名称和远端接口。此时不手填 Plane 或 Rail。
- [x] 接入其余服务器。只有服务器快照时，交换机互联尚未确认，拓扑显示待确认。

也可从另一个终端逐台调用 API。以下命令适用于首次创建。记录返回的本机 ID，不能按设备编号推算 ID。

```sh
api=http://127.0.0.1:8080/api/v1/devices
token_file="$HOME/Library/Application Support/GoRoCE/8080.token"
device_request() {
  printf 'Authorization: Bearer %s\n' "$(cat "$token_file")" | curl -fsS -H @- "$@"
}
device_request -X POST "$api/auth"
add_and_scan() {
  id=$(device_request -H 'Content-Type: application/json' \
    -d "$1" "$api" | python3 -c 'import sys,json;print(json.load(sys.stdin)["ID"])') || return 1
  device_request -X POST "$api/$id/scan"
}
add_and_scan '{"Name":"node-001","Driver":"linux-inventory","Target":"sim-node-001"}'
```

本次实际使用 CLI 逐条调用相同的本机 API，默认并发 6 个扫描。共享实验机复扫建议使用 2 个并发。先执行服务器批次，检查快照后再继续下一步。

```sh
lab="$HOME/Library/Application Support/GoRoCE/pilot/direct"
./goroce enroll -parallel 2 -port 8080 -file "$lab/servers.json" -scan
device_request http://127.0.0.1:8080/api/v1/topology
```

## 4. 逐台录入交换机

- [x] 打开[交换机](http://127.0.0.1:8080/switches)，点「新增交换机」。名称填 leaf-a0，Driver 选 fakenos，目标填 127.0.0.1:27001。保存并扫描，核对 Eth1/1 的邻居是 node-001 的 enp65s0f0。
- [x] 同样录入 spine-a0，目标为 127.0.0.1:27005。核对 Leaf Eth1/33 与 Spine Eth1/1 的双向 LLDP。按实际邻居逐步补齐其余交换机。只有一端的交换机互联信息时不合并平面。
- [x] 完成第二批录入。单条 API 和整批 CLI 任选，CLI 自动跳过已存在且目标一致的记录。冲突时先人工核对，失败重扫保留上次成功快照。

```sh
add_and_scan '{"Name":"leaf-a0","Driver":"fakenos","Target":"127.0.0.1:27001"}'
add_and_scan '{"Name":"spine-a0","Driver":"fakenos","Target":"127.0.0.1:27005"}'
# 整批接入
./goroce enroll -parallel 2 -port 8080 -file "$lab/switches.json" -scan
```

## 5. 计算平面、轨道和 Bond

如需主动创建、编辑或解除节点聚合，参见[节点 Bond 配置](bonds.md)。

打开[拓扑](http://127.0.0.1:8080/topology)，按「服务器扫描 → 交换机扫描 → LLDP 接线 → 推导结果」核对。重新计算使用最新快照。调整布线后先重扫相关设备。

1. **交换网络**。仅将双方端口互相确认的交换机 LLDP 邻接用于计算连通分量。各分量按设备名排序临时标为 A、B 等。服务器双归属不会将两个分量合并。
2. **角色**。当前针对两层 Leaf–Spine 和 Eth1/n 端口。直连已识别 HCA 的交换机判为 Leaf，同一分量其他交换机暂按 Spine 处理。LLDP 不完整、跨平面互联、MLAG peer-link 或 Core 可能改变推导，结果需现场确认。
3. **HCA 与轨道**。优先使用卡序列号，其次使用去掉功能号的 PCI BDF。按平面内物理卡标识排序，轨道候选编号为平面序号加卡序号乘以平面数，均从 0 起。双卡双平面示例为 R0/A 和 R1/B。编号是快照推导值，实际 GPU 亲和性、跨主机卡序和布线需复核。
4. **Bond**。Linux 读取物理口 master、bonding/mode、active_slave 及 bonding_slave 状态。同一物理卡双口保留两条接线、一个 HCA 和一条 Rail。802.3ad 显示 LACP 成员，active-backup 区分活动与备用。路径候选排除非活动成员。静默备用口可用唯一交换机侧邻居补证，否则保留待确认。不能仅凭 Bond 名判定两个物理口属于同一张卡。
5. **边界**。发现模式不自动创建 Bond，也不下发交换机聚合配置。LACP 需另核对交换机聚合组和多机箱聚合域。单卡双口仍共享同一物理卡故障域。

## 6. 验收与恢复

- [x] 服务器批次 32 台，未提前生成 Plane/Rail。交换机批次 16 台，最终发现 2 个平面、2 条轨道、64 张 HCA、64 条接入和 64 条上联。
- [x] 本机额外保留 ubu24-2 和 lab-nxos。资产合计 50 台，其中 48 台构成仿真拓扑。另两台缺少对应接线，列为待确认。
- [x] 单卡双口 LACP 和主备已用合成快照测试，覆盖备用口静默及邻居缺失。167 当前 32 台为双独立卡，尚未做实体 Bond 切换和吞吐验收。

```sh
python3 - <<'PY'
import json, urllib.request
from pathlib import Path
token=(Path.home()/'Library/Application Support/GoRoCE/8080.token').read_text().strip()
def get(path):
    req=urllib.request.Request('http://127.0.0.1:8080/api/v1/'+path, headers={'Authorization':'Bearer '+token})
    with urllib.request.urlopen(req,timeout=10) as r:
        return json.load(r)
d=get('devices')
t=get('topology')
assert t['source']=='discovered'
p=t['fabric']
c=[x for h in p['Hosts'] for x in h['Connections']]
assert (len(p['Hosts']),len(p['Switches']),len(c),len(p['Uplinks']))==(32,16,64,64)
assert {s['Plane'] for s in p['Switches']}=={'A','B'}
assert {x['Rail'] for x in c}=={'0','1'}
print('本机资产',len(d),'接入',len(c),'上联',len(p['Uplinks']))
PY
```

仿真监控在发现完成后启用。本机 pilot 使用 direct/monitor 标记，重启后附加 `-lab-dir direct`，该目录需有 endpoints.json、auth 及分别保管的 operator、reviewer 令牌。交换机通过 SSH 长连接采集，服务器通过独立模拟探针采集。监控端点在服务启动时建立，改变设备范围后重新核对并重启监控。断开隧道后先恢复管理访问，再通过 CLI 重新扫描。恢复原演示时停用 direct 启动配置并切回原数据库，保留 direct.db 以供追溯。
