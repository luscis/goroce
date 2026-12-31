# GoRoCE operations and configuration guide

[Project overview](../README.en.md) · [简体中文](usage.md)

Run the commands below from the repository root.

## Start the console

Requires Go 1.23 or later.

```sh
go test ./...
go build -o ./goroce ./cmd/goroce
./goroce help
./goroce help serve
./goroce version
./goroce check -inventory examples/pilot.yaml
./goroce serve -inventory examples/pilot.yaml -db goroce.db
```

By default, the console listens only on the loopback interface. [Retrieve or reset the administrator token](#device-management-tokens), then [sign in](http://127.0.0.1:8080/login). Both the web pages and the data API require authentication.

For direct management access, append `-https-addr 192.168.236.167:8082 -tls-cert /path/server.crt -tls-key /path/server.key` to the existing `serve` options. Use the controller’s management IP and a trusted certificate with that IP in its SAN. Open `https://192.168.236.167:8082/login` with your address. For a self-signed lab certificate, verify its fingerprint through a trusted channel first. The HTTPS listener shares the console’s authentication, permissions and audit log. Join shares the HTTPS address and certificate by default. A single-use invitation authorizes only node registration. Local HTTP remains on `-port`. Set a different `-join-addr` only for a separate registration listener. After changing the address or certificate, restart and reissue pending scripts.

[Dashboard](http://127.0.0.1:8080/) · [Switches](http://127.0.0.1:8080/switches) · [Servers](http://127.0.0.1:8080/servers) · [Rail and plane topology](http://127.0.0.1:8080/topology) · [Live performance](http://127.0.0.1:8080/performance) · [Topology JSON](http://127.0.0.1:8080/api/v1/topology)

Each SQLite database holds one plan. A validated inventory replaces that plan. Omit `-inventory` on restart to reload the saved plan. The sample includes 3 servers and 6 switches, with port numbers starting at 1. Use a stable physical card identifier for each host's `card` field. Ports on the same host with the same identifier belong to one card.

On a Linux host with RDMA devices, run `./goroce probe -count 30 -interval 1s`. Each sample produces one JSON line on standard output with devices, ports, network interfaces associated with GIDs, and raw cumulative counters. Missing counters appear as `null` and unknown models as `UNKNOWN`. Model detection uses PCI IDs only. Hardware compatibility still requires testing on physical devices.

GoRoCE stores enrolled devices separately from the plan. It displays LLDP discovery snapshots without automatically reconciling them against the plan. The isolated lab supports testing congestion alerts at one-second intervals and changes that require approval. NIC writes require explicit permission and confirmation.

## Documentation

- [GoRoCE MVP deployment and acceptance testing](mvp.md)
- [Self-hosted deployment and RoCE automation architecture](roce-fabric-design.md)

## Plan a dual-plane fabric for 2,048 servers

```sh
python3 examples/servers-2048.py --rails 8 > /tmp/goroce-2048.yaml
./goroce check -inventory /tmp/goroce-2048.yaml
./goroce serve -port 1080 -inventory /tmp/goroce-2048.yaml -db goroce-2048.db
```

By default, each server has 8 HCAs. Plane A carries rails R0, R2, R4, and R6. Plane B carries R1, R3, R5, and R7. Each rail has 64 leaf switches with 64 ports each. Ports 1–32 connect to servers. Ports 33–64 connect to the 32 shared 256-port spine switches in that plane.

The fabric has 512 leaf switches, 64 spine switches, 16,384 access links, and 16,384 uplinks. Use `--rails 2` to generate a plan with two HCAs per server.

Topology opens in 3D on your first visit. Select [2D](http://127.0.0.1:8080/topology?view=2d) in the toolbar to switch views. Colored lines in the upper-left legend identify visible planes and update with the rail and plane filters. The [3D view](http://127.0.0.1:8080/topology?view=3d) works with direct Leaf connections, Leaf–Spine fabrics, dedicated or shared Cores and LLDP devices without plane assignments. Drag to rotate. Choose **Horizontal** or **Vertical** to change the direction of the switch tiers. Switches show their model and management IP when available. In the horizontal layout, switch labels appear below the chassis and cables connect at the sides. Hover for full device information or click to highlight connected links. The 3D overview groups dense sets of Spines with identical physical neighbors and groups Leaves by rail within each environment, Pod and plane. Above 128 servers, Nodes with the same Leaf neighbors start collapsed. Select **Expand devices** to inspect individual devices and cables. Leaf-to-Node links are visible by default. Dense fabrics route cables through the gaps between devices. Select a server or Leaf to isolate its access links.

The browser remembers your view, orientation, rotation, zoom and manual grouping choices for each site and user. Links can specify a view for a single visit. Device, port and filter selections are temporary. **Reset** restores default grouping and zoom. Within each environment and plane, the diagram shows at least as many Leaf symbols as Spine symbols when possible. If there are fewer Leaves, it shows each one separately.

Both views group servers in the same environment by their set of access switches. Click a group in the diagram to expand just that group. The group stays open when you switch views. Click **Reset** to restore the default grouping and zoom. Selecting a server opens its group. The diagram labels LLDP switches without a plane as `default pannel` and uses the `core-`, `spine-` and `leaf-` name prefixes to place switches on separate levels. Links still follow LLDP reports.

In 2D, the [discovered topology](http://127.0.0.1:8080/topology?view=2d) and [planned topology](http://127.0.0.1:1080/topology?view=2d) start in a vertical layout. Both scale to the available width up to 100%. You can zoom in, switch to a horizontal layout or expand all devices. Zooming out and **Fit** keep the center of each layer in place. Fit uses the available height in vertical mode and the available width in horizontal mode. The 2,048 servers appear in 64 groups of 32 between the two planes. Each group connects to the same set of Leaves. Select [a server](http://127.0.0.1:1080/topology?device=node-001) to check each HCA's rail, network interface, and leaf port.

Select **Expand devices** to show each switch and server separately, including servers connected to the same set of leaves. Each line represents one physical cable. Hover over it to see both ports. Changing the orientation, rail, or plane keeps the devices expanded. Select **Overview** to group them again with the current filters.

## Explore a 512-HCA plan

```sh
./goroce serve -inventory examples/hca-512.yaml -db goroce-512.db
```

This example models 256 servers with two independent HCAs each. Each plane has 8 leaf switches and 16 spine switches, with two uplinks per leaf–spine pair. The topology groups servers that share the same pair of leaf switches in the center. Select a device to highlight its links and inspect port details. The plan uses synthetic data and has yet to be checked against LLDP reports.

## Read-only drivers

```sh
./goroce inspect -driver linux-ssh -target node-001
./goroce inspect -driver sonic-ssh -target leaf-a01
./goroce inspect -driver maipu-nss5820-54xqfp -target maipu-leaf
./goroce inspect -driver nvidia-msn2010-cb2f -target onyx-leaf
./goroce inspect -driver cisco-93180yc-fx3 -target nexus-leaf
```

`inspect` requires both `-driver` and `-target`. The examples use host aliases from the local OpenSSH configuration. Verify host keys in advance and configure non-interactive authentication for a read-only account. The `linux-ssh` driver uses Python 3 without installing GoRoCE on the node. The SONiC driver runs `show interfaces counters` and parses physical port data by column.

For SSH password login, supply a hostname or IP address. The port defaults to 22. The following command prompts for the password without echoing it. Onyx also supports keyboard-interactive password authentication.

```sh
./goroce inspect -driver nvidia-msn2010-cb2f -protocol ssh \
  -target 192.0.2.10 -ssh-user admin -ssh-password -known-hosts ./known
```

You can use `-target admin@192.0.2.10` instead of a separate `-ssh-user admin`. Password login connects directly without consulting OpenSSH aliases or saved controller credentials. For automation, inject `GOROCE_SSH_USER` and `GOROCE_SSH_PASSWORD` from a secret manager and omit `-ssh-password`. Keep passwords off the command line.

`-known-hosts` overrides `GOROCE_SSH_KNOWN_HOSTS` for both key and password login. If neither is set, password login uses `~/.ssh/known_hosts` and key login follows the OpenSSH configuration. For a custom port, pair `-target 192.0.2.10:2222` with a `[192.0.2.10]:2222` entry. An unknown or changed key stops the connection. Verify the fingerprint through a trusted channel.

All switch drivers accept `inspect -protocol ssh` and `inspect -protocol telnet`. Omitting the flag preserves the previous default of Telnet for Huawei S5720S and SSH for other switches. Telnet sends credentials in plaintext. On an isolated management network, set `GOROCE_TELNET_USER` and `GOROCE_TELNET_PASSWORD` in the environment and run `./goroce inspect -driver h3c-comware7 -protocol telnet -target 192.0.2.10:23`.

The CLI reports driver capabilities and port snapshots in a common format. The console displays enrolled devices and their snapshots separately from the planned inventory.

In the plan, set `netdev` to the host interface name, such as `enp65s0f0`, and `card` to the physical card identifier. The example switches use `naming: nexus-nxos` to display non-breakout ports on fixed-configuration Cisco Nexus switches as `Eth1/1` through `Eth1/64`. The default labels are P1, P2, and so on. Port names are independent of speed. The naming scheme applies only to the plan view. Collected data retains the device's original interface names.

## Enroll devices and discover LLDP neighbors

For a live network, run `./goroce serve -discover -db direct.db -https-addr 10.20.0.10:8082 -tls-cert console.crt -tls-key console.key` with the controller's management IP in place of `10.20.0.10`. See the [onboarding guide](device-onboarding.md).

1. **Add a server.** Under **Servers → Add server**, select **Join (recommended)** to save the address and download a Join script, or **Direct SSH** to select a credential, test the connection and scan. To issue a Join script from the CLI, run `./goroce invite -name node-001 -target 10.20.0.21` on the controller, securely transfer the file and run `python3 ./node-001.py` as the collection user on the node. Use `./goroce invite -file nodes.json` for a batch.
2. **Register a switch.** Under **Switches → Add switch**, enter the name, driver and target. Select SSH (port 22, the default in the form) or Telnet (port 23) for any driver. For SSH, select an existing credential or use the controller’s SSH certificate or key. For Telnet, select a saved **Username and password (SSH / Telnet)** profile. Password changes affect all devices using that profile. Create credentials under **Settings → Credentials**. Choose **Test connection** to review the reported model, software version and driver match. If the model does not match, check the target and the selected driver. To enroll a batch, set `AccessMethod` to `ssh` or `telnet` in the inventory and run `./goroce enroll -file switches.json -scan` on the controller.
3. **Verify cabling.** Check the interfaces and LLDP neighbors on each device's details page. After a cabling change, rescan both ends and select **Topology → Recompute**.

When adding a server with **Direct SSH**, select a saved credential by its name, username and authentication method. You do not need to re-enter the password. Choose a **New credential** option under **Authentication** to create one. The form opens automatically if no credentials exist.

In **Settings → Credentials → Add credential**, choose **SSH private key**. Generate a dedicated Ed25519 key pair, upload an unencrypted OpenSSH or PEM private key (up to 64 KiB), or paste the key. After saving, download the public key or copy the Linux install command. Authorize the target account, then select **Saved credential** on the server or switch.

Administrators and users with both credential permissions can select entries under **Settings → Credentials → Export CSV**. Users with download access alone can go directly to **Settings → Download credentials**. Each download requires the current login token and a separate archive passphrase of at least 6 characters. Five consecutive failed checks block exports for that session for one minute.

Use a ZIP tool with AES-256 support to extract `credentials.csv` from `goroce-credentials.zip`. The UTF-8 CSV contains credential names, usernames, types and plaintext passwords or individual SSH private keys. Controller key references have an empty `Secret`. To prevent spreadsheet formulas from running, the exporter prefixes certain values with an apostrophe. Remove the first apostrophe only for the fields listed in `EscapedFields` to recover the original values. Protect the extracted plaintext file.

All Linux servers use `Driver: "linux-ssh"`. Set `AccessMethod` to `join` for registration or `ssh` for direct access. The controller migrates existing devices and their connection methods on upgrade. Legacy probe-only nodes require Python 3.

The controller reports `ConnectionStatus` as `pending` before registration, `unverified` before the first scan, `connected` after a successful full scan or `offline` after a failed scan. Offline nodes retain their last successful snapshot.

- **Enrollment.** Run `./goroce enroll -file nodes.json` with entries such as `[{"Name":"node-001","Target":"10.20.0.21"}]`. Select the servers and choose **Download Join script**, or run `./goroce invite -file nodes.json`. Enrollment requires no SSH credentials. The controller scans NICs and LLDP neighbors after registration.
- Use `Plan.Interfaces` and `Plan.Connections` for [expected NICs and peers](../examples/enroll-nodes.json). Under **Servers → Plan review**, compare the plan with the latest scan and confirm each correction per port. Neither a rescan nor a repeated import overwrites an existing plan.
- **Join.** The controller pins the SSH host key supplied by the node. Each script contains a single-use token valid for one hour. The node needs Python 3 and SSH. The script reports host and OS details, downloads the matching Linux binary from the controller, verifies its SHA-256 digest and installs it as `~/.local/bin/goroce`. Linux controllers serve their own architecture by default. For macOS or mixed architectures, supply `-node-bin-dir ./node-binaries` with Linux builds. Enrollment, upgrades and `~/.local/bin/goroce join` install and enable `goroce.service` if both it and `roce-checker.service` are absent. Installation requires root or non-interactive sudo. The service restores verified lossless settings at boot after an explicit apply. Join also checks network management and lldpd status, verifies access through nmcli and lldpcli, lists RoCE peers and requests a controller scan of this node. Use `--local-only` to skip service installation and notification. Older installations need a new upgrade script to provision the scan credential. Add `--install-lldpd` to install the package using the first available command (`yum`, `dnf`, `apt-get`, `apt`) and enable the service with systemd.
- **Direct SSH.** GoRoCE runs read-only Python 3 code over OpenSSH without installing a probe. Run `./goroce inspect -driver linux-ssh -target user@host` to read network interfaces, RDMA mappings, counters, and priority 3 statistics. Linux LLDP discovery uses `lldpd` and `lldpcli -f json0 show neighbors`. It infers links only when it receives neighbor data.
- `fakenos` uses an interactive SSH terminal with the `cisco_nxos` profile bundled in FakeNOS 1.2.1. It runs `show interface status` and `show lldp neighbors`. Specify the target as `host:port` and set `GOROCE_FAKENOS_USER`, `GOROCE_FAKENOS_PASSWORD`, and `GOROCE_FAKENOS_KNOWN_HOSTS` in the service environment. This sample tests command interaction and parsing only. It has no real PFC or ECN counters.

The enrollment API supports `GET/POST /api/v1/devices`, `PUT/DELETE /api/v1/devices/{id}`, and `POST /api/v1/devices/{id}/scan`. CLI reads and writes send `Authorization: Bearer <token>`. The device fields are `Name`, `Driver`, `Target` and optional `CredentialID`. Use this API only for trusted, single-user local testing. Scans run with the service account's SSH privileges. Do not expose the API through an external proxy.

### Device cache and background collection

The controller refreshes devices even when the console is closed. It scans previously scanned devices, joined nodes and targets enrolled with `scan` permission. Pending nodes wait for Join. Run a manual scan to enable collection for older unscanned targets or targets added or changed without scan permission.

- Every 5 minutes a full scan saves hardware, interfaces, networks, LLDP, counters and supported QoS settings to SQLite. Failure preserves the last good snapshot. Reload the list or overview to see new data. In `GET /api/v1/devices`, `Snapshot.Time` records the successful reading. `Sync.Attempted` and `Sync.Failed` describe the last full scan attempt.
- By default, `-diagnostic-interval 2s` schedules one read every two seconds on each switch, server and simulated device. Each Onyx session refreshes port state and link speed roughly every 15 seconds and reads fresh counters on every request. Once diagnostics are available, scheduled Onyx inventory scans use a separate read-only session when parallelism allows. With the optional `-diagnostic-interval 1s`, Linux servers with a persistent SSH session return an initial baseline, then sample every second and send the latest three observations every three seconds. The controller uses monotonic sample ages to process each interval for rates and alarms. The earliest point in a batch can arrive about two seconds later. The diagnostics API keeps the newest sample at the top level, with earlier samples in chronological order in `Previous` and the reporting period in `ReportIntervalMS`. Gaps reset the rate baseline. Longer intervals and connections beyond the retained session limit use individual reads. Simulated servers reuse lab telemetry. Linux RDMA ports prefer physical byte and packet totals from `ethtool -S` and fall back to network interface counters. Source changes reset the rate baseline. Set `-diagnostic-interval` to use a longer interval. `GET /api/v1/devices/{id}/diagnostics` flags old samples as `Stale` after a failure or a prolonged delay. After restart the full snapshot supplies counters until the next sample.
- `GET /api/v1/devices/{id}/qos` returns cached observations with `Cached: true`. **Reload** or `?refresh=1` reads the device and caches the result separately until the next successful full scan. Both diagnostic and QoS endpoints require `scan` permission. Collection leaves saved targets and lab performance monitoring unchanged.

The shared queue defaults to six concurrent background reads. Set `-sync-parallel` to a value from 1 to 32. Actual intervals depend on response times, concurrency and retry backoff. For larger installations, increase the diagnostic interval as needed.

```sh
goroce serve -discover -sync-interval 10m -diagnostic-interval 30s -sync-parallel 4
```

Use `-sync-interval 0` to disable background collection and restore on-demand diagnostic and QoS reads.

#### Dedicated Onyx collection

`goroce serve` enables dedicated Onyx collection by default with a two-second sampling interval. To use the shared queue for Onyx, add `-switch-collection=false` and restart the controller. `-sync-interval 0` disables all background collection and conflicts with an explicit `-switch-collection=true`.

The first 128 eligible Onyx switches by device ID, including both `onyx-ssh` and `nvidia-msn2010-cb2f`, use four staggered groups with dedicated SSH sessions. Other devices continue to use `-sync-parallel`. Total concurrency can exceed that setting. The dedicated collector allows eight simultaneous sampler connections to be established and ten concurrent status or inventory tasks.

The device’s **Live performance** tab shows the group, read time and counts of on-time, planned, skipped and failed reads. Statistics reset on restart or a device revision change. In `GET /api/v1/devices/{id}/diagnostics`, `Collection` includes skip reasons and timeout counts. `Commands` records Ethernet and PFC command times. `Previous` carries up to three earlier samples. `Reset` starts a fresh baseline. `PFCMissing` indicates that the PFC command failed after a successful Ethernet read.

### Test locally with FakeNOS

Build the Go binary first, then run the following commands from the repository root. Standalone demo mode requires local ports 8080 and 26401 to be available.

```sh
python3.13 -m venv .venv
.venv/bin/python -m pip install fakenos==1.2.1 pydantic==2.11.7
.venv/bin/python tests/fakenos/smoke.py
.venv/bin/python tests/fakenos/smoke.py --demo
```

Demo mode generates temporary SSH credentials and a separate host key, then starts the emulator and GoRoCE on loopback. On the **Switches** page, enter `fakenos` as the driver and `127.0.0.1:26401` as the target. The built-in sample has 54 Ethernet interfaces and 3 LLDP reports. It is independent of the 512-HCA plan.

### Multiple rails and planes

Run `./goroce serve -inventory examples/multirail.yaml -db rails.db -port 8081`, open [Topology](http://127.0.0.1:8081/topology), and filter connections by rail and plane. Selecting a rail expands the servers and lists the interfaces on that rail inside each node. Select an interface on an enrolled server to view its details. If a plan omits an interface name, the node shows the HCA name and port number. **All rails** restores the previous grouping. The separate database preserves your existing plan. See [fabric constraints and expansion calculations](roce-fabric-design.md#多轨道与多平面).

### Console settings

Open the settings menu at the lower left (upper right on narrow screens) to switch between Simplified Chinese and English. The browser remembers your choice for each instance. The menu stays accessible when the sidebar is collapsed. **About GoRoCE** shows the instance address, data source, server and switch counts, rails and planes, build environment, and license.

### Email notifications

Administrators can open **Settings → Email notifications**. Automatic delivery starts disabled.

1. Under **Sender**, enter the SMTP host, port and sender address. Choose STARTTLS or implicit TLS for authentication. Unencrypted delivery only supports anonymous relays. The optional console URL is included in messages.
2. Under **Recipients**, add up to 100 distinct addresses. Choose **Receive** and select events separately for each address. Messages are delivered individually.
3. **Save and test** saves both tabs and sends a test message only to the selected address, even with automatic delivery off. Confirm delivery in the recipient's inbox.
4. Turn on **Enable notifications** and save. Choose ECN congestion, PFC alerts, lossless queue drops, shared NIC alerts and device scan failures. Each category except PFC has a separate recovery subscription. Notifications follow state transitions across all environments.

The controller encrypts settings using its controller key. Leave the password blank to retain it. Changing host, port, security mode or username requires a new password or explicit removal. The API returns only whether a password is set. Saves and tests appear in the audit log.

A background queue holds up to 256 events in memory. Failed deliveries are retried after 2 and 10 seconds for up to three attempts. Restarts, settings changes or a full queue can discard pending notices. Consult event history and controller logs when troubleshooting.

### Device management tokens

On first start, `serve` generates a random 32-byte administrator token and saves it in a file with permissions `0600`. By default, `serve` and `enroll` share a file for each port. For port 8080, the paths are as follows.

- macOS — `~/Library/Application Support/GoRoCE/8080.token`
- Linux — `~/.config/GoRoCE/8080.token`

Override the path with `-token-file` or `GOROCE_TOKEN_FILE`. The command-line flag takes precedence. Custom tokens must contain at least 32 characters. Administrator tokens last 30 days by default. Set `serve -admin-token-days` to 1–365 days to change this. Generated tokens use their issue time. Legacy and custom tokens use the file modification time and may already be expired on upgrade.

Open the [login page](http://127.0.0.1:8080/login) and expand **Get your initial token**. GoRoCE builds read and reset commands using the controller’s `-token-file`, `GOROCE_TOKEN_FILE`, or default path. Relative paths resolve from the service working directory. Visitors can see custom paths, so keep sensitive information out of file names and directories.

| Deployment | Where to retrieve the token |
| --- | --- |
| Local | Run the command as the service account. macOS copies to the clipboard. On Linux, use a private terminal. |
| Remote HTTPS or SSH tunnel | Run on the controller. The default file name uses `serve -port` even when the browser uses a different HTTPS or forwarded port. |
| Container | Run as the service account inside the controller container. Host mount paths may differ. |

If a workstation can read the controller file directly over SSH, add `-login-ssh ops@controller` to `serve`. With this option, **Get your initial token** shows only the workstation SSH command. Enable it only where visitors may see the SSH destination and file path. The option generates a command and grants no SSH privileges. If you lack read access, ask an administrator for a delegated token.

For example, with `-token-file /opt/goroce-lab/device.token -login-ssh ops@controller` and read access for ops, run the following on a Mac workstation and paste the token into the login form.

```sh
ssh ops@controller 'cat /opt/goroce-lab/device.token' | pbcopy
```

Run `./goroce token path -port 8080` from the controller installation directory to locate a default file. For manual lookup or reset of a custom path, supply the same `-token-file` or environment variable as the service.

As the controller service user, run `./goroce token rotate -port 8080` for planned rotation or after expiry, loss or exposure. Both `token recover` and `token reset` are aliases for `token rotate`. You can also check the default token’s status and expiry in the first row of **Settings → Tokens & permissions**. Select **Rotate**, enter the current token, copy the replacement and sign in again. The default token has fixed administrator access and cannot be revoked. For custom paths, replace `-port 8080` with `-token-file PATH`. The command atomically replaces the private file (mode `0600`) and prints only its path. The old token and its sessions stop working on the next request without a restart. Read the new token, sign in again and update clients using the old value.

Administrator token replacement leaves the controller's SSH keys, inventory and separately issued access tokens unchanged.

Unauthenticated page requests redirect to the login page. The API returns `401` for missing or invalid credentials and `403` for insufficient permissions. Device SSH credentials and lab change approval tokens are separate.

Node rescan tokens last 30 days, starting at upgrade for existing nodes. Issue and run a fresh node upgrade script to rotate the token. Expiry leaves scheduled controller scans running. Lab approval tokens also last 30 days. Run `./goroce token rotate -token-file PATH` separately for the `operator` and `reviewer` files in the lab directory.

Only administrators can list, issue, change permissions on, rotate or revoke tokens. Under **Settings → Tokens & permissions**, search by name, ID or permission and filter by active, expired or revoked status. Tables show 10 entries per page by default. The console defaults to 30 days and accepts 1–365 days. Rotation preserves the ID, name and permissions and starts a new term of the same length. The old value and associated sessions expire immediately. Issue a new token for expired or revoked entries. GoRoCE displays the plaintext token once and stores only its digest and management metadata. Revocation takes effect on the next request. When creating or editing a token, **Select all** toggles every delegable permission, including credential downloads. Administrator access stays separate.

| Permission | Allowed actions |
| --- | --- |
| `devices` | Add, edit and delete devices. |
| `credentials` | Manage SSH credentials. Binding and issuing scripts also require `devices`. |
| `credential_export` | Download encrypted archives containing passwords and individual SSH private keys. Grant this separately from `credentials`. |
| `apply` | Apply NIC ECN and PFC settings with the `qos` permission. |
| `scan` | Scan devices. Grant both `devices` and `scan` to scan automatically after enrollment. |
| `network` | Save desired interface, VLAN, and IP address settings. |
| `qos` | Save lossless settings and preview simulated changes. |
| `console` | Open interactive device terminals within the token’s device scope through the controller. |
| `audit` | View audit records, including CLI commands. This permission grants no write access. |

Administrators can manage tokens with the following API calls.

- `GET /api/v1/tokens` lists tokens.
- `POST /api/v1/tokens` issues a token. An example request body is `{"Name":"Operations","Days":30,"Permissions":["scan"]}`.
- `PATCH /api/v1/tokens/{id}` updates permissions. Send the complete `Permissions` array.
- `DELETE /api/v1/tokens/{id}` revokes a token.

Approving, executing, and rolling back lab changes require separate role tokens.

#### Limit a token by permission label or device

1. As administrator, filter **Switches** or **Servers** by environment, select devices and choose **Permission labels**. Enter comma-separated labels to replace the selection’s labels or explicitly clear them. Environment labels stay unchanged.
2. Under **Settings → Tokens & permissions**, create or edit a token. Set **Device scope** to **Selected devices**. Choose permission labels, individual devices or both. Search by environment, device, address or label and check the device count before saving.
3. Selecting `Ops` once grants access to all enrolled switches, routers and servers with that exact label. Selecting server #12 as well includes it even if it lacks the label. Labels work across environments. Use distinct labels or select devices directly to constrain access to one environment.

LLDP and environment changes do not grant access. Scope and label changes take effect on the next request. Queued writes recheck access before execution and open terminals recheck every five seconds. Rotation preserves the scope. Existing global tokens retain their global scope. Legacy tokens keep their original scope. Check the device count before saving them in the editor, as saving applies labels across device types.

For scoped tokens, `devices` allows renaming and deleting existing records. Connection targets and credentials stay fixed. Scans, port configuration, QoS, apply and Console still require their respective permissions. Driver restrictions still apply. Global credentials, audit, lab controls and fabric monitoring are unavailable. Use `scan` for individual diagnostics.

### Device console and CLI audit

Administrators grant **Console** separately under **Settings → Tokens & permissions**. The `console` permission alone opens terminals. Commands run with the remote account’s privileges and bypass configuration previews and task approvals. Grant this permission accordingly.

Select **Console** under **More actions** or on the device detail page. The browser opens a same-origin WebSocket to GoRoCE. The controller looks up the inventory address and opens a separate connection. Use HTTPS / WSS for management access. Local loopback access also works. Pending nodes and OpenSSH aliases without bound credentials are unavailable.

- Joined Linux nodes default to **Controller SSH key**. Select **Connect** to use the enrolled account. The controller checks the pinned host key and keeps its private key on the server. Direct SSH devices default to their bound credential. Both modes also offer a one-time username and password.
- Join adds new controller keys with `restrict,pty` to allow an interactive terminal while keeping forwarding disabled. Pass `--no-pty` to the initial Join script to disable PTY access for the new key. Join preserves existing key options during registration and upgrades. If an older node denies PTY access, ask its administrator to check `PermitTTY`, verify the controller key fingerprint and back up `~/.ssh/authorized_keys` before changing only that key’s `restrict` option to `restrict,pty`.
- When importing an independent SSH public key on Linux, select **Allow Console PTY access on install** to use `restrict,pty`. The default is `restrict`. The command leaves existing entries unchanged. If PTY allocation fails, check the matching key’s options and the server’s `PermitTTY` setting.
- Switches support SSH and Telnet. The registered protocol uses the inventory port. Switching protocols uses port 22 for SSH or 23 for Telnet and leaves collection unchanged. SSH uses the controller’s `known_hosts`. For Telnet, acknowledge the plaintext warning and log in at the prompt on an isolated management network.
- The controller allows 32 concurrent terminals. Connections end after 15 minutes without input or on session expiry. The controller checks for logout, revocation and permission changes every five seconds.

With `audit` or administrator access, filter **Settings → Audit** by **Console / CLI**. Search by `CLI-…` ID, device or command. Each session has one row. Open it to see timestamped commands in submission order, including repeats. A new `console.session` starts at status 202 and is updated on disconnect. Older command and close events are grouped under their opening record. Previously masked text cannot be recovered.

List sessions with `GET /api/v1/operations?group=console`. Pass the numeric audit ID to `GET /api/v1/operations?console=<ID>` for up to 200 commands. If `After` is positive, pass it as `after` for the next page. Check the terminal for execution results. A command audit write failure terminates the connection.

GoRoCE records recognizable submitted lines and discards terminal output. When you recall a command in Bash with the Up arrow or Ctrl+R and press Enter, GoRoCE uses the shell echo to reconstruct the submitted command. It does not record search terms separately. Login and password prompts are skipped. Common sensitive options, lines over 2048 bytes, unfamiliar prompts and ambiguous edits appear as `[redacted]`. Input reconstruction and masking are best effort. Keep passwords and tokens out of command lines.

### Token login and auditing

Sign in with an administrator or access token to return to the page you requested. Tabs in the same browser share a session cookie with `HttpOnly` and `SameSite=Strict`. The browser does not store the plaintext token. The server checks permissions on every request.

Sessions last up to 8 hours. A session ends when the token expires or is revoked, you sign out from the lower-left settings menu, or the service restarts. Use the console only on a trusted local machine. Each port has a distinct session cookie name, but browsers still send cookies to other ports on the same host. Previewing a lab change grants no approval or execution privileges.

### Live performance by environment

With background collection enabled, users with `scan` permission can view scanned hardware in **Live performance** without `-lab-dir`. The monitor reuses cached diagnostic samples. Opening the page creates no extra device connections. Setting `-sync-interval 0` turns off background monitoring of hardware and keeps on-demand diagnostics available.

- **Select an environment.** The port table, menu badge, events and snapshots follow the selector. **All environments** combines results. Unassigned devices are monitored individually and appear in the aggregate. Path analysis excludes links between environments. Moving a device resets its baseline. Historical events retain their original environment IDs. The same `scan` permission covers all environments.
- **Read port rates.** Rates use the byte difference between consecutive samples and the actual elapsed time. Packet-only devices show pkt/s. Duplicate samples are ignored. Missing, stale or reset counters and failed samples show a dash for the affected rates.
- **Compare ECN marks.** HCA RX uses [NVIDIA’s receive counter](https://docs.nvidia.com/networking/display/bfswtroubleshooting/doca-services.pdf#page=326) `np_ecn_marked_roce_packets`. Onyx reports `ECN marked packets` separately for RX and TX. The table shows new marks, marks per second, the share of all packets in that direction including non-RoCE traffic, and the cumulative count. A dash replaces the percentage when the denominator is unavailable. Several ports may observe the same packet. Avoid adding directions or ports together. The NX-OS and SONiC drivers currently lack mark counts.
- **Interpret ECN alerts.** The monitor prefers HCA RX and switch TX, falling back to RX on switches without TX counters. Any new marks in a valid interval trigger L1 (notice), regardless of queue depth or mark share. A second consecutive marked interval raises the level to L2 (warning), and a third to L3 (critical). Idle intervals, gaps and counter resets break the streak. Each incident retains its peak level until three consecutive intervals with traffic in the same direction and no new marks clear it. RX marks can originate upstream.
- **Distinguish other events.** Increases in priority 3 PFC and queue drop counters can trigger events. Ordinary Ethernet pause frames do not count as PFC. ECN settings and CNP counts do not contribute to mark totals.
- **Check port rates.** Open **5 min trend** on a port to see traffic rates and changes in ECN, PFC and queue drops. The controller retains the last five minutes in memory across browser refreshes. Collection starts over after a controller restart. Onyx intervals use the controller time at the start of each counter request. The exact hardware refresh time is unavailable. Onyx polls counters before refreshing port status. RX and TX each allow 5% sampling error. On a 25 Gbps link, measured rates up to and including 26.25 Gbps remain eligible for path inference without clipping. When an interval exceeds 105% of line rate, five-interval snapshots group the affected direction using total bytes and elapsed time before or after the trigger. If both follow-up intervals together still exceed the tolerance and pre-trigger readings are valid, the chart can include the trigger interval in a three-interval mean. Gaps prevent grouping. Unverified rates show a dash. Expand **View original interval rates** to inspect each reading. The pre-trigger mean uses total bytes and actual elapsed time before the trigger. Flagged intervals cannot establish actual throughput and are excluded from peak detection and path inference. New snapshots retain the pre-trigger analysis if a follow-up sample exceeds the tolerance. Older snapshots may have discarded an exit row under the former line-rate check. When valid intervals cover the common window, the controller recomputes the exit mean with 5% tolerance, counting only the covered part of the last interval. Concurrent candidate inputs show overlapping activity and matching rate changes for archived host pairs. These observations cannot confirm the forwarding path.
- **PFC alerts.** Servers and switches share one alert type. Local changes in the trigger interval determine the direction, shown as Receive (RX), Send (TX) or Both (RX/TX). Older alerts show an inferred direction if one frame count matches the nonzero total and the opposite count is zero. Ambiguous records show Unknown direction. An increase in priority 3 TX pause duration between consecutive valid samples triggers an alert. PFC alert subscribers receive one notification per burst. Linux HCAs report `tx_prio3_pause_duration` in microseconds. Onyx uses `show interfaces ethernet counters pfc prio 3` and displays raw changes when the unit is unspecified. Switches also alert on new priority 3 TX frames. NX-OS uses `show interface priority-flow-control detail | json` and SONiC uses `show pfc counters`.
- **Inspect PFC alerts.** Under **Alerts and events**, select **PFC only** and open **PFC details**. The first three intervals end at detection and include the trigger sample. Two more intervals populate as samples arrive. Polling defaults to 2 seconds. Each row shows RX and TX rates over the actual interval and available changes in PFC frames, ECN marks and queue drops. P3 denotes priority 3. RX and TX refer to the local port. Aggregate counts lack direction. Frame counts cannot establish pause duration. A dash indicates missing or reset counters. Older events show only recorded measurements.
- **Query the API.** Get the ID from `GET /api/v1/topology/labels` and URL-encode it, for example `GET /api/v1/performance?environment=label%3AStage`. The same parameter applies to `/api/v1/performance/trend?device=NAME&port=PORT`, `/api/v1/performance/stream` (SSE), `/api/v1/performance/congestion`, `/api/v1/events` and `/api/v1/events/{id}`. Omit it for all environments. Lists return the latest 100 events in scope. An event outside the selected environment returns 404. Older events without an environment appear only in the aggregate.

Open **Live performance** on a server or switch to see every reported interface, its link state and LLDP neighbors. For simulated devices, expand **Interface counters** first. Down interfaces are collapsed by default and return to the main list when their links recover. With `scan` permission, the page polls at the device sampling interval. The first sample sets a baseline. Charts show 5 minutes of receive and transmit rates calculated using the actual sampling interval. Expand **Counters** for individual totals, deltas and trends. A dash indicates a missing or reset counter. Hiding the tab pauses browser polling. Background collection continues. Returning to the tab starts a fresh baseline. Live reads leave the saved scan intact. Users without scan permission see the saved scan only.

Choose **Neighbor** beside a server or switch interface in **Interfaces** or **Live performance**. The same action is available in the HCA layout and after selecting a switch socket. Inspect the reported system name, port and verification status. Matched peers include inventory data, link state, collection time and a link to the remote port. A silent standby interface may show **Reported by peer only**.

**Matching evidence** shows the system name, port and lookup method for each direction. Hostnames are case-insensitive and a trailing dot is ignored. When several servers match a hostname and all have interface inventories, a unique NIC name identifies the server. If the NIC name is also shared, exactly one of those NICs must report the original device and port in reverse. Otherwise the match remains ambiguous. The inventory name is used only for devices without a hostname. **Verified** requires both devices and both ports to agree in reverse without conflicts. Management addresses and interface MAC addresses are shown for reference only.

On a server’s **Overview** tab, **HCA layout** shows each physical port’s traffic rates over the last 5 minutes for users with `scan` permission. Solid blue lines show receive rates (RX) and dashed green lines show transmit rates (TX). Ports on the same card share a vertical scale. Hover for timestamps and rates. Multiport cards also show totals for each direction. A dash replaces the total if any port lacks a valid rate in that direction.

For devices outside the current simulation, **Live performance** on the device page uses the diagnostics API. Users with `scan` permission see interface rates and 5 minutes of history. The first sample sets a baseline. Rates use the counter difference and actual elapsed time. Missing, reset or stale counters show a dash. RDMA interfaces appear first, with priority 3 traffic, PFC, CNP, ECN and retransmissions where reported.

With collection enabled, the **Live performance** menu badge counts ports with unresolved congestion in the selected scope. Each port counts once. Missing samples keep existing alerts open. A positive count appears in red. Hover over the badge to check sample coverage. A dash means the count is unavailable or there are no valid samples and no open alerts.

Expand **Alerts and events** to see the trigger time and port. Red indicates active congestion, green indicates recovery, and gray indicates an unknown state. Hover over a green label to see when recovery was observed. Open incidents still count in the menu during a sampling gap. Choose [Congestion only](http://127.0.0.1:8080/performance?alerts=congestion) to see the last 100 congestion onsets, including resolved alerts. Open a snapshot to review the traffic at the time of the alert. Yellow marks candidate inputs and orange marks the congested exit. ↔ indicates physical cabling, → shows traffic direction, and ⇢ indicates inferred forwarding. Device pages show the open count for that device while the menu follows the selected environment.

New snapshots use three intervals before the trigger and two after, typically six and four seconds respectively. Each rate uses the actual elapsed time on the alert port. Older snapshots retain their original time scale. Counter deltas are prorated by overlap. Physical alerts highlight ECN and time-weighted pre-alert TX and RX. Expand **Trigger rule** for the original sample, totals and plane. Expand **Traffic** for individual intervals. Each candidate lists its source, input port and mean RX. Expand the row for the full path and evidence. Input RX may include traffic to other exits and cannot establish the contribution to this exit. A warning appears when ECN marks increase while the corresponding byte counter stays flat. The actual rate for that interval is uncertain. Missing intervals show a dash. Totals include only observed time.

An initial trace uses the preceding three intervals. It updates once the next two consecutive samples arrive. Batched delivery can delay this update. A counter interruption preserves the initial trace. The alert port appears first, followed by ports in descending order of mean RX, then TX.

For Linux HCAs, compare physical byte totals from `ethtool -S` with RDMA data counters in four-byte units, separately for RX and TX. This comparison applies to standalone ports and the active member of an active-backup bond. Framing overhead can contribute to the gap.

Three consecutive intervals with RDMA traffic and a gap of at least 100 Mbps and 10% of the port total in one direction trigger a possible shared NIC alert. Each direction clears after three consecutive valid intervals below the criteria. Both directions must clear to close the alert. Missing, reset or inconsistent counters break the streak and cannot confirm recovery. ECN alerts are tracked independently.

Inputs must overlap exit activity within the three intervals ending at detection. Compare the trigger interval against the time-weighted mean of the preceding two available intervals. A joint increase gives an input priority. Snapshots list other exits with new marks in the same interval. Do not add per-exit upper bounds for the same input. To account for early throttling, compare input RX at the first pre-alert exit TX peak with RX in the first interval. Check for a joint rise and a joint decline. Compare the peak with the last pre-alert interval and the time-weighted post-alert mean, counting only the stronger joint decline. Missing intervals contribute no evidence.

The snapshot shows up to three candidate paths per switch by default. Their numbers indicate investigation order, not probabilities. Click an evidence label to inspect overlapping activity, competing exits and contribution bounds. Follow the trace through up to six switches, including the alert switch. A branch limit notice means some upstream inputs were left unexplored. Click a path to locate it in the topology. Expand the port table or traffic trend for detailed counters.

Choose **Full screen** in the top right to enlarge a snapshot. Where native full screen is unavailable, the snapshot fills the browser window. Choose **Exit full screen** or press Esc to return with your expanded details intact. Press Esc again to close the snapshot.

The console displays device names in uppercase and preserves interface names, as in `[NODE-001] · enp65s0f0` or `[LEAF-A0] · Eth1/33`. You can paste this label into port search. When adding or editing a device, paste a full label or enter just the suffix. Servers use `NODE-`. For switches, choose `LEAF-`, `SPINE-` or `CORE-`.

Search ports by device, interface, peer, plane, or status. Search the 100 most recent events in the selected scope by device, interface, time, or alert type. Device pages show only matches for that device. Separate keywords with spaces.

With background collection enabled and scan permission, **Traffic trends** shows the selected environment’s aggregate RX and TX rates, peaks and reporting port counts over the last 5, 15 or 60 minutes. The default is 5 minutes. HCA and switch ports appear in separate charts. HCA totals include physical ports on each RDMA card, including bonded members, and exclude ordinary NICs, virtual functions and logical interfaces. Switch totals count traffic at each hop. Hover over the plot or use the arrow keys to inspect a sample.

The controller aggregates the latest valid byte rates every two seconds. Gaps indicate that no port reported a valid rate. The one-hour history starts over when the controller restarts.

On the dashboard, expand **Needs review** to search by device, interface or reason. **View congestion alerts** opens active and historical congestion events in the selected scope. Expand **Devices needing attention** to open devices awaiting enrollment or a successful scan.

**RoCEv2 priorities and congestion feedback** shows the fixed GoRoCE mappings. Follow the blue arrow from A to B for RDMA data and the green arrow back to A for CNPs. Check [Lossless settings](#lossless-settings) for device readings.

![A sends RDMA data on UP 3. After a switch marks congestion, B’s NP sends a CNP on UP 6 and A’s RP slows the affected UP 3 flow.](images/roce-priorities.en.png)

**Device enrollment** shows deployed Spines, Leaves, servers and physical HCAs in the selected environment. Counts use the last successful snapshots and identified switch roles. Pending and unscanned servers are excluded. Each dual-port card counts once and virtual functions are excluded. A plan without enrolled devices shows planned counts.

The dashboard and topology count connected HCAs by server name and card name. Servers show their own cards, Leaves show directly attached cards, and Spines and Cores show distinct cards reachable downstream. Each device counts a card once even if multiple ports or paths lead to it. Several switches can reach the same card, so their counts can overlap. Rail filters leave the device totals unchanged.

In `hca-4096`, each server has eight HCAs with one connected port each. The label reads **8 HCA · 8 ports**. Connecting both ports on all eight cards gives **8 HCA · 16 ports**. The plan only shows connected ports. Check the card model for spare physical ports.

Expand **Expansion estimates** to see spare capacity. Choose one port per card (default) or two on the same Leaf. Spare ports are counted separately on each Leaf, excluding known cabling, unknown states and failed scans. A plan with no enrolled switches uses unallocated planned ports.

The table lists estimates by Spine. Each Spine can accept as many Leaves as its free ports allow after dividing by the uplinks per Leaf and rounding down. The lowest limit applies to the group. Independent groups add capacity. A new Leaf uses the smallest port count in its group, with all ports beyond the uplinks available for HCAs. Total additional HCAs include existing spare capacity. Groups with insufficient data are excluded. Check port speeds, optics and reservations before cabling.

**Switch port usage** uses the last successful scan of each switch in the selected environment, including switches without a plane. Usage is the number of ports with a link up divided by all reported ports. Down ports count as free but may still be cabled. Unknown states appear separately. Switches without port data do not affect the totals. Expand **View by switch** to compare usage, check for failed scans and open a switch’s ports. In a planned fabric with no enrolled switches, the panel uses planned cabling.

Search by name or management IP beside **View by switch** to open the matching rows. For planned switches, combine a role and a plane with a space, such as `Spine Z1-PA`. The match count updates while port totals and usage stay scoped to the entire environment. Clear the search to return to the first page of the full list.

The overview includes unassigned devices and additional verified LLDP links. **Ports by plane** and **Ports used by fabric links** cover links assigned to planes. Each uplink uses two switch ports. Filter the ranking by plane and select a switch to inspect its cabling. For traffic rates, open **Live performance**.

Choose an environment next to the GoRoCE logo. The dashboard, server list, switch list and topology retain the selection. Choose **All environments** to reset it. The selector moves to the toolbar in full screen and keeps the last selection on exit. Live performance and the congestion badge follow the selected environment.

With device management permission, select **Add environment** in the dropdown, enter a unique name of up to 48 characters and save. The new environment becomes active and is prefilled on new device forms. It persists even when empty. Use the pencil in the dropdown to edit the entire group. Save a blank name to remove the environment and restore automatic grouping for its members.

Assign the same environment label to servers and switches before cabling, either in the device form or by selecting multiple devices and choosing **Environment label**. A blank label enables automatic grouping. Unlabelled devices inherit a single neighboring environment. Multiple neighboring labels require review.

In both 2D and 3D, an amber clock marks a device with no links. Hover to see the reason or select the device to open **Device details**. Rail and plane filters hide unwired devices. Choose **Reset** to show them again.

The diagram for verified LLDP links outside the plan places servers (NODE) in a separate layer to the right of the switches in vertical view and below them in horizontal view. Each switch shows its uplinks and downlinks on one card. Select a port to see its neighbor or a device to see all its links.

The physical link table counts each connection once. Expand **Raw LLDP reports** to see reports by direction. A link advertised by both ends has two reports. **LLDP check** compares hostnames and both port names in each direction. **Fabric links** shows whether that link belongs to the active topology. A verified link can be outside the plan. Search by device label, hostname, address, port or match status. The **Needs review** table supports searches by device, address, port, card or reason. Each search covers all pages and requires every space-separated term to match.

Administrators and users with `audit` permission can open **Settings → Audit** and filter by time range, operation category, success or failure, token name, and device name. Select a row to view its ID, local and UTC timestamps, actor, source IP, channel, action code, target and HTTP result. Search by IP or channel (web, cli, api, node). The controller records the direct peer IP, usually 127.0.0.1 through an SSH tunnel. Channel labels are informational. Older entries show “Not recorded”. Closing the details preserves the filters and current page.

The audit log covers sign-in and sign-out, token changes, device enrollment and scans, registration, network and lossless settings updates, and simulated changes. It excludes authorization headers, tokens, full request bodies, and device credentials. GoRoCE stores records in local SQLite starting when this version is enabled. Earlier lab change history remains available on the simulation page.

- Sign in with a bearer token using `POST /api/v1/session`. Send the returned `Session` value as `Authorization: Session <session-credential>`. Check your identity with `GET /api/v1/session` and sign out with `DELETE /api/v1/session`.
- `GET /api/v1/operations` returns the latest 25 records by default. Set `limit` to a page size of 1–25. Pass the returned `Before` value as `before` to retrieve older entries. Supported filters are `group`, `result`, `q`, and `since`. The `since` filter takes an inclusive Unix timestamp in seconds.

### Search and LLDP discovery

Open **Devices** in the sidebar. Below the page title, select **Switches** or **Servers**. In **Traffic · 5 min**, the solid line shows receive rates and the dashed line shows transmit rates. Hover over a chart to see the reporting port count and peak rates.

The switch and server lists search enrolled devices together with the planned inventory or discovered links. Search by name, management address, interface, or peer. Use spaces between keywords. Exact name matches appear first. Filtering clears selections that no longer match. Clear the search to restore the full list.

The Chinese interface uses **接线发现** for LLDP discovery. In either language, select a device's neighbor count to open **Interfaces**. Each physical port shows its peer device and port, with bond members listed separately. Select a peer to open its details and highlight the corresponding interface. Unenrolled neighbors appear as names only.

### Docker integration lab

- [Eight-rail, dual-plane lab on 167](../tests/lab/128x8.md) with 128 servers, eight HCAs per server and 36 switches including two Spines per plane. The [planning console](https://192.168.236.167:8083/topology) now serves the three HCA examples. Run the lab separately. Enrollment and verification run on port 18083 on the controller host.
- [Local enrollment on port 8080, LLDP topology discovery, and bonding checklist](deployment-checklist.md)
- [Deployment and acceptance tests](../tests/lab/README.md) for 32 servers, 16 FakeNOS switches, and a dedicated lab database

For initial enrollment of legacy emulators, temporarily start the controller with `-allow-legacy-ssh`. Run `goroce enroll -port 18082 -file devices.json -scan` to enroll and scan devices through the local API. If a name already exists with a different target, the command stops and retains earlier successful enrollments. Lab fault injection and repair require the explicit `-lab-dir` flag.

## Roadmap

[TODO · Planning and deployment](TODO.md)

## Device specifications and utilization

The server **Overview** and **Interfaces** show one network management service. NetworkManager takes precedence when running. Otherwise, an active network.service is shown. LLDP (lldpd) and the lossless service appear separately. **Lossless settings** shows the same service status. The node reports `roce-checker.service` and its timer, falling back to `goroce.service` only when the checker is absent. If a service shows **Not sampled**, rescan the server. When both lossless services are absent, select **Install service**. Neither RDMA hardware nor a saved policy is required. **Install** and **Install only** enable the service with an empty configuration and leave NICs unchanged. To apply an available policy immediately and restore it at boot, review the affected PFs, drain traffic and choose **Install and apply**. Check the result in **Tasks**. Installation requires a bound SSH identity, root or non-interactive sudo on the node, and the devices, scan, qos and apply permissions in GoRoCE.

On network.service hosts, open **Interfaces** to compare existing dual-port ifcfg bond profiles with live links. **Import as target** loads one bond and its named VLANs into the editor. Review the draft before saving. This does not change files or restart networking. An empty primary allows automatic selection. The active port can change without changing the boot configuration.

The switch and server lists show total, used, and free capacity from the latest scan. Select a device name to open its overview. Select a switch port to see its link state and LLDP peer.

GoRoCE identifies distinct server cards by physical card ID, PCI slot, or RDMA device. A card counts as used if any port is up and free if all ports are down. Unknown states appear separately. A down link may still be physically connected.

Rescan a Linux server to see its logical CPU count, short-term CPU utilization, system memory, and capacity and mount points for writable local filesystems. GoRoCE uses `MemAvailable` for available memory, counts each filesystem once, and includes reserved blocks in free disk space. Linux collection requires Python 3 on the target. Older simulated nodes marked as examples use sample hardware data.

Use `serverdefaults` in a plan to set default server specifications, or supply a host's `spec` to replace the defaults. The fields are `cpus`, `memorygib`, `diskgib`, and `hcas`. Planned usage comes from the cabling data. A dash (—) indicates missing total capacity. See the [32-server example](../examples/lab-32x16.yaml).

The [automated test scenarios and instructions](../tests/README.md) cover dual-HCA servers, eight-HCA multi-rail fabrics, LACP, active-backup bonding, topology display, monitoring, and alerts.

## Tasks

Open **Tasks** at the top of the dashboard to follow hardware port changes, lossless settings and bond operations. You can leave the page after confirmation. The controller reads back the configuration after applying it. Only **Verified** indicates a match. If a task fails or is interrupted, inspect the error and read the device before retrying.

## Switch ports

Search across all server or switch interface pages by name, local interface description, MAC, LLDP neighbor, or a displayed VLAN or IP address. Space-separated terms must all match. Matching collapsed NICs expand automatically. Filtering deselects excluded switch ports. **Select page** selects matches on the current page only.

The MAC column shows the local interface address from a full scan. A dash means the device did not provide an address. Learned addresses and LLDP peer addresses are excluded.

Under **Switches → Interfaces**, open **…** on a port to select LLDP, LACP or VLAN. Select the star to pin one action to all port rows in this browser. Select it again to unpin. For multiple ports, select the rows and use the toolbar. Each setting opens in its own dialog. **Save target** requires `network`. Clearing a target removes just that setting from the controller and leaves the device unchanged.

The port list shows VLAN and LLDP settings from the latest full scan. It refreshes every five minutes by default or after a manual scan. If LLDP is disabled globally, all ports show **Off**. Unverified fields show **—**. Verified changes appear immediately after confirmation.

Onyx MSN2010, Cisco Nexus 93180YC-FX3, Maipu NSS5820, Huawei S5720S and H3C Comware 7 switches support live VLAN, LLDP and LACP reads with `scan` permission. Each dialog reads the selected ports before enabling edits. Use **Retry read** after a failure. Matching, editable values prefill the form. When the ports differ, the form stays blank and shows each port’s settings. Saved targets appear separately. Choose **Use target** to reuse a shared target. Users with only local editing permission see a notice that live reads are unavailable.

H3C, Huawei, Maipu and Cisco trunks support a separate PVID. Leave it blank to preserve it or enter 1 to reset it. Include the custom PVID in the allowed list and reset it before switching to Access mode. Hybrid ports show tagged VLANs, untagged VLANs and the PVID. VLAN settings are read-only on Hybrid ports, routed ports and aggregation members.

The MSR36-40 router, WX2510H wireless controller and NetworkOS E550 are read-only. The router offers only the LLDP port dialog. E550 Access ports also show additional allowed VLANs when present.

On writable switches, **Save and preview** for LLDP, LACP and VLAN also requires `network`, `apply` and switch configuration privileges. Review the differences and exact commands before confirming. Cancelling leaves the target saved. The controller checks for changes again before writing and verifies each selected port afterward.

- **LLDP** can enable both directions. If global LLDP is off, the preview includes the command to enable it. Other ports may start sending or receiving LLDP according to their existing configuration. Confirmation enables global LLDP first, configures the selected ports and verifies both levels. Scan again to refresh neighbors. Off disables LLDP on the selected ports and preserves the global setting.
- **VLAN** accepts a single Access VLAN or a Trunk list such as `120,130-135`, from 1 to 4094. Create the VLANs first. Use **Add** or **Remove** to edit the list, or reset the port to Access VLAN 1. The list replaces the entire trunk allow list. Drain traffic and keep independent management access. Huawei supports converting default Hybrid ports to Access or Trunk. Custom Hybrid settings require manual review.
- **LACP** supports Active, Passive and Off. Huawei S5720S-28P-SI-AC uses `mode lacp` on Eth-Trunk and requires default member VLAN settings. Use a supported group number and consistent VLAN and mode settings. Removing a member preserves the logical aggregate. Manual and routed groups are protected. Simulated groups require at least two members.
  - For Huawei, H3C, Onyx, NX-OS and Maipu, select a mode and choose **Move member VLANs and PVID to the aggregate**. All ports must be down, unaggregated and share identical VLAN settings. New groups receive the VLAN settings first. Existing groups must already match. Review the platform-specific member resets. NX-OS keeps matching VLANs during the join. Successful reconciliation clears the selected physical VLAN targets. Removing members leaves VLANs on the group.
  - If global LACP is disabled on Onyx, **Also enable LACP switch-wide** can start negotiation on other groups. The default changes membership only.
  - These options apply only to the current preview and confirmation. They are never saved as port targets.

Commands affect the running configuration. If interrupted, some changes may have taken effect. Read the ports again before retrying. Persist verified changes separately on the device.

For supported FakeNOS ports on plane A, review the proposed change under **Live performance**. Execution and rollback require separate lab authorization and drain confirmation.

## Network interfaces, VLANs, and IP addresses

Open **Interfaces** on a server's details page to inspect physical ports, HCAs, and bond members. Add settings to a physical network interface or a bond master. Leave the VLAN blank for untagged traffic or enter a VLAN ID from 1 to 4094. A parent interface can have multiple entries with distinct VLANs. Each entry has its own administrative state, MTU, and comma-separated list of IPv4 or IPv6 addresses in CIDR notation.

After entering a VLAN ID, specify a VLAN device name (`VLANDevice`) such as `ipsan-0`, or leave it blank to use `parent.VLAN_ID`, for example `bond1-roce.852`. Choose a unique name on the server using 1–15 ASCII letters, digits, underscores, dots or hyphens. The first character cannot be a dot or hyphen. Supply a shorter name if the default exceeds the limit. Omit this field for untagged interfaces. Saving updates the target only. Applying a bond uses the target names for its VLAN interfaces.

The Linux inventory driver and updated managed nodes use `ip -j -d address show` to read the current network configuration. The console indicates when no data is available.

GoRoCE saves desired settings in local SQLite and leaves device configuration unchanged. It checks for duplicate IP addresses within each plan and separately across enrolled servers. The check covers saved settings only and treats all VRFs as a single address space.

Use `GET` and `PUT` on the appropriate endpoint.

- Enrolled server — `/api/v1/network?id=5&name=node-001`
- Planned server — `/api/v1/network?plan=dual-plane-2048-8rail&name=node-001`

To save changes, use a session or token with `network` permission. Send the last `Revision` you read and the complete `Links` array. Set `VLAN` to `0` for untagged traffic. Set `MTU` to `0` or `Up` to `null` to preserve the corresponding setting. Send an empty array to clear the desired configuration. A stale revision or an address conflict with another server returns `409` and leaves the previous record intact.

## Lossless settings

Server lossless settings apply to RoCE physical functions (PFs), including bond members. You can use untagged traffic and assign IP addresses directly to a PF or bond. Saving and applying the policy requires no network target or VLAN. Applying it skips VFs and preserves VLANs and IP addresses. Explicitly applying a saved priority 3 policy to an authenticated Linux inventory node checks mlx5 NICs, configures DSCP trust, ECN, CNP DSCP 48, ToS 106 and optional PFC, then verifies readback. Drain traffic before applying. Hardware validation is pending.

Open **Lossless settings** on a switch or server's details page to review the fixed RDMA priority and configure ECN and optional PFC. Compare each interface's LLDP peer and observed settings with the saved configuration.

With `scan` permission, **Lossless settings** on a managed or Linux inventory node shows cached priority 3 NP, RP and PFC. Click **Reload** to read the node before applying changes. The page shows the read time and saved target separately. Check the per-interface readings for mixed or missing values. Reading settings leaves the saved target and device configuration unchanged.

**The GoRoCE specification defines fixed DSCP mappings for RDMA and CNP.** RDMA uses DSCP 26 → UP 3 and CNP uses DSCP 48 → UP 6. Both NIC roles, NP and RP, use the priority of the data flow they control. PFC is separate.

For an RDMA flow from A to B, follow the [congestion feedback sequence](https://docs.nvidia.com/nvidia-winof-2-documentation-v24-1.pdf#page=51) below. The roles reverse for traffic from B to A.

| Step | User priority | Action |
|---|---|---|
| RDMA data (A → B) | DSCP 26 → UP 3 | A sends data with a target CMA default ToS of 106. A congested switch can set the ECN field to CE. |
| Notification point (NP) at B | UP 3, `roce_np/enable/3` | The receiver detects the CE mark and sends feedback to the original sender. |
| Congestion notification packet (CNP, B → A) | DSCP 48 → UP 6 | The separate priority lets switches queue feedback separately from congested data. |
| Reaction point (RP) at A | UP 3, `roce_rp/enable/3` | The sender processes the CNP and slows the affected RDMA flow. |

Check trust, CMA ToS, CNP DSCP and both mappings for each PF before checking the NP and RP controls. If a switch reports CE marks, compare **NP sent** at B with **RP handled** at A in **Live performance**. A dash indicates missing data.

Confirming a server change that enables NP, RP or PFC sets DSCP trust on each PF and maps 26 to UP 3 and 48 to UP 6 with [mlnx_qos](https://docs.nvidia.com/networking/display/MLNXOFEDv23040533/quality-of-service-qos.pdf#page=10). Enabling NP or RP sets CNP DSCP 48 and CMA ToS 106. Other DSCP mappings and the NP/RP controls for priority 6 remain unchanged. Verify switch classification and queue mappings separately.

**Servers.** All RoCE interfaces on a node share notification point (NP) and reaction point (RP) settings, including RDMA ports in a bond. The Linux inventory driver attempts to read the [MLNX_EN ECN sysfs controls](https://docs.nvidia.com/networking/display/mlnxenv23102131201lts/ethernet-network.pdf#page=58) and the priority 3 state from [dcb pfc](https://man7.org/linux/man-pages/man8/dcb-pfc.8.html).

**Maipu NSS5820-54XQFP(V1).** Select `maipu-nss5820-54xqfp`. Diagnostics sample at intervals of at least five seconds. PFC and ECN checks are read-only. A blank PFC table means unknown. Global ECN disable implies marking is off on all ports.

**Cisco Nexus 93180YC-FX3.** Select `cisco-93180yc-fx3` for standalone NX-OS. The console reads PFC for CoS 3 and the output queuing policy for QoS group 3. Verify ingress classification separately.

**Equivalent commands.** Choose device readback, current form or verification commands, then select a port or all ports. Editing switches the preview to the current form. Onyx uses observed TC mappings. Check NX-OS policy bindings before merging commands. SONiC shows CONFIG_DB fragments. Plans and FakeNOS use NX-OS examples. Copying does not execute commands or save a target. With `scan`, select **Verification commands → Run verification commands** to see each command and its output. Selecting a port narrows per-port commands. Global queries still return full tables.

**Kmax limits.** Expand **Parameter details** under ECN to check the Kmax limit. Onyx reloads request the [CLI range](https://docs.nvidia.com/onyx-eth-v3-10-4504-um.pdf#page=494) in configuration mode without submitting the partial command. The result identifies the sampled port and TC. NX-OS shows guide references for recognized models and releases. SONiC scans read total MMU capacity from STATE_DB when available. An unknown port limit is labelled explicitly. Total capacity does not guarantee space in one queue.

**Onyx port changes.** Bind SSH credentials with switch configuration access. The controller requires `scan`, `qos` and `apply`. Save or load the priority 3 target, then choose **Preview and apply switch port settings**. Check every change, including ECN removal on unselected ports. Drain traffic before confirming. The controller rechecks the target and port state before applying changes, then verifies them. Changes affect running configuration only. Read the switch again after interruptions because some changes may have taken effect. PFC mode affects every priority on a port. Global PFC settings are preserved. The controller never forces interactive confirmations. Onyx omits marking probability, which remains a local target.

**Onyx.** With `scan` permission, the tab shows cached priority 3 settings. Click **Reload** to read the switch. ECN and PFC have independent selections based on observed ports. The port table shows trust mode, TC, thresholds and PFC admin and operational states. Relative thresholds retain their percent units. Onyx may report equal thresholds and omit probability. Local targets still require Kmin below Kmax and an explicit probability. **Load saved target** restores the local configuration in the form.

**Switch scan alerts.** Manual and background scans compare priority 3 readings against saved per-port targets on Onyx, NX-OS and SONiC. The switch list shows the affected port count. Expand **Scan alert** on a switch to see the observed and target values. Select **Lossless settings only** in the event history to review changes and clearances. Identical scans do not repeat alerts. Failed scans and missing readings retain confirmed differences. The comparison skips unmanaged PFC ports and the local-only marking probability on Onyx.

**Switches.** Configure ECN marking, Kmin and Kmax in KiB, and marking probability (1–100%) for the switch. Select RDMA/ECN ports at the fixed UP 3. Choose PFC ports and priority independently. The desired configuration disables ECN marking on ports excluded from RDMA/ECN and preserves existing PFC settings on ports excluded from PFC. Copying the current RDMA port selection to PFC is a one-time action. You can edit either selection independently afterward.

The SONiC driver attempts to read each port's PFC mask and the green WRED curve for queue 3 from the [QoS tables](https://github.com/sonic-net/sonic-buildimage/blob/master/files/build_templates/qos_config.j2). Missing or unsupported values and thresholds that cannot be expressed exactly in KiB appear as unknown.

**PFC.** By default, GoRoCE preserves the current configuration. Explicitly enable or disable PFC to set a target for the selected priority. The console displays configuration state and PFC frame counters separately.

**API.** Saving settings requires a session or token with `qos` permission. Each device has one set of settings and one revision. GoRoCE stores plans and enrolled devices separately. Saving settings does not change hardware.

Use the same endpoint for `GET` and `PUT`, for example `/api/v1/qos?id=5&name=node-001`. For `PUT`, follow these rules.

- Send the last `Revision` you read, the device-wide `RDMAPriority`, and the `QoS` object. If an older client omits `RDMAPriority`, GoRoCE preserves its existing value. Legacy profiles with another priority must be saved explicitly with priority 3 before applying.
- For switches, include the `EnabledPorts` array. An empty array disables RDMA/ECN on all ports in the saved configuration.
- When explicitly setting `QoS.PFC`, include `PFCPriority` (0–7) and a nonempty `PFCPorts` array. Omit `QoS.PFC` to preserve the device's existing PFC configuration.
- Concurrent updates that conflict return `409`. If legacy per-port settings differ, review and save the device-wide settings again.

**Lab changes.** Only [simulated ports in plane A](../tests/lab/README.md) with a complete configuration baseline support change generation. Execution requires separate approval and confirmation that traffic has been drained. Older nodes can store desired settings. GoRoCE skips execution when it cannot read the current configuration.
