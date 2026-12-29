# GoRoCE

[简体中文](README.md) | English

GoRoCE is a self-hosted RoCE network automation and diagnostics platform for data center network and operations teams. From one console, you can trace a server NIC to its switch port, verify cabling, investigate congestion, and check lossless network settings.

![GoRoCE dual-plane topology plan with 32 servers and 16 switches](docs/images/topology.png)

## When to use GoRoCE

- **Bring a cluster online.** Group servers and switches by environment and review plans by rail and plane. The topology shows links confirmed by LLDP at both ends, even in a fabric without a spine.
- **Investigate performance issues.** Check port rates, drops, and PFC events by environment in **Live performance**. **All environments** combines the results. Each environment has its own congestion detection and path analysis.
- **Verify changes.** Plan bonds, VLANs, MTUs, and IP addresses. Compare ECN and PFC targets with device readings. Rehearse approval, execution, and rollback in the lab and review the audit log.

## Explore a dual-plane fabric

The sample runs without physical network equipment. With Go 1.23 or later installed, run these commands from the repository root.

```sh
go build -o ./goroce ./cmd/goroce
./goroce check -inventory examples/pilot.yaml
./goroce serve -inventory examples/pilot.yaml -db goroce-demo.db
```

Open the [local console](http://127.0.0.1:8080/login) and follow **Get your initial token** to sign in. In **Topology**, select `sender-01` to see how its two NICs connect to planes A and B.

## Connect devices and discover the topology

Stop the demo and start discovery with a separate database. Use `-discover` to infer the topology from device snapshots. It cannot be combined with `-inventory`, which loads a plan.

```sh
./goroce serve -discover -db goroce-discovery.db
```

1. Add SSH credentials in **Settings → Credentials**. Verify and save the devices' SSH host keys on the controller.
2. Under **Servers** and **Switches**, choose the drivers listed below, test the connections, and scan the devices. Assign a shared environment label to group devices.
3. In **Topology → Cable discovery**, check the devices and ports at both ends. After recabling, rescan both ends, recompute the topology, and compare it with the plan manually.

The controller continues [collecting data in the background](docs/usage.en.md#device-cache-and-background-collection) after you close the console. By default, it runs a full scan every five minutes and keeps the last successful snapshot if a scan fails. It samples port diagnostics about every two seconds, including on Onyx switches.

Use `-sync-interval` for full scans, `-diagnostic-interval` for diagnostic sampling, and `-sync-parallel` to limit concurrent reads (six devices by default). Set `-sync-interval 0` to disable background collection and read diagnostics and QoS on demand.

With `scan` permission, [Live performance](docs/usage.en.md#live-performance-by-environment) shows background samples from enrolled devices. The monitor tracks received ECN marks on HCAs and separate RX and TX marks on Onyx ports. Without queue depth, new marks in three consecutive valid intervals trigger a persistent congestion alert.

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

| Driver | Platform | LLDP | Ports and lossless settings |
| --- | --- | --- | --- |
| `onyx-ssh` | NVIDIA Onyx 3.10 | Yes | State, speed, RX and TX counters including ECN marked packets when available, priority 3 PFC and ECN settings for the mapped traffic class. Requires `enable` access |
| `nxos-ssh` | Cisco Nexus 93180YC-FX3 in standalone NX-OS mode | Yes | State, speed, counters, PFC for CoS 3, and egress ECN for QoS group 3. Requires JSON output and access to QoS policies |
| `sonic-ssh` | SONiC | No | State and counters. With access to QoS tables, reads priority 3 PFC and the green WRED curve for queue 3 |
| `fakenos` | FakeNOS `cisco_nxos` simulator | Yes | Check port state and cabling and rehearse changes in the [integration lab](tests/lab/README.md) |

### Inspect one device

Use `inspect` to print a single snapshot without enrolling the device. Replace the example OpenSSH aliases with hosts configured for non-interactive login and verified host keys. FakeNOS takes a `host:port` target. See [local FakeNOS setup](docs/usage.en.md#test-locally-with-fakenos) for credentials.

```sh
./goroce inspect -driver linux-ssh -target node-001
./goroce inspect -driver onyx-ssh -target leaf-a0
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

- **Topology discovery.** Test multiple rails, link aggregation, conflicting reports, and recovery in fabrics ranging from dual-NIC hosts to 512 adapters.
- **Congestion alerts.** Review physical port traffic in five two-second intervals, four before the alert and one after. Compare activity at other exits and explore possible sources across up to three switch tiers, stopping at physical NICs.

[Test scenarios and results (Chinese)](tests/README.md#拓扑计算与拥塞告警)

## Current release · 1.0.1-beta

- **Switches.** Run fixed read-only checks under **Lossless settings → Equivalent commands → Verification commands** for Onyx, NX-OS and SONiC. Onyx switches with bound SSH credentials also support preview and confirmation of priority 3 port changes. NX-OS and SONiC configuration commands are preview only. NX-OS has passed simulated SSH tests and awaits hardware validation.
- **Linux NICs.** The initial targets are NVIDIA/Mellanox ConnectX-4 and ConnectX-5. Hardware validation is pending. Applying [lossless settings](docs/usage.en.md#lossless-settings) or [bond configurations](docs/bonds.md) requires a direct SSH node with bound credentials or a joined node that allows remote commands. Obtain separate authorization, drain traffic, and confirm before applying changes.

## Documentation

- [API reference in Chinese](docs/api-reference.md) · Look up HTTP routes, CLI commands, Python methods, permissions and request parameters.

- [CLI and Python SDK](sdk/python/README.md) · Run `./goroce api list` to see all operations. Install the SDK with `python3 -m pip install ./sdk/python` on Python 3.9 or later.

[Operations and configuration guide](docs/usage.en.md)

Additional guides in Chinese cover [device onboarding](docs/device-onboarding.md), [deployment and acceptance testing](docs/mvp.md), [architecture](docs/roce-fabric-design.md), and the [roadmap](docs/TODO.md).
