# GoRoCE

[简体中文](README.md) | English

GoRoCE helps network teams **plan and operate RoCE fabrics for AI clusters**. Compare designs, export port maps and rehearse failures before deployment. Once devices are connected, verify cabling and trace congestion back to a server NIC.

[Try the demo](#run-the-local-demo) · [Test failover](#what-happens-when-one-port-fails) · [Deploy with Docker](#deploy-the-controller-with-docker) · [Connect devices](#connect-devices-and-discover-the-topology) · [User guide](docs/usage.en.md) · [Linux packages](https://github.com/luscis/goroce/releases/tag/1.0.2-beta)

![GoRoCE1 in 3D with paired Core switches linking the A and B planes of two Pods](docs/images/topology.en.png)

*Eight pairs of Core switches link the two GoRoCE1 Pods. The 256 servers use 2,048 dual-port HCAs and 4,096 access ports.*

## When to use GoRoCE

| Task | What you can do |
| --- | --- |
| Design a fabric | [Generate a topology](examples/topology-tool.md) from server, NIC and switch specifications. Compare port counts, inter-Pod capacity and [equipment costs](docs/goroce-2048.xlsx). |
| Verify installation | Export cable maps, VLANs, IP assignments and BGP peers. Check each planned connection against LLDP reports from both ends. |
| Review availability | Select two servers and simulate a port, card or remote fabric outage. Identify reachable service addresses and withdrawn next hops. |
| Troubleshoot congestion | Use **Live performance** to review rates, drops, ECN marks and PFC alerts by environment. Trace traffic to its source. |
| Review changes | Compare lossless settings with device readings and preview commands. Rehearse approval, execution and rollback in a lab and review the audit log. |

## Run the local demo

Explore six example networks from `main` without connecting any devices. Build from source for the GoRoCE3 (G3) **Per-Node BGP** drill. The published `1.0.2-beta` packages predate this feature.

Run these commands from the repository root with Go 1.23+ and Python 3.9+.

```sh
go build -o ./goroce ./cmd/goroce
mkdir -p build/ai-topologies
python3 examples/ai-topologies.py --showcase --csv-dir build/ai-topologies \
  > build/ai-topologies/showcase.yaml
./goroce check -inventory build/ai-topologies/showcase.yaml
./goroce serve -inventory build/ai-topologies/showcase.yaml -sync-interval 0 \
  -port 18086 -db build/ai-topologies/showcase.db -token-file build/ai-topologies/showcase.token
```

Run `cat build/ai-topologies/showcase.token` in a separate private terminal at the repository root. Use the token to sign in to the [local GoRoCE3 topology](http://127.0.0.1:18086/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g3-a01). The same directory contains `goroce3-bgp.csv` for BGP peers and `goroce3-failover.csv` for port and service addresses.

## What happens when one port fails?

G3 uses **Per-Node BGP**. Each server peers with two Leaf switches over separate ports on the same HCA. Both eBGP sessions advertise the same service `/32`. When BFD detects an access failure, eBGP withdraws the affected path.

These are the values for rail 0 (R0) on `node-g3-001`.

| Field | Meaning |
| --- | --- |
| `VLAN 3201` | Layer 2 network ID for port A. Port B uses VLAN 3301. |
| `10.168.0.40/25` | Interface address and prefix length for port A (`enp17s0f0`). Its Leaf gateway is `10.168.0.1`. Port B uses `10.168.32.40/25`. |
| `10.194.0.1/32` | Service address for this HCA. If one port fails, the other port can still advertise this address. |

1. Show both planes, start from `node-g3-001` and click **Select remote Pod** to choose `node-g3-129` as the destination.
2. In **Dual-port HCA drill**, select the destination's `R0 · hca-0` and click **Fail port A**. Expand **VLAN and IP plan** and search for `R0`. The heading still shows **8/8** because every rail has a path. Only side B survives on R0, leaving **15/16** rail and plane combinations.
3. Open **Source routes** and look up `10.194.4.1/32` under **Withdrawn** and **Routes**. The source drops the next hop via `10.168.0.1`. After convergence, new flows can use `10.168.32.1` on side B.

![Per-Node BGP drill showing the withdrawn A and surviving B next hops in both directions for R0](docs/images/goroce3-routes.en.png)

Click **Restore** before each additional drill. Start each one with the same server pair.

| Failure | Reachable rails | Check the impact |
| --- | ---: | --- |
| R0 HCA fails | 7/8 | Both ports fail. Other HCAs do not automatically take over the R0 service address. |
| All uplinks on `leaf-g3-a201` fail | 8/8 | Access sessions stay up, but R0 loses its A path to server 129. Switch to server 161 on another Leaf to see both paths. |
| Cut inter-Pod A | 8/8 | Every rail depends on B. Check the remaining egress capacity separately. |
| Cut both sides | 0/8 | The Pods lose connectivity to each other. Select `node-g3-033` in the source Pod to see all eight local rails still reachable. |

The drill derives paths after convergence from planned cabling and routing. It leaves devices unchanged. Verify BFD detection time, convergence time, throughput and recovery of existing RDMA queue pairs (QPs) [on hardware](docs/roce-fabric-design.md#ce3-远端-fabric-故障与逐目的切换).

## Compare AI training and inference networks

Use the environment menu to switch between [six example fabrics](examples/ai-topologies.md). Each Pod has 128 servers with eight physical HCAs each. A dual-port card counts once. In the diagram, Z identifies a Pod, P a plane and R a rail.

| Model | Pods | Physical HCAs | Connectivity |
| --- | ---: | ---: | --- |
| GoRoCE1 · Core2Core | 2 | 2,048 | Eight Cores per Pod connect in matched pairs across Pods. |
| GoRoCE2 · Core2Spine | 2 | 2,048 | Eight Z1 Cores connect directly to Z2 Spines on the same plane. |
| GoRoCE3 · Per-Node BGP | 2 | 2,048 | GoRoCE2 cabling with eBGP and BFD between servers and Leaves. |
| HPN | 1 | 1,024 | Dual ports connect to separate Leaves. Simulate service /32 route withdrawal and neighbor takeover. |
| ROFT | 1 | 1,024 | One plane with a VLAN per Leaf. Spines route between Leaves. |
| Rail-only | 1 | 1,024 | One dedicated switch per rail provides direct Layer 2 connectivity. |

In the [local GoRoCE1 topology](http://127.0.0.1:18086/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g1-a01), select `Z2-R0` for rail 0 in the second Pod. Click **Reset** and **Select remote Pod** to trace inter-Pod paths. Select a device and open **Addresses, routes & BGP** to inspect next hops.

Resources in Chinese include a [comparison of five 2,048-HCA designs](docs/goroce-comparison.md), [deployment guide](docs/goroce-deployment.md), [IP plan](docs/goroce-address-plan.md), [VLAN guide](docs/goroce-vlan.md), [BGP guide](docs/goroce-bgp.md), [route audit](docs/goroce-route-audit.md) and port workbooks for [GoRoCE1](docs/goroce-core-core.xlsx) and [GoRoCE2](docs/goroce-deployment.xlsx).

<details>
<summary>Try GoRoCE1 alone without Python</summary>

```sh
go build -o ./goroce ./cmd/goroce
./goroce check -inventory examples/goroce.yaml
./goroce serve -inventory examples/goroce.yaml -sync-interval 0 -db goroce1-demo.db
```

Open the [local 3D topology](http://127.0.0.1:8080/topology?view=3d) and follow **Get your initial token** to sign in. Expand a Node group to see 32 servers. Select `node-001` and `node-129` to view an inter-Pod path.

</details>

## Deploy the controller with Docker

With Docker and Compose v2 installed, start discovery mode from the repository root. The first build downloads base images and Go dependencies.

```sh
docker compose up -d --build --wait
docker compose exec goroce cat /data/admin.token
```

Read the token in a private terminal and sign in to the [local console](http://127.0.0.1:8080/login). If the port is busy, prefix the startup command with `GOROCE_PORT=18080` and use that port in the browser. Compose publishes HTTP on host loopback only. The image uses `-http-all` for port forwarding inside the container. Keep this plaintext port private.

The `goroce-data` volume at `/data` stores SQLite, the controller key, tokens and SSH host keys. Before upgrading, stop the service and back up the entire volume, then repeat the startup command. `docker compose down` preserves the volume. Adding `-v` deletes it.

The image runs on Linux AMD64 and ARM64 and includes both Join binaries. Cross-host Join requires a management HTTPS address. See the [Docker deployment guide (Chinese)](docs/docker.md).

## Connect devices and discover the topology

Stop the demo and start discovery with a separate database. Use `-discover` to infer the topology from device snapshots. It cannot be combined with `-inventory`, which loads a plan.

```sh
./goroce serve -discover -db goroce-discovery.db
```

1. Add SSH credentials in **Settings → Credentials**. Verify and save the devices' SSH host keys on the controller.
2. Under **Servers** and **Switches**, choose the drivers listed below, test the connections, and scan the devices. Assign a shared environment label to group devices.
3. In **Topology → Cable discovery**, check the devices and ports at both ends. After recabling, rescan both ends, recompute the topology, and compare it with the plan manually.

The controller continues [collecting data in the background](docs/usage.en.md#device-cache-and-background-collection) after you close the console. By default, it runs a full scan every five minutes and keeps the last successful snapshot if a scan fails. It polls switches and servers once every two seconds by default.

Use `-sync-interval` for full scans, `-diagnostic-interval` for diagnostic sampling, and `-sync-parallel` to limit reads in the shared queue (six devices by default). The first 128 eligible Onyx switches use [dedicated staggered collection](docs/usage.en.md#dedicated-onyx-collection) by default. Set `-switch-collection=false` to return them to the shared queue. Set `-sync-interval 0` to disable background collection and read diagnostics and QoS on demand.

With `scan` permission, [Live performance](docs/usage.en.md#live-performance-by-environment) shows background samples from enrolled devices. The monitor tracks received ECN marks on HCAs and separate RX and TX marks on Onyx ports. The first valid interval with new ECN marks triggers L1 (notice). Consecutive marked intervals raise the alert to L2 (warning) on the second and L3 (critical) on the third.

## Supported drivers

### Linux servers

| Connection method | When to use it | How to connect |
| --- | --- | --- |
| Join (recommended) | Batch deployment and ongoing management | Save the management address and run the Join script on the node. The controller registers and scans it over SSH. |
| Direct SSH | Existing servers with SSH access | Choose a credential and test the connection. The `linux-ssh` driver requires no GoRoCE installation on the node. |

Both methods use Python 3 and iproute2 to collect hardware, NICs, RDMA, bonds, VLANs, addresses and lossless settings. LLDP discovery requires `lldpd`.

Use [Join scripts](docs/usage.en.md#enroll-devices-and-discover-lldp-neighbors) for batch enrollment. All Linux nodes use the `linux-ssh` driver. The controller records the connection method (`join` or `ssh`) and status separately. The controller connects back over SSH, scans the node automatically, and can issue upgrade scripts for managed nodes. Remote Join requires an HTTPS registration address reachable from the nodes and a matching certificate.

### Switches

All switch drivers support SSH and Telnet. Choose **Management protocol** under **Connection and authentication** when adding or editing a switch. Prefer SSH. Telnet sends credentials and commands in plaintext. Use it only on an isolated management network.

| Driver | Platform | LLDP | Ports and lossless settings |
| --- | --- | --- | --- |
| `h3c-comware7` | H3C S6520-24S-SI, S7503E-M, S5560X-54C-EI, MSR36-40 and WX2510H | When enabled | Model detection, physical ports, speed, MAC, RX/TX, errors and pause frames. Router and wireless controller access is read-only |
| `networkos-e550-24t16x` | NetworkOS E550 24T16X · 7.2.5.r1 | When enabled | Read-only access to 40 ports, MAC, RX/TX, errors, pause frames, VLANs and aggregation |
| `huawei-s5720s-28p-si-ac` | Huawei S5720S-28P-SI-AC · VRP 5.170 | Yes | 28 GE ports, speed, RX/TX totals, drops, errors and pause frames |
| `maipu-nss5820-54xqfp` | Maipu NSS5820-54XQFP(V1) · MyPower 9.7.1.11 | When enabled | State, speed, RX/TX totals, drops and errors. Read-only checks for CoS 3 PFC and global ECN |
| `nvidia-msn2010-cb2f` | NVIDIA MSN2010-CB2F · Onyx 3.10.4006 | Yes | State, speed, RX and TX counters including ECN marked packets when available, priority 3 PFC and ECN settings for the mapped traffic class. Requires `enable` and `show inventory` |
| `cisco-93180yc-fx3` | Cisco Nexus 93180YC-FX3 in standalone NX-OS mode | Yes | State, speed, counters, PFC for CoS 3, and egress ECN for QoS group 3. Requires JSON output and access to QoS policies |
| `fakenos` | FakeNOS `cisco_nxos` simulator | Yes | Check port state and cabling and rehearse changes in the [integration lab](tests/lab/README.md) |

Onyx, Cisco, Maipu, Huawei and the three H3C switches support separate previews and confirmed changes for [port LLDP, LACP and VLAN settings](docs/usage.en.md#switch-ports).

### Inspect one device

Use `inspect` to print a single snapshot without enrolling the device. Replace the example OpenSSH aliases with hosts configured for non-interactive login and verified host keys. FakeNOS takes a `host:port` target. See [local FakeNOS setup](docs/usage.en.md#test-locally-with-fakenos) for credentials.

```sh
./goroce inspect -driver linux-ssh -target node-001
./goroce inspect -driver nvidia-msn2010-cb2f -target leaf-a0
```

For SSH password authentication, use a hostname or IP address and a verified host key file. The `-ssh-password` flag prompts for a password without echoing it.

```sh
./goroce inspect -driver nvidia-msn2010-cb2f -target 192.0.2.10 \
  -ssh-user admin -ssh-password -known-hosts ./known
```

## Build Linux releases

Use GNU Make, Go 1.23 or later, tar and either sha256sum or shasum.
The test suite also requires Python 3.

```sh
make test
make release
make verify
```

Choose the archive in `dist/` for your controller's CPU. Both packages
include AMD64 and ARM64 node binaries. Start the extracted controller
with `-node-bin-dir ./node-binaries`. Use `make node-binaries` to build
just the two node programs. See the [release guide](docs/release.md).

## Lab validation

- [512, 2048 and 4096 HCA examples](examples/README.md) cover single-Pod and two-Pod deployments.
- [Eight-rail, dual-plane lab (Chinese)](tests/lab/128x8.md) covers configuration, startup and verification for 128 servers with eight HCAs each, 32 Leaf switches and four Spine switches (two per plane).
- **Topology discovery.** Test multiple rails, link aggregation, conflicting reports, and recovery in fabrics ranging from dual-NIC hosts to 512 adapters.
- **Congestion alerts.** Review three sampling intervals before the alert and two after it, typically six and four seconds respectively. Compare inputs at the exit peak, check for early throttling and competing exits, and trace through up to six switches to a source NIC, including paths through a Core.

[Test scenarios and results (Chinese)](tests/README.md#拓扑计算与拥塞告警)

## Published release · 1.0.2-beta

Compare GoRoCE1 and GoRoCE2 inter-Pod cabling, inspect HCA and port counts per device, and simulate plane or port outages. The `inspect` command can prompt for an SSH password and use a specified username and `known_hosts` file.

[Download Linux packages](https://github.com/luscis/goroce/releases/tag/1.0.2-beta) · [Release notes (Chinese)](docs/1.0.2-beta.md) · [Upgrade guide](docs/release.md)

- **Switches.** Run fixed read-only checks under **Lossless settings → Equivalent commands → Verification commands** for Onyx and NX-OS. Onyx switches with bound SSH credentials also support preview and confirmation of priority 3 port changes. NX-OS configuration commands are preview only. NX-OS has passed simulated SSH tests and awaits hardware validation.
- **Linux NICs.** The initial targets are NVIDIA/Mellanox ConnectX-4 and ConnectX-5. Hardware validation is pending. Applying [lossless settings](docs/usage.en.md#lossless-settings) or [bond configurations](docs/bonds.md) requires a direct SSH node with bound credentials or a joined node that allows remote commands. Obtain separate authorization, drain traffic, and confirm before applying changes.

## Documentation

- [API reference in Chinese](docs/api-reference.md) · Look up HTTP routes, CLI commands, Python methods, permissions and request parameters.

- [CLI and Python SDK](sdk/python/README.md) · Run `./goroce api list` to see all operations. Install the SDK with `python3 -m pip install ./sdk/python` on Python 3.9 or later.

[Operations and configuration guide](docs/usage.en.md)

Additional guides in Chinese cover [device onboarding](docs/device-onboarding.md), [deployment and acceptance testing](docs/mvp.md), [architecture](docs/roce-fabric-design.md), and the [roadmap](docs/TODO.md). · [Project structure (Chinese)](docs/project-structure.md)
