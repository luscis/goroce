# 按设备规格生成和校验拓扑

[ai-topologies.py](ai-topologies.py) 接收模型、服务器或网卡数量、交换机端口规格。先计算端口和地址需求，再生成接线和邻居，最后用 GoRoCE 读取实际 YAML。工具只写本地文件，不连接控制器或操作交换机。

在仓库根目录使用 Python 3.9 或更新版本。脚本只依赖 Python 标准库。默认通过 `go run ./cmd/goroce check` 复核，使用仓库的 Go 工具链。也可传入 `--goroce /path/to/goroce` 指定支持 `linkgbps` 的新版程序。单独复制脚本时，可使用该参数或将新版程序放在 PATH 中。

## 先检查，再导出

GoRoCE1 的双 Pod 规模可用 `--model goroce --nodes 256` 复现，结果与 `--profile goroce` 的独立规划一致。`--showcase` 同时输出两种 GoRoCE、HPN、ROFT 和 Rail-only，对应 8083 的五套环境。指定 `--showcase --inter-pod core-core` 或 `--showcase --inter-pod core-spine` 则只保留一种 GoRoCE，沿用四套环境的设备名和地址。要复现原来的集中 Core 接线，在 `--model goroce`、`--profile goroce` 或 `--showcase` 后增加 `--inter-pod core-spine`。以下采用每 Pod 128 台八卡服务器的 GoRoCE 规划，跨 Pod 通信只经 Core。每台 Leaf 有 64 个 100G 端口，Spine 有 64 个 100G 下联和 4 个 400G 上联，Core 有 64 个 400G 端口。

```sh
python3 examples/ai-topologies.py --model goroce --nodes 256 \
  --hcas-per-node 8 --leaf 64x100G --spine 64x100G+4x400G \
  --core 64x400G --check-only

python3 examples/ai-topologies.py --model goroce --hcas 2048 \
  --leaf 64x100G --spine 64x100G+4x400G --core 64x400G \
  --out build/goroce-2048
```

JSON 的 `planes` 表示全部 Pod 的物理平面数，`planes_per_pod` 和 `layout.planes` 表示每个 Pod 的平面数。`pod_planes` 列出 POD1-A、POD1-B、POD2-A、POD2-B。

两条命令的规模一致。预期为 每 Pod 1,024 张物理卡，全网 2,048 张卡、4,096 个接入口、128 台 Leaf、128 台 Spine、16 台 Core、8,960 条物理链路和 10,240 条 eBGP 邻接。GoRoCE2 为 8 台 Core、8,704 条物理链路和 8,192 条 eBGP 邻接。详见[扩容与施工比较](../docs/goroce-comparison.md)。跨 Pod 单向出口正常时为 102.4 Tb/s，单台 Core 故障后 89.6 Tb/s，整平面故障后 51.2 Tb/s。以上是双平面合计的理论值。

## 双 Pod 扩到 8,192 卡

GoRoCE1 和 GoRoCE2 的规划上限均为双 Pod 合计 8,192 张物理 HCA。按 8 卡计算每 Pod 最多 512 台服务器。按服务器数输入时也检查上限。省略 Spine 规格时，4,096 卡及以下使用 64×100G + 4×400G，超过 4,096 卡使用 128×100G + 16×400G。显式指定的设备规格始终按原值校验。

```sh
# 保持跨区 2:1，4,096 卡需要增加上联
python3 examples/ai-topologies.py --model goroce --hcas 4096 --spine 64x100G+8x400G --check-only

# 终期两种接线各生成一套，独立加载
for mode in core-core core-spine; do
  python3 examples/ai-topologies.py --model goroce --inter-pod "$mode" --hcas 8192 \
    --leaf 64x100G --spine 128x100G+16x400G --core 64x400G --out "build/8192-$mode"
done
```

