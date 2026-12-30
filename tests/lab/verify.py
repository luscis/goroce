"""Exercise only the isolated Docker lab via the authenticated HTTP API."""

import json, os, time, urllib.request, urllib.error
from pathlib import Path

base = "http://127.0.0.1:18082/api/v1/"


def get(path):
    token = Path(os.environ.get("GOROCE_TOKEN_FILE", "device.token")).read_text().strip()
    req = urllib.request.Request(base + path, headers={"Authorization": "Bearer " + token})
    with urllib.request.urlopen(req, timeout=4) as response:
        return json.load(response)


def call(action, role="operator", code=200, **fields):
    token = Path(role).read_text().strip() if role else ""
    headers = {
        "Authorization": "Bearer " + token,
        "X-GoRoCE": "local",
        "Content-Type": "application/json",
    }
    req = urllib.request.Request(
        base + "lab", json.dumps(dict(Action=action, **fields)).encode(), headers
    )
    try:
        with urllib.request.urlopen(req, timeout=4) as res:
            assert code == res.status
            return json.load(res)
    except urllib.error.HTTPError as e:
        if code != e.code:
            raise RuntimeError(e.read())


def wait(status, timeout=8):
    start = time.monotonic()
    while time.monotonic() - start < timeout:
        for x in get("performance")[device["Name"]]:
            if x["Port"] == device["Port"] and x["Status"] == status:
                return x
        time.sleep(0.08)
    raise RuntimeError(status)


def inject(fault):
    call("inject", Fault=fault, **device)


def change(undo):
    c = call("plan", **device)
    assert c["Before"] == 0 and c["After"] == 3
    idx = c["ID"]
    call("approve", code=403, ID=idx)
    call("apply", code=409, ID=idx, Drained=True)
    call("approve", "reviewer", ID=idx)
    call("apply", code=409, ID=idx)
    result = call("apply", ID=idx, Drained=True, Disconnect=undo)
    assert result["State"] == "applied" and result["Writes"] == 1, result
    assert call("apply", ID=idx, Drained=True)["Writes"] == 0
    assert call("plan", **device)["State"] == "no-op"
    if undo:
        assert call("rollback", ID=idx, Drained=True)["State"] == "rolled-back"
        assert call("rollback", ID=idx, Drained=True)["Writes"] == 0
    print(result, flush=True)


def verify_lacp(devices, metrics):
    snapshots = {d["Name"]: d["Snapshot"] for d in devices}
    node = snapshots["node-004"]
    leaf = snapshots["leaf-a0"]
    members = [n for n in node["Interfaces"] if n["Bond"] == "bond0"]
    assert len(members) == 2
    assert {n["Card"] for n in members} == {"0000:41:00"}
    assert {n["PCI"] for n in members} == {"0000:41:00.0", "0000:41:00.1"}
    assert all(n["BondMode"] == "802.3ad" and n["MemberState"] == "active"
               for n in members)
    assert {n["Card"] for n in node["Interfaces"]} == {"0000:41:00", "0000:81:00"}
    assert [(n["Interface"], n["VLAN"], n["Addresses"]) for n in node["Networks"]] == [
        ("bond0", 120, ["10.120.0.4/24"]), ("enp129s0f0", 121, ["10.121.0.4/24"])]
    for fn, port in enumerate(("Eth1/4", "Eth1/9")):
        dev = f"enp65s0f{fn}"
        assert any(n["Name"] == dev and n["PCI"].endswith(f".{fn}") for n in members)
        assert dict(Local=dev, Remote="leaf-a0", Port=port) in node["Neighbors"]
        assert dict(Local=port, Remote="node-004", Port=dev) in leaf["Neighbors"]
        for name, local, peer, remote in (
            ("node-004", dev, "leaf-a0", port),
            ("leaf-a0", port, "node-004", dev),
        ):
            rows = [r for r in metrics[name] if r["Port"] == local]
            assert len(rows) == 1 and rows[0]["Valid"]
            assert (rows[0]["Peer"], rows[0]["Remote"]) == (peer, remote)


if __name__ == "__main__":
    devices = get("devices")
    assert len(devices) == 48 and all(d["Snapshot"] for d in devices)
    snap = get("performance")

    def queues_b(data):
        return {
            (x["Name"], x["Port"]): x["Queue"]
            for rows in data.values()
            for x in rows
            if x["Plane"] == "B"
        }

    before = queues_b(snap)
    assert len(before) == 128
    call("plan", code=409, Name="leaf-b0", Port="Eth1/1")
    assert sum(map(len, snap.values())) == 258
    verify_lacp(devices, snap)
    assert all(
        x["Expected"] == x["Peer"] + " " + x["Remote"] for v in snap.values() for x in v
    )
    call("plan", "", 401)
    for device in [
        dict(Name="leaf-a0", Port="Eth1/1"),
        dict(Name="node-001", Port="enp65s0f0"),
    ]:
        inject("drift")
        print("before", wait("DSCP 26 队列漂移"), flush=True)
        change(True)
        change(False)
        print("after", wait("正常"), flush=True)
    for scenario, status in [
        ("miscable", "接线不符"),
        ("pfc_frames", "PFC 事件"),
        ("queue_drops", "无损队列丢弃"),
        ("congestion", "持续拥塞"),
        ("offline", "未知"),
    ]:
        start = time.monotonic()
        inject(scenario)
        row = wait(status)
        print(
            scenario,
            status,
            round(time.monotonic() - start, 3),
            row["Valid"],
            flush=True,
        )
        if scenario in ("miscable", "offline"):
            call("plan", code=409, **device)
        inject("normal")
        wait("正常")
    after = get("performance")
    assert queues_b(after) == before
    assert all(
        x["Valid"] and x["Status"] == "正常" for rows in after.values() for x in rows
    )
    print("audit", len(get("audit")), "events", len(get("events")))
