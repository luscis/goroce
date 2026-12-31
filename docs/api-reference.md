# GoRoCE API 接口速查

先按[客户端指南](api-clients.md)配置地址和认证。表中 HTTP 路径省略 `/api/v1`，命令省略 `./goroce api`，Python 方法省略 `client.`。每行代表一个独立的 HTTP 方法和路径组合。

- `ID` 和 `NAME` 是路径参数。`FILE` 为 JSON 文件，使用 `-file -` 可从标准输入读取。`OUT` 为新建的私有文件，使用 `-out -` 可写入标准输出。
- 查询参数通过 CLI 的 `-q key=value` 或 Python 的 `query={"key": value}` 指定。表中 Python 的 `body` 是字典或列表。参数列列出常用字段，具体格式见[示例](api-clients.md)。
- “已认证”表示有效的 Bearer Token 或会话。多个权限以加号连接时需同时具备。管理员具有控制台管理权限。节点注册与实验室控制使用各自的专用令牌。
- 修改前先读取对应资源的版本。设备、端口目标、网络配置和无损策略各自维护版本，不能混用。

## 会话、令牌与审计

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `POST /session` | `login` | `login()` | Bearer | 换取 Session，响应只在登录时返回会话密钥 |
| `GET /session` | `get-session` | `get_session()` | Session | 查询当前身份、权限和到期时间 |
| `DELETE /session` | `logout` | `logout()` | Session | 退出并使会话失效 |
| `GET /tokens` | `list-tokens` | `list_tokens()` | admin | 列出令牌元数据，不返回明文。首行为默认管理员令牌（Default=true，ID=0），权限固定，不可撤销 |
| `POST /tokens` | `issue-token -file FILE` | `issue_token(body)` | admin | Name、Days（1–365）、Permissions，可选 DeviceScope。明文 Token 仅签发时返回 |
| `PATCH /tokens/{id}` | `edit-token ID -file FILE` | `edit_token(id, body)` | admin | 提交完整 Permissions，可同时替换 DeviceScope。省略 DeviceScope 保留原范围 |
| `POST /tokens/{id}/rotate` | `rotate-token ID` | `rotate_token(id)` | admin | 仅轮转有效令牌，沿用原有效期长度和权限，旧令牌与对应会话立即失效。新令牌只返回一次 |
| `POST /tokens/default/rotate` | `rotate-default-token -session -file -` | `rotate_default_token(body)` | admin 会话 | Token 为当前管理员令牌。写入控制器文件，新值仅返回一次，原会话全部失效 |
| `DELETE /tokens/{id}` | `revoke-token ID` | `revoke_token(id)` | admin | 按 ID 撤销令牌 |
| `GET /operations` | `list-operations` | `list_operations()` | audit | 查询 limit（1–25）、before、since、q、group、result（ok 或 failed）。单独传 `console=审计记录数字ID` 按顺序读取会话命令，每页最多 200 条。将非零的 `After` 作为 `after` 继续查询 |

### 按设备授权

仅管理员可以设置权限标签和令牌范围。例如，先用 `PUT /devices/permission-labels` 提交 `{"Devices":[7,9],"PermissionLabels":["一组","核心网"]}`，再用 `POST /tokens` 提交以下请求。

```json
{
  "Name": "一组巡检",
  "Days": 30,
  "Permissions": ["scan"],
  "DeviceScope": {"IDs": [12], "PermissionLabels": ["一组"]}
}
```

- 交换机、路由器和服务器（含 SSH 和 Join 节点）共用权限标签。上例授权所有带「一组」标签的已接入设备以及设备 12。
- `IDs` 可混选不同类型的已接入设备。`PermissionLabels` 按标签名精确匹配，区分大小写。可单独指定其中一项，同时指定时取并集。
- 新建或替换范围时请省略 `Kind`，传入类型会返回 400。旧令牌保留原范围，返回的 `Kind` 表示旧版限制。仅编辑操作权限时省略 `DeviceScope` 即可保留原范围。
- 权限标签去除首尾空白后须为 1–48 个字符，不能含逗号、控制字符或重复值。设备的 `PermissionLabels` 可从 `GET /devices` 或 `GET /navigation` 读取。环境归属和 LLDP 自动分组不参与授权。
- 新建时省略 `DeviceScope` 表示全部设备。编辑时显式发送 `"DeviceScope":{"All":true}` 可恢复全部设备。空对象和空选择会被拒绝。仅指定无人使用的标签时可见设备为零。令牌列表、轮转结果和会话返回受限范围。
- 受限令牌只能在指定设备上使用所授操作权限。越界请求返回 403。`devices` 只允许修改设备编号和删除记录，修改编号时提交 Name、原 Driver 和原 Target。不能授予 `credentials`、`credential_export` 或 `audit`。全局监控、事件、仿真、节点注册管理、环境和权限标签修改均不可用。任务仅可查看自己提交且设备仍在范围内的记录。

