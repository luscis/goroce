# GoRoCE CLI 与 Python SDK

[查看完整接口速查表](api-reference.md)，按设备、凭据、网络、监控等功能查找命令、方法、权限和参数。

`goroce api list` 列出当前版本的全部操作、HTTP 方法、相对路径及数据格式。控制器地址只填协议、主机和端口，客户端会加上 `/api/v1`。命令名中的连字符换成下划线就是 Python 方法名。路径中的设备 ID 或名称排在请求体之前。

## 连接控制器

从源码运行时先执行 `make build`。在仓库根目录或解压后的 Linux 发布目录运行以下命令，将地址和令牌路径换成自己的值。

```sh
export GOROCE_URL=https://controller.example:8082
export GOROCE_TOKEN_FILE="$HOME/.config/goroce/operator.token"
./goroce api list
./goroce api list-devices
./goroce api list-operations -q limit=10
./goroce help api
python3 -m pip install ./sdk/python
```

建议在虚拟环境安装。离线使用可以设置 `export PYTHONPATH="$PWD/sdk/python"`，运行时仅依赖 Python 3.9 及以上版本的标准库。

```python
from goroce import Client

client = Client()
print(client.list_devices())
print(client.list_operations(query={"limit": 10}))
```

- 默认连接 `http://127.0.0.1:8080`。远端使用 HTTPS。私有 CA 可通过 CLI 的 `-ca ca.pem` 或 SDK 的 `Client(ca_file="ca.pem")` 指定。两端都不跟随重定向。
- 令牌文件权限设为 `0600`。也可使用 `GOROCE_TOKEN`，文件优先。仅本地 CLI 在未指定凭据时可尝试读取该端口的控制器令牌文件。显式的 Token、会话或角色须有对应操作权限。
- `login` 使用 Bearer Token，响应含敏感字段 `Session`。把该字段单独保存为私有文件后，可运行 `./goroce api get-session -session -token-file session.key`。Python 使用 `session = Client(session=client.login()["Session"])`，完成后调用 `session.logout()`。
- 普通 CLI 请求默认限时 60 秒，可用 `-timeout 2m` 调整。Python 的 `Client(timeout=120)` 设置套接字超时。两端都不会自动重试写操作。

## 常用操作

| 用途 | CLI，省略 `./goroce api` | Python，省略 `client.` |
|---|---|---|
| 设备列表 | `list-devices` | `list_devices()` |
| 查看拓扑 | `get-topology` | `get_topology()` |
| 管理员查看 Token | `list-tokens` | `list_tokens()` |
| 轮转有效授权 Token | `rotate-token ID` | `rotate_token(id)` |
| 轮转默认管理员 Token | `rotate-default-token -session -file -` | `rotate_default_token(body)` |
| 查看凭据 | `list-credentials` | `list_credentials()` |
| 加密导出 CSV | `export-credentials -session -file - -out backup.zip` | `export_credentials(body)` |
| 手动扫描 | `scan-device 51` | `scan_device(51)` |
| 交换机端口 | `get-ports 51` | `get_ports(51)` |
| 无损目标 | `get-qos -q id=51 -q name=leaf-15-1` | `get_qos(query={"id": 51, "name": "leaf-15-1"})` |
| 强制回读 | `read-device-qos 51 -q refresh=1` | `read_device_qos(51, query={"refresh": 1})` |
| 执行交换机核对命令 | `check-device-qos 51 -file check.json` | `check_device_qos(51, {"Revision": 3})` |
| 端口趋势 | `get-trend -q device=leaf-15-1 -q port=Eth1/1` | `get_trend(query={"device": "leaf-15-1", "port": "Eth1/1"})` |
| 实时性能流 | `stream-performance` | `stream_performance()` |

示例的 ID、名称、端口和版本需要与实际设备匹配。标为 `json` 的操作要求传入 JSON 文件，使用 `-file -` 可从标准输入读取。SDK 直接传字典或列表。可重复指定 `-q`，同名多值对应 SDK 中的列表。

### 交换机回读与预览

`check.json` 示例为 `{"Revision":3,"Port":"Eth1/1"}`，省略 `Port` 时核对整台交换机。下面的示例只读设备并预览已保存的 Onyx 目标。

```python
device = next(d for d in client.list_devices() if d["Name"] == "leaf-15-1")
device_id = device["ID"]
target = client.get_qos(query={"id": device_id, "name": device["Name"]})
print(client.check_device_qos(device_id, {"Revision": device["Revision"]}))
preview = client.apply_device_qos(device_id, {
    "DeviceRevision": device["Revision"],
    "Revision": target["Revision"],
    "Confirm": False,
})
print(preview)
```

