# GoRoCE

[简体中文](README.md) | English

GoRoCE is a self-hosted RoCE network automation and diagnostics platform for data center network and operations teams. From one console, you can trace a server NIC to its switch port, verify cabling, investigate congestion, and check lossless network settings.

![GoRoCE dual-plane topology plan with 32 servers and 16 switches](docs/images/topology.png)

## When to use GoRoCE

- **Bring a cluster online.** Review the planned topology by rail and plane. After enrolling devices, use the discovered topology to check where each NIC connects and identify links that need an on-site check.
- **Investigate performance issues.** Use congestion alerts, port metrics, and peer information to narrow down which links to inspect first.
- **Verify changes.** Compare intended lossless settings with device readings. Rehearse approval, execution, and rollback in the lab, then review the audit log to see who made each change.

## Explore a dual-plane fabric

The sample runs without physical network equipment. With Go 1.23 or later installed, run these commands from the repository root.

```sh
go build -o ./goroce ./cmd/goroce
./goroce serve -inventory examples/pilot.yaml -db goroce-demo.db
```

Open the [local console](http://127.0.0.1:8080/login) and follow **Get your initial token** to sign in. In **Topology**, select `sender-01` to see how its two NICs connect to planes A and B.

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
- **Congestion alerts.** Compare up to five seconds of device-wide RX and TX before an alert. Compare activity at other exits and explore possible sources up to three switches upstream, stopping at physical NICs.

[Test scenarios and results (Chinese)](tests/README.md#拓扑计算与拥塞告警)

## Current release · 1.0.1-beta

The initial hardware targets are NVIDIA/Mellanox ConnectX-4 and ConnectX-5. Hardware validation is pending. Comparing planned and discovered topologies is a manual step. Access to physical switches is read-only. Applying NIC settings requires separate authorization and confirmation.

## Documentation

[Operations and configuration guide](docs/usage.en.md)

Additional guides in Chinese cover [device onboarding](docs/device-onboarding.md), [deployment and acceptance testing](docs/mvp.md), [architecture](docs/roce-fabric-design.md), and the [roadmap](docs/TODO.md).