## 任务中心

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /tasks` | `list-tasks` | `list_tasks()` | 已认证 | 按 ID 倒序返回 Items。每页最多 25 条，使用响应 Before 作为下一页的 before 参数 |
| `GET /tasks/{id}` | `get-task ID` | `get_task(id)` | 已认证 | 返回状态、提交人、对象、时间、错误和核验结果。普通令牌只可查看自身提交的任务，audit 和管理员可查看全部 |

真机端口 VLAN、LACP、LLDP、交换机与服务器无损配置、节点无损服务安装、Bond 下发和回滚在确认后返回 HTTP 202、任务 `ID` 和 `Location`。保存目标、预览、只读操作及仿真审批仍使用原有接口。可关闭窗口，后台按提交顺序处理。执行前再次检查权限和版本。

轮询单个任务，`State` 依次为 `queued`、`running` 和 `checking`，`Finished` 非零表示结束。仅 `succeeded` 表示回读对账通过，结果在 `Result`。下发失败为 `failed`，下发后对账失败为 `check_failed`。服务重启时未完成的任务标为 `interrupted`。失败时查看 `Error`，先回读核对部分生效的配置，再决定是否重新预览，切勿自动重发确认请求。

## 凭据与主机信任

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /credentials` | `list-credentials` | `list_credentials()` | credentials | 列出凭据及引用情况 |
| `POST /credentials` | `create-credential -file FILE` | `create_credential(body)` | credentials | Name、User、Kind、Secret。SSH 和 Telnet 共用 Kind=password。生成密钥用 Kind=key 和 Generate=true，省略 Secret |
| `PUT /credentials/{id}` | `update-credential ID -file FILE` | `update_credential(id, body)` | credentials | 按 ID 更新凭据，字段同创建 |
| `DELETE /credentials/{id}` | `delete-credential ID` | `delete_credential(id)` | credentials | 删除未使用的凭据 |
| `GET /credentials/{id}/public-key` | `get-public-key ID` | `get_public_key(id)` | credentials | 读取 PublicKey 和 Fingerprint |
| `GET /credentials/export` | `list-export-credentials` | `list_export_credentials()` | credential_export | 返回可下载凭据的 ID、名称、用户名和类型 |
| `POST /credentials/export` | `export-credentials -session -file - -out backup.zip` | `export_credentials(body)` | credential_export 会话 | 每次提交选中的 IDs、原登录令牌 Token 和独立文件口令 Passphrase（至少 6 个字符）。返回包含 credentials.csv 的 AES-256 加密 ZIP。 |
| `POST /credentials/trust-host` | `trust-host -file FILE` | `trust_host(body)` | admin | 只提交 Target、Fingerprint、Challenge，先独立核验指纹 |