`update-qos` 保存目标。交换机实际下发需要核对预览命令，使用相同版本、`Confirm: true` 和预览返回的 `Digest` 再次调用 `apply-device-qos`。服务器网卡使用 `apply-qos`，Bond 使用 `apply-bond`，均受控制器原有权限及版本检查约束。真机下发确认返回任务编号。通过 `./goroce api get-task ID` 或 `client.get_task(id)` 查询[对账结果](api-reference.md#任务中心)。

### SSH 主机密钥

管理员在网页「测试连接」或单台「重新扫描」时可核对首次连接的指纹。CLI 会在错误中显示 `X-GoRoCE-Host-Key` 的内容，Python 抛出 `APIError`，可读取 `e.status`、`e.message` 和 `e.host_key`。通过设备控制台或可信的运维记录核实目标和 SHA256 指纹后，才可使用同一身份向 `trust-host` 提交 `Target`、`Fingerprint`、`Challenge` 三个字段，再手动重试。确认码 5 分钟内单次有效。密钥变化时控制器不签发确认码，需管理员核查原记录。客户端不会自动信任主机。

### 分页读取操作审计

网页表格默认每页 10 条。操作审计 API 默认每页 25 条，下例用 `Before` 取下一页。只读取失败操作，不打印令牌或请求体。

```python
query = {"limit": 10, "result": "failed"}
while True:
    page = client.list_operations(query=query)
    for row in page["Items"]:
        print(row["ID"], row["Action"], row["Status"])
    if not page["Before"]:
        break
    query["before"] = page["Before"]
```

### 请求失败时

| 状态 | 排查步骤 |
|---|---|
| 400 | 检查 JSON 字段、设备类型及查询参数。设备 ID 和名称应与设备列表一致。 |
| 401 | 核对令牌的有效期、撤销状态及 Bearer 或 Session 认证方式。 |
| 403 | 按[接口速查表](api-reference.md)核对权限。交换机下发同时需要 scan、qos、apply。 |
| 404 | 核对设备 ID、端口名称和功能是否已启用。 |
| 409 | 重新获取当前版本和预览。主机密钥确认失效时重新测试连接。 |
| 502 | 检查连接错误信息。遇到主机密钥提示时按上面的步骤核对指纹。 |

发生超时或网络中断时，先查询操作审计及设备当前状态，确认变更是否生效，再决定是否重新提交。

### 下载与事件流

- 下载凭据须使用管理员或有 `credential_export` 权限的会话。可通过 `GET /api/v1/credentials/export` 查询可选凭据。CLI 的令牌文件应存放会话密钥，SDK 用 `Client(url, session=session_key)`。请求体的 `IDs` 是选中的凭据编号数组，`Token` 是当前会话的原登录令牌，`Passphrase` 是独立文件口令（至少 6 个字符）。请通过标准输入或内存传入敏感字段。返回的加密 ZIP 中包含 `credentials.csv`，解压后请按明文凭据保管。
- `binary` 操作要求显式指定 `-out 新文件` 或 `-out -`。例如 `./goroce api issue-join-scripts -file nodes.json -out node-1.py`，输入为 `[{"Name":"node-1","Target":"10.20.0.21"}]`。单台返回脚本，多台返回 ZIP。脚本含一次性凭据。CLI 对新文件设置私有权限并拒绝覆盖已有文件。SDK 返回 `bytes`。
- Join 的预检、二进制下载、注册和节点扫描使用 HTTPS 注册地址及对应的邀请或扫描令牌。下载前需完成预检。实验室控制接口使用实验室角色令牌。
- 普通发现模式下，`-sync-interval 0` 停用性能采集，性能和事件接口可能返回 404。实验室相关路由也依赖对应功能开启。
- CLI 原样输出事件流，按 Ctrl+C 退出。SDK 逐帧返回 JSON，提前结束时可用 `contextlib.closing` 关闭迭代器。其他响应按 JSON 解码，空响应返回 `None`。HTTP 错误令 CLI 以非零退出，SDK 抛出 `APIError`。

## 新增接口

在 [操作清单](../cmd/goroce/api.txt) 登记方法、路径和格式，同步更新[接口速查表](api-reference.md)，执行 `go generate ./cmd/goroce` 更新 SDK。执行 `make test` 检查路由覆盖、生成结果及两端客户端行为。
