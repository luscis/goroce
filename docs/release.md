# GoRoCE Linux release

Choose the archive for the controller CPU. Use `amd64` for x86_64 and
`arm64` for aarch64. Both archives contain Linux Join binaries for both CPUs.

## Start a controller

Run these commands in the extracted directory. Replace the example IP and
certificate paths with your management address and TLS files. The certificate
must include the management IP in its subject alternative names.

```sh
sha256sum -c SHA256SUMS
./goroce version
./goroce serve -discover -db direct.db -node-bin-dir ./node-binaries \
  -https-addr 10.20.0.10:8082 -tls-cert /path/server.crt -tls-key /path/server.key
```

Open `https://10.20.0.10:8082/login` using your address. The console and
Join share this port. In **Servers → Issue scripts**, check that both
`amd64` and `arm64` appear before issuing a script. Transfer each script to
its assigned node and run it with Python 3 as the collection user.

## CLI and Python SDK

Run `./goroce api list` for the operation catalog and `./goroce help api` for
connection options. Install the bundled SDK with `python3 -m pip install
./sdk/python` in a virtual environment or set `PYTHONPATH=$PWD/sdk/python`.
See [the client guide](sdk/python/README.md) for authentication and examples.

## Upgrade an existing controller

Keep the database, controller key, credentials and existing service options.
Install the controller and its complete `node-binaries` directory together.
Set `-node-bin-dir` to the absolute installed directory in the service unit.
Restart the service to reload the binaries. Omitting this option on Linux
limits downloads to the controller's own architecture.

## Upgrade managed nodes

After restarting the controller, select the managed nodes under **Servers**
and choose **Download upgrade script**. Each script is single-use and expires
in one hour. Run the new file as the original SSH collection user on its node.

```sh
python3 ./NODE.py
```

Add `--install-lldpd` to install and enable LLDP. The controller checks the
registered SSH host key before serving the binary. An upgrade preserves the
node ID, SSH authorization and plans, and triggers a new scan.