## 拓扑、环境与设备

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /topology` | `get-topology` | `get_topology()` | 已认证 | 获取当前规划或发现的拓扑 |
| `GET /topology/hpn` | `get-hpn-routes` | `get_hpn_routes(query=...)` | 已认证 | 用 from、to 指定源和目标服务器，按轨道和平面模拟双 ToR 主机路由。可用 device、plane 或 host 配合 card、port、neighbor 模拟故障 |
| `GET /navigation` | `get-navigation` | `get_navigation()` | 已认证 | 获取导航、环境和设备信息 |
| `GET /topology/labels` | `list-environments` | `list_environments()` | 已认证 | 列出现有环境 |
| `POST /topology/labels` | `create-environment -file FILE` | `create_environment(body)` | devices | 用 Label 创建环境 |
| `PUT /topology/labels` | `update-environment -file FILE` | `update_environment(body)` | devices | Label 配合 ID 或 Devices，二者择一 |
| `PUT /devices/permission-labels` | `set-permission-labels -file FILE` | `set_permission_labels(body)` | admin | 用 PermissionLabels 数组批量替换 Devices 中设备（可混选交换机、路由器和服务器）的权限标签，空数组清除，整批生效 |
| `GET /devices` | `list-devices` | `list_devices()` | 已认证 | 获取设备、快照和设备 Revision |
| `POST /devices/auth` | `verify-access` | `verify_access()` | 已认证 | 验证当前凭据，成功返回 204 |
| `POST /devices/test` | `test-device -file FILE` | `test_device(body)` | scan + devices | 测试连接，使用凭据另需 credentials。交换机返回 Interfaces 及可用的 Hostname、ProductModel、ProductVersion，DriverMatch 为 matched、mismatch、unknown 或 generic。型号校验失败保留 HTTP 502，返回 Error 和 ExpectedModel |
| `POST /devices` | `create-device -file FILE` | `create_device(body)` | devices | Name、Driver、Target、AccessMethod，按接入方式提供凭据或规划。交换机的 AccessMethod 可选 `ssh`（默认端口 22）或 `telnet`（默认端口 23，须传密码凭据 CredentialID）。Target 可带端口。省略协议时华为 S5720S 沿用 Telnet，其他交换机沿用 SSH。测试连接使用相同参数 |
| `PUT /devices/{id}` | `update-device ID -file FILE` | `update_device(id, body)` | devices | 提交完整设备参数。同一交换机驱动省略 AccessMethod 时保留原协议。使用或更换凭据需 credentials |
| `DELETE /devices/{id}` | `delete-device ID` | `delete_device(id)` | devices | 按设备 ID 删除资产 |
| `POST /devices/{id}/scan` | `scan-device ID` | `scan_device(id)` | scan | 扫描单台设备并更新快照 |
| `GET /devices/{id}/diagnostics` | `get-diagnostics ID` | `get_diagnostics(id)` | scan | 查询设备诊断 |
| `PUT /devices/{id}/plan` | `update-plan ID -file FILE` | `update_plan(id, body)` | devices | 提交设备 Revision 和 Plan |

## 端口、无损策略与网络

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /devices/{id}/ports` | `get-ports ID` | `get_ports(id)` | 已认证 | 读取交换机端口目标和版本 |
| `PUT /devices/{id}/ports` | `update-ports ID -file FILE` | `update_ports(id, body)` | network | Revision、Ports，加 Settings 或 Clear=true。Settings.PVID 仅用于支持该字段的 Trunk，省略保留原值，1 恢复默认 |
| `POST /devices/{id}/ports/lacp/read` | `read-port-lacp ID -file FILE` | `read_port_lacp(id, body)` | scan | 回读 LACP 模式和聚合组，提交 DeviceRevision 和可选的 Ports |
| `POST /devices/{id}/ports/lacp/apply` | `apply-port-lacp ID -file FILE` | `apply_port_lacp(id, body)` | scan + network + apply | 加入、切换或移出动态聚合组。预览提交 DeviceRevision、Revision 和 Ports，确认另加 Confirm=true 和 Digest |
| `POST /devices/{id}/ports/lldp/read` | `read-port-lldp ID -file FILE` | `read_port_lldp(id, body)` | scan | 回读 LLDP，提交 DeviceRevision 和可选的 Ports |
| `POST /devices/{id}/ports/lldp/apply` | `apply-port-lldp ID -file FILE` | `apply_port_lldp(id, body)` | scan + network + apply | 预览 LLDP，提交 DeviceRevision、端口目标 Revision 和 Ports。目标为 on 且 Global=false 时预览包含全局开启命令，可能影响其他端口。确认时另加 Confirm=true 和 Digest |
| `POST /devices/{id}/ports/vlan/read` | `read-port-vlan ID -file FILE` | `read_port_vlan(id, body)` | scan | 回读 VLAN，提交 DeviceRevision 和可选的 Ports |
| `POST /devices/{id}/ports/vlan/apply` | `apply-port-vlan ID -file FILE` | `apply_port_vlan(id, body)` | scan + network + apply | 预览 VLAN，提交 DeviceRevision、端口目标 Revision 和 Ports。确认时另加 Confirm=true 和 Digest |
| `GET /devices/{id}/qos` | `read-device-qos ID` | `read_device_qos(id)` | scan | 查询 refresh=1 强制回读，默认允许使用缓存。服务器 RoCE 按 PF 返回 Trust、ECNPriority、CMAToS、CNPDSCP 和 DSCPToPriority，缺失表示未知 |
| `POST /devices/{id}/qos/check` | `check-device-qos ID -file FILE` | `check_device_qos(id, body)` | scan | 设备 Revision，可选 Port，执行核对命令 |
| `POST /devices/{id}/lossless-service` | `install-lossless-service ID -file FILE` | `install_lossless_service(id, body)` | devices + scan + qos + apply | 提交 DeviceRevision 预览程序、架构和可用策略。确认时加 Confirm=true 和 Digest。QoS 为空或确认时指定 InstallOnly=true 时安装服务并写入空配置，无需 RDMA 物理口。否则同时应用已保存的目标并回读 |
| `POST /devices/{id}/qos/apply` | `apply-device-qos ID -file FILE` | `apply_device_qos(id, body)` | scan + qos + apply | DeviceRevision 和目标 Revision 用于预览。确认时再加 Confirm=true 和 Digest |
| `GET /qos` | `get-qos` | `get_qos()` | 已认证 | 查询 id、name，可选 port。规划设备用 plan、name |
| `PUT /qos` | `update-qos -file FILE` | `update_qos(body)` | qos | 查询同读取，提交目标 Revision、QoS、固定的 RDMAPriority=3 及端口范围。PFC 单独配置 |
| `POST /qos/apply` | `apply-qos -file FILE` | `apply_qos(body)` | qos + apply | 查询 id、name。提交策略 Revision 和 Confirm=true，下发到服务器 RoCE 物理口（PF），含 Bond 成员，跳过 VF，无需 VLAN。启用无损时自动设置信任和 DSCP 映射 26 → 3、48 → 6，NP/RP 对应优先级 3 |
| `GET /network` | `get-network` | `get_network()` | 已认证 | 查询 id、name，规划设备用 plan、name |
| `PUT /network` | `update-network -file FILE` | `update_network(body)` | network | 查询同读取，提交 Revision、Bonds 和 Links |
| `POST /network/bond` | `apply-bond -file FILE` | `apply_bond(body)` | network + apply | 查询 id、name。提交 Action（apply 或 rollback）、Bond、Revision、Confirm=true |

