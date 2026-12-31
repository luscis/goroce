# GoRoCE

[简体中文](README.md) | English

GoRoCE is a platform for automated monitoring of data center RoCE networks.

![GoRoCE1 in 3D with paired Core switches linking the A and B planes of two Pods](docs/images/topology.en.png)

**GoRoCE1 · Core2Core** links two Pods through eight pairs of Core switches. Each pair connects matching planes, A to A or B to B. The 256 servers have 2,048 dual-port HCAs and 4,096 connected ports.

## When to use GoRoCE

- **Bring a cluster online.** Group servers and switches by environment and review plans by rail and plane. The topology shows links confirmed by LLDP at both ends, even in a fabric without a spine.
- **Investigate performance issues.** Check port rates, drops, and PFC alerts by environment in **Live performance**. **All environments** combines the results. Each environment has its own congestion detection and path analysis.
- **Verify changes.** Plan bonds, VLANs, MTUs, and IP addresses. Compare ECN and PFC targets with device readings. Rehearse approval, execution, and rollback in the lab and review the audit log.

## Deploy the controller with Docker

With Docker and Compose v2 installed, start discovery mode from the repository root. The first build downloads base images and Go dependencies.

```sh
docker compose up -d --build --wait
docker compose exec goroce cat /data/admin.token
```

