// Run with playwright-core on the client. The SSH process keeps lab keys on the Docker host.
const { chromium } = require("playwright-core"),
  { spawn } = require("node:child_process"),
  { once } = require("node:events");
(async () => {
  const browser = await chromium.launch({ channel: "chrome", headless: true });
  const names = ["node-001", "node-002", "leaf-a0", "leaf-a1"];
  const host = process.env.LAB_HOST;
  if (!host) throw Error("LAB_HOST required");
  const ssh = spawn(
    "ssh",
    [
      "-T",
      host,
      `cd /opt/goroce-lab && python3 -u -c 'from verify import call
import sys
for f in sys.stdin:
 for n in ["node-001","node-002","leaf-a0","leaf-a1"]:
  call("inject",Name=n,Port="enp65s0f0" if n.startswith("node") else "Eth1/1",Fault=f.strip())
 print("done")'`,
    ],
    { stdio: ["pipe", "pipe", "inherit"] },
  );
  async function inject(f) {
    const response = once(ssh.stdout, "data");
    ssh.stdin.write(f + "\n");
    await response;
  }
  try {
    const p = await browser.newPage();
    p.setDefaultTimeout(8500);
    const file = process.env.GOROCE_TOKEN_FILE;
    if (!file) throw Error("GOROCE_TOKEN_FILE required for the controller session");
    await p.goto("http://127.0.0.1:8082/performance");
    await p.fill("#token", require("node:fs").readFileSync(file, "utf8").trim());
    await p.click("#loginForm [type=submit]");
    // Both the original lab and the dual-port LACP lab must be fully sampled.
    await p.locator("#health").filter({ hasText: /\b(256|258) \/ \1\b/ }).waitFor();
    await inject("normal");
    for (const [fault, msg] of [
      ["queue_drops", "无损队列丢弃"],
      ["congestion", "持续拥塞"],
    ]) {
      const times = [];
      for (let i = 0; i < 5; i++) {
        await p.waitForFunction(
          () => !document.querySelector("#notices").innerText,
        );
        await p.waitForTimeout(100 + Math.random() * 900);
        const t = Date.now();
        await inject(fault);
        await Promise.all(
          names.map(async (n) => {
            await p
              .locator("#notices>div")
              .filter({ hasText: new RegExp("^" + n) })
              .filter({ hasText: msg })
              .waitFor();
            times.push(Date.now() - t);
          }),
        );
        console.log(fault, times.slice(-4));
        if (fault === "congestion") await inject("normal");
      }
      console.log(fault, "P95 ms", times.sort((a, b) => a - b)[18]);
    }
  } finally {
    await inject("normal");
    ssh.stdin.end();
    await browser.close();
  }
})();