### 与 Dashboard 一致的 LACP 操作

1. 用设备 ID 读取端口目标和 `Revision`。GET 和 PUT 均可省略 `name` 查询参数，提供时须匹配设备名。设备清单的 `Revision` 对应下文的 `DeviceRevision`。
2. 调用 `read-port-lacp` 回读成员状态。支持下发的交换机返回的 `MemberVLANs` 为成员的实时二层配置，Onyx 的 `Global` 表示全局协议开关。
3. 用 `update-ports` 保存目标，传入 `Revision`、`Ports` 和 `Settings`。华为使用 `{"LACP":"lacp","Group":13}`，H3C 和 Onyx 可用 `active` 或 `passive`。移出使用 `{"LACP":"off","Group":0}`。
4. 用返回的新目标版本预览。以下示例只生成命令，实际版本号取自上面的响应。

```json
{
  "DeviceRevision": 5,
  "Revision": 4,
  "Ports": ["GigabitEthernet0/0/5", "GigabitEthernet0/0/6"],
  "MigrateVLAN": true
}
```

5. 核对 `Commands` 和 `GroupVLAN` 后向同一 apply 接口提交相同参数，另加 `Confirm=true` 和返回的 `Digest`。确认时会重新读取设备并校验预览。修改选项、成员或配置后应重新预览。成员 VLAN 不一致或已有聚合口 VLAN 冲突时返回 HTTP 409，未生成下发命令。

`MigrateVLAN` 适用于华为、H3C、Onyx、NX-OS 和迈普的同组、同 VLAN、未聚合 DOWN 口。以实时配置为准，成功对账后清除所选物理口的独立 VLAN 目标，若有清除，Result.Revision 返回新目标版本。Onyx 需要开启全局 LACP 时可同时使用 `EnableLACP=true`，会影响整台设备。两个开关均默认关闭，只能传入 LACP apply 接口，不能写入目标。清除已保存的 LACP 目标使用 PUT 的 `Clear=true`、`Feature="lacp"`，不会修改设备。