Read the token in a private terminal and sign in to the [local console](http://127.0.0.1:8080/login). If the port is busy, prefix the startup command with `GOROCE_PORT=18080` and use that port in the browser. Compose publishes HTTP on host loopback only. The image uses `-http-all` for port forwarding inside the container. Keep this plaintext port private.

The `goroce-data` volume at `/data` stores SQLite, the controller key, tokens and SSH host keys. Before upgrading, stop the service and back up the entire volume, then repeat the startup command. `docker compose down` preserves the volume. Adding `-v` deletes it.

The image runs on Linux AMD64 and ARM64 and includes both Join binaries. Cross-host Join requires a management HTTPS address. See the [Docker deployment guide (Chinese)](docs/docker.md).

## Explore GoRoCE1 in 3D

Run the [standalone GoRoCE1 plan](examples/goroce.yaml) from the repository root with Go 1.23 or later. No physical devices are required.

```sh
go build -o ./goroce ./cmd/goroce
./goroce check -inventory examples/goroce.yaml
./goroce serve -inventory examples/goroce.yaml -sync-interval 0 -db goroce1-demo.db
```

Open the [local 3D topology](http://127.0.0.1:8080/topology?view=3d) and follow **Get your initial token** to sign in. Click a Node group to expand its 32 servers. Click **Select remote Pod** to trace the path from `node-001` to `node-129` through paired Cores such as `core-a01` and `core-a05`.

## Compare AI training and inference networks

Compare [five 2,048-HCA designs](docs/goroce-comparison.md) and [estimate equipment costs](docs/goroce-2048.xlsx) (Chinese). The showcase includes both GoRoCE designs. Each supports up to 8,192 physical HCAs across two Pods.

Use the binary built above and Python 3.9 or later to generate [five example fabrics](examples/ai-topologies.md). Each Pod has 128 servers with eight physical HCAs each, for a total of 1,024 HCAs per Pod. A dual-port card counts once.

| Model | Pods | Physical HCAs | Connectivity |
| --- | ---: | ---: | --- |
| GoRoCE1 | 2 | 2,048 | Eight Cores per Pod connect in matched pairs across Pods. |
| GoRoCE2 | 2 | 2,048 | Eight Z1 Cores connect directly to Z2 Spines on the same plane. |
| HPN | 1 | 1,024 | Dual ports connect to separate Leaves. Simulate service /32 route withdrawal and neighbor takeover. |
| ROFT | 1 | 1,024 | One plane with a VLAN per Leaf. Spines route between Leaves. |
| Rail-only | 1 | 1,024 | One dedicated switch per rail provides direct Layer 2 connectivity. |

```sh
mkdir -p build/ai-topologies
python3 examples/ai-topologies.py --showcase > build/ai-topologies/showcase.yaml
./goroce check -inventory build/ai-topologies/showcase.yaml
./goroce serve -inventory build/ai-topologies/showcase.yaml -sync-interval 0 \
  -port 18086 -db build/ai-topologies/showcase.db -token-file build/ai-topologies/showcase.token
```

To reproduce the screenshot, open [GoRoCE1 in the local showcase](http://127.0.0.1:18086/topology?view=3d&environment=plan%3Ahca-examples%2Fcore-g1-a01), click **Full screen** and set **Rotation** to 10°. The showcase uses `node-g1-` for GoRoCE1 and `node-ha-` for GoRoCE2.

**Z identifies a Pod, P a plane and R a rail.** The overview groups Z1-PA and Z1-PB under Z1, and Z2-PA and Z2-PB under Z2.

Click a Leaf, Spine or server group to expand only that group. Click **Reset** to return to the overview.

1. Both selectors start on server 001. Select 002 as the destination to highlight the path in 2D and 3D. Selecting 001 again clears the path.
2. Select `Z2-R0` to see rail 0 on servers 129–256. Select `Z2-PA` to isolate side A.
3. Click **Reset**, then **Select remote Pod**. Trace `NODE-G1-001` to `NODE-G1-129` through the paired Cores and check the estimated one-way inter-Pod capacity.
4. Under **Simulate outage**, choose `Z1-PA`. Inter-Pod traffic shifts to side B while Z2 can still use side A locally. Traffic changes rails only inside an endpoint.

The simulation uses the plan and leaves devices unchanged. See the [topology generator](examples/topology-tool.md), [route audit](docs/goroce-route-audit.md), [deployment guide](docs/goroce-deployment.md), [IP plan](docs/goroce-address-plan.md), [VLAN guide](docs/goroce-vlan.md), [BGP guide](docs/goroce-bgp.md), [GoRoCE1 port workbook](docs/goroce-core-core.xlsx) and [GoRoCE2 port workbook](docs/goroce-deployment.xlsx) in Chinese.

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

[Project structure (Chinese)](docs/project-structure.md)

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
| `sonic-ssh` | SONiC | No | State and counters. With access to QoS tables, reads priority 3 PFC and the green WRED curve for queue 3 |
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

## Current release · 1.0.2-beta

Compare GoRoCE1 and GoRoCE2 inter-Pod cabling, inspect HCA and port counts per device, and simulate plane or port outages. The `inspect` command can prompt for an SSH password and use a specified username and `known_hosts` file.

[Download Linux packages](https://github.com/luscis/goroce/releases/tag/1.0.2-beta) · [Release notes (Chinese)](docs/1.0.2-beta.md) · [Upgrade guide](docs/release.md)

- **Switches.** Run fixed read-only checks under **Lossless settings → Equivalent commands → Verification commands** for Onyx, NX-OS and SONiC. Onyx switches with bound SSH credentials also support preview and confirmation of priority 3 port changes. NX-OS and SONiC configuration commands are preview only. NX-OS has passed simulated SSH tests and awaits hardware validation.
- **Linux NICs.** The initial targets are NVIDIA/Mellanox ConnectX-4 and ConnectX-5. Hardware validation is pending. Applying [lossless settings](docs/usage.en.md#lossless-settings) or [bond configurations](docs/bonds.md) requires a direct SSH node with bound credentials or a joined node that allows remote commands. Obtain separate authorization, drain traffic, and confirm before applying changes.

## Documentation

- [API reference in Chinese](docs/api-reference.md) · Look up HTTP routes, CLI commands, Python methods, permissions and request parameters.

- [CLI and Python SDK](sdk/python/README.md) · Run `./goroce api list` to see all operations. Install the SDK with `python3 -m pip install ./sdk/python` on Python 3.9 or later.

[Operations and configuration guide](docs/usage.en.md)

Additional guides in Chinese cover [device onboarding](docs/device-onboarding.md), [deployment and acceptance testing](docs/mvp.md), [architecture](docs/roce-fabric-design.md), and the [roadmap](docs/TODO.md).
