# 用 Docker 运行 GoRoCE

## 本地发现模式

在仓库根目录执行。使用带 BuildKit 的 Docker 和支持 `up --wait` 的 Compose v2。

```sh
docker compose up -d --build --wait
docker compose ps
docker compose exec goroce cat /data/admin.token
```

打开 [登录页](http://127.0.0.1:8080/login)。在私密终端读取令牌，避免将令牌写进镜像、环境变量或日志。控制器以 UID 10001 运行，无需特权模式或挂载 RDMA 设备。SSH 采集需要容器能访问设备管理地址，设备端仍需满足[接入要求](device-onboarding.md)。

| 操作 | 命令 |
| --- | --- |
| 查看日志 | `docker compose logs --tail 100 goroce` |
| 查看设备 | `docker compose exec goroce goroce api list-devices` |
| 核对 Join 地址和架构 | `docker compose exec goroce goroce api list-join-scripts` |
| 更换管理员令牌并使旧会话失效 | `docker compose exec goroce goroce token rotate` |
| 运行独立测试，核对端口映射、双架构和容器重建后的数据 | `sh tests/docker.sh` |

默认只在宿主机发布 `127.0.0.1:8080`。可在项目的 `.env` 中设置 `GOROCE_PORT=18080`，重新执行启动命令后用新端口访问。容器中 `-http-all` 让 Docker 能将流量转发给控制器，HTTP 仍只接受 `127.0.0.1` 和 `localhost` 主机名。不要把不受信任的容器接入同一网络。默认 Join 地址只在容器内可用。

## 使用规划文件

以下示例在独立卷和端口上加载规划。自定义 `serve` 参数会替换镜像默认命令，需保留数据库和节点程序路径。将 `-inventory` 换成 `-discover` 可启动发现模式。

```sh
docker build -t goroce:local .
docker run -d --name goroce-demo -p 127.0.0.1:18081:8080 \
  -v goroce-demo:/data -v "$PWD/examples/pilot.yaml:/inventory.yaml:ro" \
  goroce:local serve -http-all -inventory /inventory.yaml \
  -db /data/goroce.db -node-bin-dir ./node-binaries
docker exec goroce-demo cat /data/admin.token
```

访问 [规划控制台](http://127.0.0.1:18081/login)。重复指定 `-inventory` 将重新导入规划。重建容器时省略 `-inventory /inventory.yaml` 和文件挂载，可直接读取卷中的规划。

## Linux 管理网 HTTPS 和跨主机 Join

使用宿主机网络，让控制器绑定节点可达的管理 IP，保留本机 HTTP 回环监听。不要加 `-http-all` 或 `-p`。将示例 IP 替换为宿主机实际地址，证书 SAN 必须包含该 IP。将证书和私钥放入专用目录，确保容器用户可读取且私钥不向其他用户开放。

```sh
docker build -t goroce:local .
docker run -d --name goroce-mgmt --restart unless-stopped --network host \
  -v goroce-mgmt:/data -v /etc/goroce/tls:/tls:ro \
  goroce:local serve -discover -db /data/goroce.db \
  -node-bin-dir ./node-binaries -https-addr 10.20.0.10:8082 \
  -tls-cert /tls/server.crt -tls-key /tls/server.key
docker exec goroce-mgmt cat /data/admin.token
```

确保本机 8080 端口空闲，或用 `-port` 指定其他本机端口。仅向管理网开放 HTTPS。签发脚本前，在「服务器」核对注册地址和架构，并确认控制器可回连节点的 SSH 端口。

## 升级与备份

在同一项目目录执行 `docker compose stop`。备份 `goroce-data` 整个卷，保留文件所有者和权限，妥善保护备份。SQLite、配套的 `goroce.db.controller-key`、`admin.token` 和 `.ssh/known_hosts` 必须一起保留。丢失控制器私钥会影响已保存凭据的解密和节点回连。

更新代码后执行 `docker compose up -d --build --wait`。用原令牌登录并核对设备。需要回退时，停止新容器，恢复匹配旧版本的卷备份，再启动旧镜像。不要让两个控制器同时写入同一数据库。不要执行 `docker compose down -v`，该命令会删除项目数据卷。

## 167 上的仿真与规划环境

| 入口 | systemd 单元 | Compose 项目目录 | 用途 |
|---|---|---|---|
| 8082 | `goroce-lab` | `/opt/goroce-docker` 的 `lab` | 原双轨设备仿真 |
| 8083 | `goroce-hca` | `/opt/goroce-hca` 的 `examples` | [六套 AI 网络规划](../examples/ai-topologies.md) |

8083 使用独立的 `examples.db`、`device.token`、`lab.db.controller-key` 和合并的 `plan.yaml`。控制器只加载已保存的规划，采集间隔设置为 0。六个环境共用登录和数据库，按接线分组。环境菜单支持切换 [CE1、CE2、CE3](../examples/ai-topologies.md)、HPN、ROFT 和 Rail-only。该部署未启动 SSH 设备仿真器或端口采样。管理网 HTTPS 使用现有证书，回环接口为 18083。

```sh
systemctl is-active goroce-lab goroce-hca
cd /opt/goroce-docker
docker compose ps lab
cd /opt/goroce-hca
docker compose ps examples
python3 check.py
```

原 `goroce-lab-128` 与 8083 规划共用端口，已停用。旧数据库和仿真器配置保留在 `/opt/goroce-lab-128`，切换时的备份在 `/opt/goroce-hca/backups`。仅回退时，在 167 先停止并禁用 `goroce-hca`，进入 `/opt/goroce-lab-128` 执行 `docker compose -f compose.json up -d --wait`，再启用并启动 `goroce-lab-128`。旧版验收脚本与旧接线配套。请勿对旧项目无选择地执行 `docker compose up`，以免同时启动两个监听 8083 的控制器。