## 性能与事件

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /performance` | `get-performance` | `get_performance()` | 已认证 | 查询 environment，返回最新设备指标 |
| `GET /performance/congestion` | `get-congestion` | `get_congestion()` | 已认证 | 查询 environment，返回拥塞统计 |
| `GET /performance/traffic` | `get-traffic` | `get_traffic()` | 已认证 | 查询 environment、since，读取流量趋势 |
| `GET /performance/trend` | `get-trend` | `get_trend()` | 已认证 | 查询 device（设备名）、port，可选 environment |
| `GET /performance/stream` | `stream-performance` | `stream_performance()` | 已认证 | 查询 environment，返回 SSE 事件流 |
| `GET /events` | `list-events` | `list_events()` | 已认证 | 查询 environment、type（congestion、pfc 或 qos） |
| `GET /events/{id}` | `get-event ID` | `get_event(id)` | 已认证 | 按事件 ID 查看详情，可选查询 environment |

实时端口和拥塞事件中的 `CongestionLevel` 表示同一事件内达到的最高等级。连续新增 ECN 标记 1、2、3 个及以上有效周期分别为 1、2、3。升级沿用同一 `EventID`。恢复后实时端口不再返回该字段，归档保留峰值，旧事件可能没有等级。`Snapshot.OtherMarkedExits` 列出触发周期同机其他新增标记出口。`Snapshot.Options[].TriggerRise` 记录候选入口 RX 和出口 TX 相对之前可用周期加权均速的同步增量，单位 Gbps。

## 邮件通知

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /mail` | `get-mail` | `get_mail()` | admin | 读取邮件配置和版本 |
| `PUT /mail` | `update-mail -file FILE` | `update_mail(body)` | admin | 提交 Revision 和邮件配置，可用 Password 或 ClearPassword 更新密码 |
| `POST /mail/test` | `test-mail -file FILE` | `test_mail(body)` | admin | 提交已保存的 Address 和配置 Revision，发送测试邮件 |

## 脚本签发与节点注册

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /join-scripts` | `list-join-scripts` | `list_join_scripts()` | devices + credentials | 查询待执行脚本、注册地址和支持的架构 |
| `POST /join-scripts` | `issue-join-scripts -file FILE -out OUT` | `issue_join_scripts(body)` | devices + credentials | 提交节点对象数组，单台下载 Python 脚本，多台下载 ZIP |
| `DELETE /join-scripts/{name}` | `revoke-join-script NAME` | `revoke_join_script(name)` | devices + credentials | 按节点名称撤销未使用的脚本 |
| `POST /join/check` | `check-join -file FILE` | `check_join(body)` | 邀请令牌 | 通过 HTTPS 提交注册预检信息 |
| `GET /join/binary` | `download-node -out OUT` | `download_node()` | 邀请令牌 | 通过预检后下载对应架构的节点程序 |
| `POST /join` | `register-node -file FILE` | `register_node(body)` | 邀请令牌 | 提交主机信息和程序 SHA256，完成注册 |
| `POST /join/scan` | `request-node-scan` | `request_node_scan()` | 扫描令牌 | 已注册节点请求控制器回连扫描 |

## 实验室

| HTTP | CLI | Python | 身份或权限 | 参数与行为 |
|---|---|---|---|---|
| `GET /changes` | `list-changes` | `list_changes()` | 已认证 | 实验室变更记录 |
| `GET /audit` | `list-lab-audit` | `list_lab_audit()` | 已认证 | 实验室审计记录，与操作审计分开 |
| `POST /lab/preview` | `preview-lab -file FILE` | `preview_lab(body)` | qos | 实验室无损配置预览，Action=plan |
| `POST /lab/ports/preview` | `preview-lab-ports -file FILE` | `preview_lab_ports(body)` | network | 实验室端口预览，Action=plan |
| `POST /lab/bond/preview` | `preview-lab-bond -file FILE` | `preview_lab_bond(body)` | network | 实验室 Bond 预览，Action=plan |
| `POST /lab` | `control-lab -file FILE` | `control_lab(body)` | 角色令牌 | 实验室使用 operator 或 reviewer 执行相应的操作或审批 |
