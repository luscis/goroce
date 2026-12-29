# The controller supplies only the fixed inventory program and "sample" requests.
# Keep collecting between requests. A slow controller cannot grow this buffer.
import collections
import json
import select
import sys
import time

samples = collections.deque(maxlen=3)
due = time.monotonic()
last_request = due
pending = False
first = True
while time.monotonic() - last_request < 60:
    if select.select([sys.stdin], [], [], max(0, due - time.monotonic()))[0]:
        if pending or sys.stdin.readline() != "sample\n":
            break
        pending = True
        last_request = time.monotonic()
    if time.monotonic() >= due:
        state = {"interfaces_only": True, "batch_mode": True}
        exec(collector, state)
        end = time.monotonic()
        samples.append((end, state["snapshot"]))
        state.clear()
        due += 1
        if due <= end:
            # Never manufacture catch-up samples after a slow collector.
            due = end + 1
    if pending and (first or len(samples) == 3) and samples:
        now = time.monotonic()
        print(json.dumps([dict(AgeUS=int((now-at)*1000000), Snapshot=s)
                          for at, s in samples]))
        print("__GOROCE_END__0", flush=True)
        samples.clear()
        pending = first = False
