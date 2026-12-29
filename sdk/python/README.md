# GoRoCE Python SDK

Use Python 3.9 or newer. From the repository root or an extracted Linux
release, install into a virtual environment with `python3 -m pip install ./sdk/python`.
For an offline checkout, set `PYTHONPATH=$PWD/sdk/python` instead. The client
uses only the standard library at runtime.

```python
from goroce import Client, APIError

client = Client("https://controller.example:8082",
                token_file="operator.token", ca_file="ca.pem")
print(client.list_devices())
print(client.list_operations(query={"limit": 10}))
```

Use a private token file (mode 0600), or pass `token=` or `session=`.
With no arguments, the client reads `GOROCE_URL` and `GOROCE_TOKEN_FILE`
(or `GOROCE_TOKEN`). The default origin is `http://127.0.0.1:8080`.
Use HTTPS for remote controllers. The default socket timeout is 60 seconds.

Run `goroce api list` to see every operation or `help(Client)` in Python.
Replace hyphens with underscores, pass path arguments first and the JSON
body second when required. Query parameters are keyword-only.
For example, `client.check_device_qos(51, {"Revision": 3})` runs the switch
readback commands for device 51 if its current revision is 3.

Responses are decoded JSON, `None` for an empty response, or `bytes` for
`issue_join_scripts` and `download_node`. Treat downloaded scripts as secrets.
`stream_performance` yields JSON frames. Close the iterator when stopping early.

```python
from contextlib import closing

with closing(client.stream_performance()) as frames:
    print(next(frames))
```

HTTP errors raise `APIError` with `status`, `message` and an optional
`host_key` review. Verify the fingerprint independently before confirming
a new SSH host. The library never confirms a key, follows redirects or
retries a mutation automatically. Network and TLS exceptions propagate.