每台 Leaf 用 32 个 100G 口接 HCA，32 个 100G 口接 Spine。终期每台 Spine 共 144 个可用接口，1–128 接 Leaf，129–144 接 Core。每台 Core 1–32 接本地 Spine，33–64 接对端 Core 或远端 Spine。见[单台接口和分期采购](../docs/goroce-comparison.md#单台接口规格)。

## 模型和输入

| 模型 | 接线规则 | 省略规格时的 Leaf | 省略规格时的 Spine |
|---|---|---|---|
| `goroce`（兼容 `dual-pod-ha`） | 四个 Pod 平面，每卡双口分接本地 A/B，跨 Pod 经同侧 Core | 64×100G | ≤4,096 卡用 64×100G + 4×400G，更大规模用 128×100G + 16×400G |
| `hpn` | 单 Pod，每卡双口分接 A/B，端口独立寻址 | 64×100G | 32×100G |
| `roft` | 单 Pod 单平面，每卡单口，同轨分组 | 64×100G | 32×100G |
| `rail-only` | 单层，每轨一台专用 Leaf，全部端口接服务器 | 64×100G | 无 |

- `--nodes` 是全部 Pod 的服务器总数，`--hcas` 是物理卡总数。至少指定一项，同时指定时必须满足总卡数等于服务器数乘以 `--hcas-per-node`，后者默认 8。每台卡数等于轨道数。双口卡只计一次。
- 单组规格写成 `64x100G`。双组规格用 `+`，前一组下联，后一组上联。支持 `x`、`×` 或 `*`，含星号的参数建议加引号。模型名称和速率单位忽略大小写。
- 同速 Leaf 默认用一半端口上联，奇数向下取整，可用 `--leaf-uplinks` 改写。双 Pod 的同速 Spine 默认预留 4 个上联口，可用 `--spine-uplinks` 改写，每平面至少 2 台 Core。显式双组规格直接使用给定分配。
- 省略 `--core` 时，按两侧 Spine 总数和上联速率推算每台 Core 的最低同速规格。单 Pod 无 Core。设备规格表示能同时启用的物理口，不自动推断端口拆分、插槽互斥和模块兼容性。
- `--check-only` 使用临时目录复核，不发布文件。`--json` 输出机器可读报告。默认输出到 `build/topologies/<模型>`，可用 `--out` 选择新的目录。目录已存在时停止，避免覆盖之前的规划。

### 其他规模示例

```sh
# 256 台八卡服务器，2,048 张双口 HCA
python3 examples/ai-topologies.py --model hpn --hcas 2048 \
  --leaf 64x100G --spine 64x100G --check-only --json

# 33 台四卡服务器，第二组只接入一台服务器
python3 examples/ai-topologies.py --model roft --nodes 33 --hcas-per-node 4 \
  --leaf 32x100G+8x400G --spine 16x400G --out build/roft-33

# 64 台八卡服务器，八条独立轨道
python3 examples/ai-topologies.py --model rail-only --nodes 64 \
  --leaf 64x100G --out build/rail-only-64
```

## 如何判断规格能否承载

每轨 Leaf 数等于每 Pod 服务器数除以单台 Leaf 下联口数，向上取整。每 Pod 每平面的 Leaf 数再乘轨道数。每对 Leaf 和 Spine 只连一根线，因此每平面的 Spine 数等于一台 Leaf 的上联口数，每台 Spine 至少要有同平面 Leaf 数量的下联口。双 Pod 每平面的 Core 数等于一台 Spine 的上联口数。最后一组按实际服务器数布线。

例如 512 台八卡高可用方案若把 Spine 改成 `64x100G`，同速的 64 口中要留 4 口接 Core，仅余 60 口下联，工具会报告「每台 Spine 下联端口不足，需 64，现有 60，缺 4」。检查失败返回退出码 2，不发布残缺结果。端口可接但出口收敛时会给出提示，是否能承载需结合实际流量判断。

## 输出文件

| 文件 | 用途 |
|---|---|
| `plan.yaml` | 可由 `goroce check -inventory` 或 `goroce serve -inventory` 读取的规划 |
| `switches.csv` | 逐台交换机的角色、平面、Pod、端口总数、已用数和剩余数，以及 `port_spec` 中的端口范围、对端、数量和速率 |
| `cabling.csv` | 每根物理线一行，含端口、速率以及接入侧 Rail、VLAN、IP 和网关 |
| `bgp.csv` | 每条 eBGP 邻接一行，含 VRF、两端 IP、ASN、端口和物理线速。Rail-only 无邻居，跳过此文件 |
| `failover.csv` | 双端口模型每张卡一行，列出 A/B 的网口、IP、Leaf 和网段。还含同一业务 /32 和双侧 ARP 代理 MAC。单 Pod 的远端 Pod 网段为空 |
| `summary.json` | 规模、按单台规格和使用量分组的 `port_specs`、物理接线数量、收敛比、双 Pod 的故障带宽及 GoRoCE 复核结果，速率字段使用 Gb/s |

每个路由型 Leaf 独占一个子网，GoRoCE 和 HPN 的接入子网只连接网关与 HCA，Leaf–Spine 使用独立无标签 /31。ROFT 仍在接入子网内配置 Spine SVI。大规模时可采用四字节私有 ASN。地址和设备名用于独立规划，不应直接拼接多个自定义结果。IP、VLAN、ASN、网卡名及 GPU 亲和性需与现场核对。物理线速不按 VRF 数重复累计，链路预算无法证明实际 BGP、ECMP 或 RDMA 恢复能力。详见[双端切换与负载验收](ai-topologies.md#双端切换与负载验收)。

固定示例仍用 `--profile`、`--showcase` 或 `--combined` 生成。自定义参数与这三个模式互斥。无参数运行会按原有约定重新生成仓库中的四份独立 YAML。
