// Invoked by TestFabricScenarios against a throwaway loopback HTTP server.
const { chromium } = require("playwright-core");
const assert = require("node:assert/strict");
const [base, scenario, n, p] = process.argv.slice(2);
const cards = Number(n),
  ports = Number(p);

(async () => {
  if (!base) {
    // Share one browser process across the isolated Go subtests.
    const { execFile } = require("node:child_process");
    const server = await chromium.launchServer({
      channel: process.env.CHROME_CHANNEL || "chrome",
      host: "127.0.0.1",
    });
    try {
      const cmd = execFile(
        "go",
        [
          "test",
          "-v",
          "-count=1",
          "-run",
          "^Test(FabricScenarios|CongestionTraceLocations|EnvironmentMonitor|SinglePodLab|LabVLANPaths|HCAEnvironments|AIExamples|GoRoCEDeviceRouting|ServerDeviceScope)$",
          "./internal/controller",
        ],
        {
          cwd: require("node:path").resolve(__dirname, ".."),
          env: { ...process.env, GOROCE_TEST_BROWSER_WS: server.wsEndpoint() },
        },
      );
      cmd.stdout.pipe(process.stdout);
      cmd.stderr.pipe(process.stderr);
      const [code] = await require("node:events").once(cmd, "close");
      process.exitCode = code ?? 1;
    } finally {
      await server.close();
    }
    return;
  }
  assert(new URL(base).hostname === "127.0.0.1" && process.env.SCENARIO_TOKEN);
  const browser = await chromium.connect(process.env.GOROCE_TEST_BROWSER_WS, {
    timeout: 5000,
  });
  try {
    const page = await browser.newPage({
      baseURL: base,
      viewport: { width: 1366, height: 900 },
    });
    page.setDefaultTimeout(6000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    page.on("dialog", async (dialog) => {
      errors.push("Unexpected browser dialog: " + dialog.type());
      await dialog.dismiss();
    });
    page.on("response", (r) => {
      if (r.status() >= 400) errors.push(r.url() + " " + r.status());
    });
    const loc = (s) => page.locator(s);
    const decision = loc("dialog.actionDialog[open]");
    const accept = decision.locator("[data-accept]");
    const go = async (url) => {
      await page.goto(url, { waitUntil: "domcontentloaded" });
    };
    const viewURL = "**/api/v1/navigation";
    const mockView = (modify, options) => page.route(viewURL, async route => {
      const json = await (await route.fetch()).json();
      modify(json);
      await route.fulfill({json});
    }, options);
    async function signIn() {
      await loc("#loginForm").waitFor();
      assert.equal(await loc("#navigation").count(), 0);
      if (scenario === "dual") {
        const brand = loc('header img[src="/goroce.svg#login"]');
        const left = await brand.boundingBox();
        const right = await loc("#loginForm").boundingBox();
        assert(left.x + left.width <= right.x, "login form should be on the right");
        const art = await browser.newPage({ baseURL: base });
        try {
          await art.goto("/goroce.svg#login");
          const playback = await art.evaluate(() => {
            const animations = document.getAnimations();
            animations.forEach(a => a.pause());
            const frames = [0, 2300, 5000, 7300, 10000].map(time => {
              animations.forEach(a => { a.currentTime = time; });
              return Array.from(document.querySelectorAll("#core > *"), layer => {
                const { x, y } = layer.getBoundingClientRect();
                return { x, y };
              });
            });
            const end = Math.max(...animations.map(a => a.effect.getComputedTiming().endTime));
            return { frames, end };
          });
          const [start, open, closed, reopened, finish] = playback.frames;
          const [lower, center, upper] = open;
          assert(upper.x < center.x && upper.y < start[2].y);
          assert(lower.x > center.x && lower.y > start[0].y);
          assert.deepEqual(center, start[1]);
          assert.deepEqual(reopened, open);
          assert.deepEqual(closed, start);
          assert.deepEqual(finish, start);
          assert.equal(playback.end, 10000);
          await art.emulateMedia({ reducedMotion: "reduce" });
          assert.equal(await art.evaluate(() => document.getAnimations().length), 0);
        } finally {
          await art.close();
        }
        const help = loc("details").first();
        await help.locator("summary").click();
        const mac = await page.evaluate(
          () => /^Mac/.test(navigator.platform) && navigator.maxTouchPoints < 2,
        );
        assert.deepEqual(await help.locator("code").allTextContents(), [
          "ssh ops@lab 'cat /opt/lab/device.token'" + (mac ? " | pbcopy" : ""),
        ]);
        assert.doesNotMatch(await help.innerText(), /终端将显示令牌明文|The terminal will display the token/);
        assert(!(await page.content()).includes(process.env.SCENARIO_TOKEN));
      }
      await page.fill("#token", process.env.SCENARIO_TOKEN);
      await page.click("#loginForm [type=submit]");
      await loc("#navigation").waitFor();
      assert.equal(await loc('#startup, img[src^="/goroce"]').count(), 0);
      assert(await page.evaluate(() => document.documentElement.classList.contains("signedIn")));
      assert.equal(
        await page.evaluate(() => document.cookie.includes("goroce_session")),
        false,
      );
    }
    if (scenario === "device-routing") {
      page.setDefaultTimeout(15000);
      const showcase = n === "showcase";
      const panel = loc("#deviceRouting");
      const open = async device => {
        if (device) await page.selectOption("#device", device);
        await page.click("#openDeviceRouting");
        await panel.waitFor();
      };
      const tab = label => panel.getByRole("button", {name:label}).click();
      const search = text => panel.getByRole("searchbox").fill(text);
      const rows = panel.locator("tbody tr");
      for (const version of showcase ? [1,2,3] : [Number(n.at(-1))]) {
        const host = version === 3, paired = version === 1;
        const prefix = showcase ? "g"+version+"-" : "";
        const scope = showcase ? "&environment=plan%3Ahca-examples%2Fcore-"+prefix+"a01" : "";
        await go("/topology?view=3d&device=node-"+prefix+"001"+scope);
        if (!showcase || paired) await signIn();
        if (host && showcase) assert.match(await loc("#environment").innerText(), /Per-Node BGP/);
        if (host && !showcase) assert.match(await page.title(), /GoRoCE3 Per-Node BGP/);
        await open();
        assert.equal(await loc("#cardDrill").isVisible(), host);
        if (showcase) assert.ok((await loc("#environment").innerText()).includes("CE"+version));
        const pool = showcase ? [0,166,160,168][version] : 160;
        assert.ok((await rows.first().innerText()).includes("10."+pool+".0.40/25"));
        await tab("业务路由 · 4096");
        await search("node-"+prefix+"129 A-R0");
        assert.equal(await rows.count(),1);
        if (host) {
          assert.match(await rows.innerText(),/eBGP.*enp17s0f0.*65101 65011 65000 65021 65229 4200000129/);
          await tab("BGP 会话 · 16");
          assert.match(await rows.first().innerText(),/4200000001.*65101.*启用.*\/32/);
        } else {
          assert.match(await rows.innerText(),/代理 ARP.*enp17s0f0/);
          await tab("BGP 会话 · 0");
          assert.match(await panel.innerText(),/Node 不建立 BGP 会话/);
        }
        await page.keyboard.press("Escape");
        await open("leaf-"+prefix+"a101");
        assert.match(await rows.first().innerText(),/SVI/);
        assert.match(await panel.innerText(),host ? /Per-Node BGP/ : /代理 ARP 02:47:/);
        await tab("业务路由 · 256");
        if (host) assert.match(await rows.first().innerText(),/eBGP.*\.0\.40 .*4200000001/);
        await search("node-"+prefix+"129");
        const path = (paired ? "65000 65001" : "65000")+" 65021 65229"+(host ? " 4200000129" : "");
        assert.match(await rows.innerText(),new RegExp("ECMP × 32.*65011 "+path,"s"));
        await rows.locator("summary").click();
        assert.ok((await rows.innerText()).includes("spine-"+prefix+"a132"));
        await tab(host ? "BGP 会话 · 64" : "BGP 会话 · 32");
        assert.match(await rows.first().innerText(),host ? /65101.*4200000001.*启用/ : /65101.*65011/);
        await tab("关闭");
        await page.click("#flatView");
        await open("spine-"+prefix+"a101");
        await tab("BGP 会话 · 64");
        await search("core-"+prefix+"a01 A-R0");
        assert.match(await rows.innerText(),/3000.*65011.*65000/);
        await tab("业务路由 · 2048");
        await panel.locator("select").selectOption("A-R0");
        await search("node-"+prefix+"129");
        assert.match(await rows.innerText(),new RegExp("ECMP × 4.*"+path,"s"));
        await tab("关闭");
        await page.click("#full");
        await open("core-"+prefix+(paired ? "a05" : "a01"));
        await tab("BGP 会话 · 512");
        if (paired) {
          await search("10.165.0.0");
          assert.match(await rows.innerText(),/10\.165\.0\.1.*65001.*10\.165\.0\.0.*65000/);
        } else {
          await search("spine-"+prefix+"a201 A-R0");
          assert.match(await rows.innerText(),/65000.*65021/);
        }
        await tab("业务路由 · 2048");
        await search("node-"+prefix+"001 A-R0");
        assert.match(await rows.innerText(),/ECMP × 32.*65011 65101/s);
        await tab("关闭");
        await page.click("#full");
        if (host) {
          await page.click("#reset");
          assert.match(await loc("#cardDrill").innerText(),/整卡故障时两口同时失效/);
          await page.click("#vlanCrossPod");
          const routes = loc("#hostRoutes");
          const heading = loc("#railNetworks > summary #hostRouteTitle");
          await heading.filter({hasText:"Per-Node BGP · 业务路由与撤路 · 8/8"}).waitFor();
          assert.match(await heading.getAttribute("title"),/Per-Node BGP.*8\/8/);
          assert.doesNotMatch(await routes.innerText(),/ARP/);
          await page.selectOption("#vlanOutage",'neighbor:["node-'+prefix+'129","enp17s0f0"]');
          await routes.getByText("B 接管").first().waitFor();
          assert.match(await routes.innerText(),/会话中断 · 撤销 \/32/);
          const drill = loc("#cardDrill"), status = drill.getByRole("status");
          const fail = key => drill.locator('[data-fault="'+key+'"]').click();
          const endpointTable = async (label,term,count) => {
            await page.getByRole("button",{name:label,exact:true}).click();
            assert.equal(await panel.getByRole("searchbox").inputValue(),term);
            assert.ok(await panel.getByRole("button",{name:"业务路由 · "+count,exact:true}).isVisible());
          };
          const src = "node-"+prefix+"001";
          const dst = "node-"+prefix+"129";
          const ip = showcase ? "10.194.4.1/32" : "10.192.4.1/32";
          await status.filter({hasText:"B 口 enp17s0f1 接管"}).waitFor();
          assert.equal(await drill.locator("select").inputValue(),JSON.stringify([dst,"hca-0"]));
          for (const [side,other,port] of [["B","A",0],["A","B",1]]) {
            await fail(side);
            await status.filter({hasText:other+" 口 enp17s0f"+port+" 接管"}).waitFor();
            assert.ok((await status.innerText()).includes(ip+" 不变"));
            assert.match(await status.innerText(),/RDMA QP 不保证自动迁移/);
            assert.match(await loc("#pathPreview").innerText(),/8\/8.*15/s);
            assert.equal(await routes.locator("tbody tr").first().locator("td").last().innerText(),other+" 接管");
            assert.ok((await routes.locator("tbody tr").first().innerText()).includes("源端下一跳 10."+pool+"."+(port ? 32 : 0)+".1"));
            const change = loc("#vlanFailover tbody tr");
            assert.equal(await change.count(),2);
            assert.ok((await change.first().innerText()).includes(ip));
            assert.ok((await change.first().innerText()).includes(other+" · 10."+pool+"."+(port ? 32 : 0)+".1 · enp17s0f"+port));
            await endpointTable("源端路由表",dst,4095);
            await search(ip);
            assert.equal(await rows.count(),1);
            assert.ok((await rows.innerText()).includes(other+"-R0"));
            await tab("已撤销 · 1");
            assert.ok((await rows.innerText()).includes(side+"-R0"));
            await tab("关闭");
          }
          await endpointTable("目标路由表",src,3841);
          await search(src+" R0");
          assert.equal(await rows.count(),1);
          assert.match(await rows.innerText(),/B-R0.*\.96\.1 · enp17s0f1/);
          await tab("BGP 会话 · 16");
          await search("中断");
          assert.equal(await rows.count(),1);
          await tab("关闭");
          await fail("card");
          await status.filter({hasText:"不能自动跨卡切换"}).waitFor();
          assert.match(await heading.innerText(),/7\/8/);
          assert.equal(await loc("#vlanOutage").inputValue(),'card:["'+dst+'","hca-0"]');
          assert.match(await loc("#pathPreview").innerText(),/7\/8.*14/s);
          assert.match(await routes.locator("tbody tr").first().innerText(),/无可用路径/);
          assert.match(await loc("#vlanFailover").innerText(),/业务 \/32 不可达/);
          await endpointTable("源端路由表",dst,4094);
          await search(ip);
          assert.equal(await rows.count(),0);
          await tab("已撤销 · 2");
          assert.equal(await rows.count(),2);
          await tab("关闭");
          await fail("clear");
          await status.filter({hasText:"双侧可达"}).waitFor();
          assert.match(await loc("#pathPreview").innerText(),/8\/8.*16/s);
          const fabric = loc("#fabricDrill"), result = fabric.getByRole("status");
          const cut = side => fabric.locator('[data-egress="'+side+'"]').click();
          const uplinks = "uplinks:leaf-"+prefix+"a201";
          await fabric.locator("select").selectOption(uplinks);
          await result.filter({hasText:"R0 撤销"}).waitFor();
          await endpointTable("源端路由表",dst,4064);
          await tab("已撤销 · 32");
          assert.equal(await rows.count(),1);
          await tab("关闭");
          assert.equal(await loc("#vlanOutage").inputValue(),uplinks);
          assert.match(await routes.locator("tbody tr").first().innerText(),/接入会话保留.*B 接管/s);
          await loc("#fabricWithdrawals summary").click();
          assert.ok((await loc("#fabricWithdrawals").innerText()).includes(ip));
          assert.match(await loc("#fabricWithdrawals").innerText(),/Spine → Core → .*Spine → leaf-.*a101 → node-.*001 删除下一跳/);
          assert.match(await loc("#pathPreview").innerText(),/8\/8.*15/s);
          assert.ok(await loc("#detail .fabricCut").count());
          await page.selectOption("#vlanTo","node-"+prefix+"161");
          await result.filter({hasText:"未受影响"}).waitFor();
          assert.equal(await loc("#fabricWithdrawals").count(),0);
          assert.equal(await fabric.locator("select").inputValue(),uplinks);
          assert.match(await loc("#pathPreview").innerText(),/8\/8.*16/s);
          await page.click("#vlanCrossPod");
          await page.click("#coreView");
          assert.ok(await loc("#detail .fabricCut").count());
          for (const side of ["A","B"]) {
            await cut(side);
            await result.filter({hasText:"全部轨道 撤销"}).waitFor();
            assert.equal(await routes.locator("tbody tr").filter({hasText:side==="A"?"B 接管":"A 接管"}).count(),8);
            assert.equal(await loc("#detail .routeLink.route"+side).count(),0);
            assert.match(await loc("#podBudget").innerText(),/20\.48 Tb/);
            assert.match(await loc("#pathPreview").innerText(),/8\/8.*8 条示例路径/s);
          }
          await cut("AB");
          await result.filter({hasText:"8/8 条轨道不可达"}).waitFor();
          assert.match(await heading.innerText(),/0\/8/);
          await endpointTable("源端路由表",dst,2048);
          assert.equal(await rows.count(),0);
          assert.match(await panel.innerText(),/匹配的路由已全部撤销/);
          await tab("关闭");
          assert.equal(await loc("#fabricWithdrawals p").count(),2);
          assert.match(await loc("#pathPreview").innerText(),/0\/8.*0 条示例路径/s);
          assert.equal(await loc("#detail .routeLink").count(),0);
          assert.equal(await loc("#podBudget tbody tr").filter({hasText:"缺口"}).count(),2);
          await page.selectOption("#vlanTo","node-"+prefix+"033");
          await result.filter({hasText:"未受影响"}).waitFor();
          await cut("");
          assert.equal(await loc("#detail .fabricCut").count(),0);
          await page.click("#vlanCrossPod");
          await page.selectOption("#vlanOutage","spine-"+prefix+"a101");
          await open("leaf-"+prefix+"a101");
          await tab("业务路由 · 256");
          await search(dst+" A-R0");
          assert.match(await rows.innerText(),/ECMP × 31/);
          await tab("关闭");
          await page.selectOption("#vlanOutage","");
          const sameLeaf = "node-"+prefix+"024";
          await page.selectOption("#vlanTo",sameLeaf);
          await page.selectOption("#vlanOutage",'port:["'+sameLeaf+'","enp17s0f0"]');
          await routes.getByText("B 接管").first().waitFor();
          const prefix24 = showcase ? "10.194.0.185/32" : "10.192.0.185/32";
          const r0 = loc("#vlanFailover tbody tr").first();
          assert.ok((await r0.innerText()).includes(prefix24));
          assert.ok((await r0.innerText()).includes("B · 10."+pool+".32.1 · enp17s0f1"));
          const findRoute = loc("#hostRouteSearch");
          const mainRows = routes.locator(".tableScroll").first().locator("tbody tr:visible");
          await findRoute.fill("R0 B 接管");
          assert.equal(await mainRows.count(),1);
          assert.match(await heading.innerText(),/8\/8/);
          await findRoute.fill(prefix24);
          assert.equal(await mainRows.count(),1);
          assert.equal(await loc("#vlanFailover tbody tr:visible").count(),1);
          await findRoute.fill("R7 ENP241S0F1");
          assert.equal(await mainRows.count(),1);
          assert.equal(await loc("#vlanPaths tbody tr:visible").count(),1);
          await findRoute.fill("no-such-rail");
          assert.match(await routes.innerText(),/没有匹配的记录/);
          await findRoute.fill("10."+pool+".32.63");
          assert.equal(await mainRows.count(),1);
          await findRoute.fill("R0");
          await endpointTable("源端路由表",sameLeaf,4095);
          await search(prefix24);
          assert.equal(await rows.count(),1);
          assert.match(await rows.innerText(),/B-R0.*\.32\.1 · enp17s0f1/);
          await tab("关闭");
          await fail("clear");
          await status.filter({hasText:"双侧可达"}).waitFor();
          assert.equal(await findRoute.inputValue(),"R0");
          await findRoute.fill("");
          assert.equal(await mainRows.count(),8);
          assert.equal(await loc("#vlanPaths tbody tr:visible").count(),10);
          await endpointTable("源端路由表",sameLeaf,4096);
          await search(prefix24);
          assert.equal(await rows.count(),2);
          await tab("关闭");
          await page.click("#vlanCrossPod");
          await drill.locator("select").selectOption(JSON.stringify(["node-"+prefix+"001","hca-1"]));
          await fail("A");
          await status.filter({hasText:"B 口 enp49s0f1 接管"}).waitFor();
          assert.match(await routes.locator("tbody tr").nth(1).innerText(),/B 接管/);
          await page.selectOption("#plane",{label:"Z1-PA"});
          assert.equal(await drill.locator("select").isVisible(),false);
          assert.doesNotMatch(await status.innerText(),/接管/);
        }

        // Compare both ends of every session against the exported plan.
        const actual = await page.evaluate(name => {
          const fabric = goRoCEFabric(goRoCEPods(name), () => true);
          return [...fabric.devices.values(),...fabric.nodes.values()].flatMap(d => d.links.map(s =>
            [(s.plane || d.sw.Plane)+"-R"+s.rail,d.sw?.Name || d.name,d.asn,s.ip,s.peer.sw?.Name || s.peer.name,
              s.peer.asn,s.next,s.mask || 31,s.tag,s.port,s.remote,s.bfd ? "enabled" : "",s.prefix || ""].join(",")));
        }, "core-"+prefix+"a01");
        const csv = require("node:path").join(p,"goroce"+version+"-bgp.csv");
        const expected = require("node:fs").readFileSync(csv,"utf8").trim().split(/\r?\n/).slice(1)
          .flatMap(line => {
            const [vrf,a,as,ip,b,bs,next,mask,tag,x,y,,bfd,allowed] = line.split(",");
            return [[vrf,a,as,ip,b,bs,next,mask,tag,x,y,bfd,allowed],
              [vrf,b,bs,next,a,as,ip,mask,tag,y,x,bfd,allowed]].map(r=>r.join(","));
          });
        assert.equal(actual.length,2*[0,10240,8192,12288][version]);
        actual.sort();
        expected.sort();
        assert.equal(actual.length,expected.length);
        actual.forEach((row,i) => assert.equal(row,expected[i]));
      }
      if (showcase) {
        await go("/topology?view=3d&device=core-ha-a01&environment=plan%3Ahca-examples%2Fcore-ha-a01");
        await loc("#openDeviceRouting").waitFor();
        assert.equal(await loc("#device").inputValue(),"core-g2-a01");
        await go("/servers?environment=plan%3Ahca-examples%2Fcore-g3-a01");
        await page.fill("#deviceSearch","node-g3-001 10.168.0.40/25");
        const server = loc(".planned tbody tr:visible").filter({hasText:/NODE-G3-001/i});
        const cables = server.locator("td:nth-last-child(-n+2) details");
        await cables.first().locator("summary").waitFor();
        assert.deepEqual(await cables.locator("summary").allInnerTexts(),["8 条接线","8 条接线"]);
        assert.equal(await server.locator("td details[open]").count(),0);
        await cables.first().locator("summary").click();
        assert.match(await cables.first().innerText(),/VLAN 3201 · 10\.168\.0\.40\/25 · 10\.194\.0\.1\/32/);
        assert.equal(await cables.last().getAttribute("open"),null);
        await cables.first().locator("summary").click();
        assert.equal(await cables.first().getAttribute("open"),null);
      }
      assert.deepEqual(errors, []);
      return;
    }
    if (["rail-only", "roft", "hpn", "dual-pod-ha"].includes(scenario)) {
      page.setDefaultTimeout(20000);
      await go("/topology?view=3d");
      await signIn();
      const rows = loc("#vlanPaths tbody tr");
      const planes = ["roft","rail-only"].includes(scenario) ? 1 : 2;
      if (scenario === "dual-pod-ha") {
        await loc("#vlanTo").waitFor();
        assert.equal(await loc("#vlanFrom").inputValue(), "node-001");
        assert.equal(await loc("#vlanTo").inputValue(), "node-001");
        assert.equal(await loc("#detail .routeLink").count(), 0);
        await page.selectOption("#vlanTo", "node-002");
        assert.match(await loc("#pathPreview").innerText(), /node-001 → node-002/);
        assert.ok(await loc("#detail .routeLink").count());
      }
      await rows.first().waitFor();
      assert.equal(await rows.count(), cards * planes);
      assert.equal(await rows.filter({hasText:"同 Leaf"}).count(), cards * planes);
      if (scenario === "rail-only") {
        await page.selectOption("#vlanTo", "node-064");
        assert.equal(await rows.filter({hasText:"同 Leaf"}).count(), cards);
        assert.match(await rows.last().innerText(), /10\.164\.7\.64/);
        await page.selectOption("#vlanOutage", "leaf-01");
        assert.equal(await rows.filter({hasText:"无可用规划路径"}).count(), 1);
        assert.match(await loc("#vlanReachability").innerText(), /7\/8/);
        assert.deepEqual(errors, []);
        return;
      }
      if (scenario === "dual-pod-ha") {
        const options = id => loc(id+" option").allTextContents().then(names => names.slice(1));
        assert.deepEqual(await options("#rail"),[1,2].flatMap(i=>Array.from({length:8},(_,r)=>`Z${i}-R${r}`)));
        assert.deepEqual(await options("#plane"),["Z1-PA","Z1-PB","Z2-PA","Z2-PB"]);
        const spineOrder = await loc("#detail a[data-role=spine]").evaluateAll(nodes =>
          nodes.sort((a,b) => a.getBoundingClientRect().left-b.getBoundingClientRect().left)
            .map(n => n.textContent.match(/Z\d+-P[AB]/)?.[0]));
        assert.deepEqual(spineOrder,["Z1-PA","Z1-PB","Z2-PA","Z2-PB"]);
        const checkRail = async () => {
          assert.match(await loc("#pathPreview").innerText(), /Z2-R0 · node-257 → node-258/);
          assert.equal(await loc("#detail [data-route-role=source]").count(),1);
          assert.equal(await loc("#detail [data-route-role=target]").count(),1);
          for (const side of ["A","B"]) assert.equal(await loc("#detail .routeLink.route"+side).count(),2);
          assert.match(await loc("#detail").textContent(),/Z2-R0/);
          assert.doesNotMatch(await loc("#detail").textContent(),/Z1-|leaf-[ab]101|spine-[ab]101/);
        };
        await page.selectOption("#rail", {label:"Z2-R0"});
        await checkRail();
        await page.click("#flatView");
        await checkRail();
        await page.selectOption("#rail",{label:"Z1-R0"});
        assert.match(await loc("#pathPreview").innerText(), /Z1-R0 · node-001 → node-002/);
        await page.selectOption("#rail",{label:"Z2-R0"});
        await checkRail();
        await page.click("#coreView");
        await checkRail();
        assert.equal(await loc("#vlanFrom option").count(),256);
        assert.equal(await loc("#vlanFrom").inputValue(),"node-257");
        assert.equal(await loc("#plane").inputValue(),"");
        assert.equal(await loc("#device option[value='leaf-a101']").count(),0);
        await page.selectOption("#plane", {label:"Z2-PA"});
        assert.equal(await loc("#detail .routeLink.routeB").count(),0);
        assert.equal(await loc("#detail .routeLink.routeA").count(),2);
        assert.equal(await rows.count(),1);
        assert.match(await rows.first().innerText(), /R0 · Z2-PA/);
        assert.equal(await loc("#detail [data-role=core]").count(),4);
        await page.click("#flatView");
        assert.doesNotMatch(await loc("#detail").textContent(),/leaf-[ab]101|spine-[ab]101/);
        await page.click("#coreView");
        await page.selectOption("#rail","");
        assert.equal(await rows.count(),8);
        assert.equal(await loc("#plane option:checked").innerText(),"Z2-PA");
        await page.selectOption("#rail",{label:"Z1-R0"});
        assert.equal(await loc("#plane").inputValue(),"");
        assert.equal(await loc("#vlanFrom").inputValue(),"node-001");
      } else await page.selectOption("#rail", "0");
      assert.equal(await rows.count(), planes);
      await page.selectOption("#vlanTo", "node-033");
      assert.equal(await rows.filter({hasText:"32 台共同 Spine"}).count(), planes);
      assert.match(await rows.first().innerText(), /10\.160\.0\.40/);
      assert.match(await rows.first().innerText(), /10\.160\.0\.168/);
      await page.selectOption("#vlanOutage", "spine-a101");
      assert.match(await rows.first().innerText(), /31 台共同 Spine/);
      await page.selectOption("#vlanOutage", "leaf-a101");
      assert.equal(await rows.filter({hasText:"无可用规划路径"}).count(), 1);
      const summary = loc("#vlanReachability");
      if (planes === 2) {
        assert.match(await summary.innerText(), /1\/1.*1\/2/);
        assert.match(await rows.last().innerText(), /32 台共同 Spine/);
        assert.match(await rows.last().innerText(), /10\.160\.32\.40/);
        await page.selectOption("#vlanOutage", "plane:B");
        assert.match(await rows.first().innerText(), /32 台共同 Spine/);
        assert.match(await rows.last().innerText(), /无可用规划路径/);
      } else {
        assert.match(await summary.innerText(), /0\/1.*0\/1/);
      }
      if (planes === 2) {
        const routes = loc("#hostRoutes");
        await page.selectOption("#vlanOutage", "");
        await routes.getByText("双侧可达").first().waitFor();
        const prefix = await routes.locator("tbody tr td").nth(1).textContent();
        await page.selectOption("#vlanOutage", 'neighbor:["node-033","enp17s0f0"]');
        await routes.getByText("B 接管").first().waitFor();
        assert.match(await routes.innerText(), /清除邻居.*撤销/);
        assert.equal(await routes.locator("tbody tr td").nth(1).textContent(),prefix);
        assert.match(await summary.innerText(), /1\/1.*2\/2/);
        await page.selectOption("#vlanOutage", 'card:["node-033","hca-0"]');
        await routes.getByText("无可用路径").first().waitFor();
        await page.selectOption("#vlanOutage", "");
        await routes.getByText("双侧可达").first().waitFor();
      }
      if (scenario === "dual-pod-ha") {
        await page.selectOption("#rail","");
        const localPlanes = await loc("#vlanOutage option[data-pod]").allTextContents();
        for (const name of localPlanes) assert.ok((await loc("#planeLegend").innerText()).includes(name));
        assert.deepEqual(localPlanes, ["Z1-PA", "Z1-PB", "Z2-PA", "Z2-PB"]);
        await page.selectOption("#vlanOutage", "plane:pod-02:A");
        await loc("#hostRoutes").getByText("双侧可达").first().waitFor();
        assert.match(await rows.first().innerText(), /32 台共同 Spine/);
        await page.selectOption("#vlanTo", "node-257");
        await loc("#hostRoutes").getByText("B 接管").first().waitFor();
        assert.match(await rows.first().innerText(), /Z1-PA ↔ Z2-PA/);
        assert.match(await rows.first().innerText(), /无可用规划路径/);
        assert.match(await loc("#hostRoutes").innerText(), /leaf-a201/);
        await page.selectOption("#vlanOutage", "core-a01");
        const a = await rows.first().innerText(), b = await rows.nth(1).innerText();
        assert.match(await loc("#pathPreview").innerText(), /node-001 → node-257/);
        assert.ok(await loc("#detail .routeLink.uplink").count());
        assert.equal(await loc("#detail [data-route-role=source]").count(),1);
        assert.equal(await loc("#detail [data-route-role=target]").count(),1);
        assert.equal(await loc("#detail [data-route-role=offline]").count(),1);
        await page.click("#flatView");
        assert.ok(await loc("#detail .routeLink.uplink").count());
        await page.click("#coreView");
        await page.fill("#podShare","40");
        assert.equal(await loc("#pathPreview .pathLoad[data-over=true]").count(),2);
        assert.ok(await loc("#detail.overA.overB .routeLink").count());
        await page.fill("#podShare","10");
        assert.equal(await loc("#pathPreview .pathLoad[data-over=true]").count(),0);
        assert.equal((a.match(/1024 种 Spine 组合/g)||[]).length, 3);
        assert.equal((b.match(/1024 种 Spine 组合/g)||[]).length, 4);
        assert.doesNotMatch(a, /core-b|core-a01|core-a05/);
        assert.match(a, /core-a02.*core-a06.*× 32/i);
        assert.equal(await loc("#detail [data-role=core][data-route-role=via]").count(),14);
        assert.doesNotMatch(b, /core-a/);
        const budget = loc("#podBudget tbody tr");
        assert.match(await budget.first().innerText(), /400G.*38\.4 Tb.*20\.48 Tb.*17\.92 Tb/);
        assert.match(await budget.last().innerText(), /51\.2 Tb/);
        await page.fill("#podSkew", "2");
        assert.match(await budget.first().innerText(), /缺口 1\.28 Tb/);
        await page.fill("#podSkew", "1");
        await page.selectOption("#vlanOutage", "plane:A");
        assert.match(await budget.last().innerText(), /51\.2 Tb.*40\.96 Tb.*10\.24 Tb/);
        await page.fill("#podShare", "15");
        assert.match(await budget.last().innerText(), /缺口 10\.24 Tb/);
        await page.selectOption("#vlanOutage", 'port:["node-001","enp17s0f0"]');
        assert.match(await loc("#vlanFailover").innerText(), /备用端口 B.*10\.160\.32\.40.*10\.160\.96\.40/);
        await page.selectOption("#vlanOutage", 'card:["node-257","hca-0"]');
        assert.match(await loc("#vlanFailover").innerText(), /无同轨备用路径/);
        assert.match(await summary.innerText(), /7\/8.*14\/16/);
        await page.selectOption("#vlanTo", "node-033");
        assert.equal(await loc("#vlanOutage").inputValue(), "");
        assert.equal(await loc("#podBudget").isVisible(), false);
        await page.click("#vlanCrossPod");
        assert.equal(await loc("#vlanTo").inputValue(), "node-257");
        assert.match(await loc("#pathPreview").innerText(), /node-001 → node-257/);
        await page.click("#clearPreview");
        assert.equal(await loc("#detail .routeLink").count(),0);
        assert.match(await budget.first().innerText(), /51\.2 Tb/);
        await go("/");
        await loc(".accessNumbers small").first().waitFor();
        assert.deepEqual(await loc(".inventoryOverview .row a b").allTextContents(), ["512","400"]);
        assert.deepEqual(await loc(".accessNumbers strong").allTextContents(), ["16","128","256","512","4096"]);
        assert.deepEqual(await loc(".accessNumbers small").allTextContents(), [
          "每台覆盖 2048 张 HCA", "每台覆盖 2048 张 HCA", "每台直连 32 张 HCA", "每台 8 张 HCA", "8192 个接入口 · 每卡接 2 口",
        ]);
      }
      assert.deepEqual(errors, []);
      return;
    }
    if (scenario === "permission-labels") {
      await go("/servers");
      await signIn();
      for (const clearing of [false, true, false]) {
        await page.check('[data-select="2"]');
        await page.check('[data-select="3"]');
        await page.click("#tagPermissions");
        const clear = loc("#permissionEditor [name=clear]");
        assert(await clear.evaluate(input => {
          const box = input.getBoundingClientRect();
          const caption = input.nextElementSibling.getBoundingClientRect();
          return box.width === 16 && box.right < caption.left &&
            Math.abs(box.top + box.height / 2 - caption.top - caption.height / 2) < 2;
        }));
        assert.equal(await loc('#permissionChoices option[value="switch-only"]').count(),1);
        const field = loc("#permissionEditor [name=labels]");
        if (clearing) {
          await loc("#permissionEditor .clearLabels span").click();
          assert(await clear.isChecked());
          assert(await field.isDisabled());
        } else await field.fill("ops，server-only");
        await page.click("#permissionEditor [type=submit]");
        await loc("#permissionEditor").waitFor({state:"hidden"});
        await loc("#tagPermissions:disabled").waitFor();
        assert.equal(await loc("#assets .devicePermissions").count(), clearing ? 0 : 2);
      }
      await page.click("#settings");
      await page.click("#openAccess");
      await page.click("#newKey");
      await page.fill("#keyEditor [name=Name]","shared-ops");
      await page.check("#keyEditor [value=scan]");
      await page.check("#keyEditor [value=devices]");
      const scope = loc('#keyEditor [name=scope]');
      assert.equal(await scope.locator("option").count(),2);
      await scope.selectOption("limited");
      assert.equal(await loc("#deviceScope [name=device]").count(),4);
      for (const label of ["ops","switch-only","server-only"])
        assert.equal(await loc(`#deviceScope [name=label][value="${label}"]`).count(),1);
      await page.check('#deviceScope [name=label][value=ops]');
      assert.match(await loc("#deviceScope [role=status]").innerText(), /3 台/);
      await page.click("#keyEditor [type=submit]");
      const issued = await page.inputValue("#issuedToken");
      await page.click("#doneKey");
      const row = loc("#keyRows tbody tr").filter({hasText:"shared-ops"});
      assert.match(await row.innerText(),/\bops\b/);
      await row.locator("[data-grant]").click();
      assert.equal(await scope.inputValue(),"limited");
      assert(await loc('#deviceScope [name=label][value=ops]').isChecked());
      const scoped = await browser.newPage({baseURL:base});
      try {
        scoped.setDefaultTimeout(6000);
        await scoped.goto("/servers");
        await scoped.fill("#token",issued);
        await scoped.click("#loginForm [type=submit]");
        await scoped.locator('[data-select="2"]').waitFor();
        assert.equal(await scoped.locator("[data-select]").count(),2);
        assert.equal(await scoped.locator("#tagPermissions").count(),0);
        await scoped.goto("/switches");
        await scoped.locator('[data-select="1"]').waitFor();
        assert.equal(await scoped.locator("[data-select]").count(),1);
        assert.equal(await scoped.locator("#tagPermissions").count(),0);
        await scoped.goto("/servers?id=2&tab=planning");
        await scoped.locator(".nodePlan").waitFor();
        assert.equal(await scoped.locator("#newPlanPort").count(),0);
      } finally {
        await scoped.close();
      }
      assert.deepEqual(errors, []);
      return;
    }
    if (scenario === "hca-examples") {
      await go("/?environment=plan:hca-examples/core-01");
      await signIn();
      for (const [group,servers,switches,core] of [
        ["core-01",512,194,true],["leaf-a51201",256,48,false],
        ["leaf-a204801",256,96,false],["",1024,338,true],
      ]) {
        const id = group ? "plan:hca-examples/"+group : "";
        if (group !== "core-01") {
          await page.click("#environment");
          await loc('[data-env-id="'+id+'"]').click();
        }
        await loc('#environment[value="'+id+'"]').waitFor();
        await loc(".inventoryOverview").waitFor();
        assert.deepEqual(await loc(".inventoryOverview .row a b").allTextContents(), [String(servers),String(switches)]);
        assert.doesNotMatch(await loc(".inventoryOverview").innerText(), /暂无接入设备|已采集/);
        assert.equal((await loc(".accessNumbers").innerText()).includes("规划 Core"),core);
        assert.equal((await loc(".accessNumbers strong").allTextContents()).slice(0,-2)
          .reduce((sum,n)=>sum+Number(n),0),switches);
        assert.ok((await loc(".switchPortOverview summary").innerText()).includes(String(switches)));
        const search = loc(".switchPortOverview input[type=search]");
        assert.equal(await search.inputValue(), "");
        if (group === "core-01") {
          const summary = loc(".switchPortOverview summary");
          await summary.evaluate(el => el.scrollIntoView({block:"center"}));
          assert.ok(await summary.evaluate(el => {
            const box = el.getBoundingClientRect();
            const icon = el.querySelector(".icon").getBoundingClientRect();
            return icon.left >= box.left && icon.right <= box.right &&
              icon.top >= box.top && icon.bottom <= box.bottom;
          }), "The switch list icon must stay inside its summary when scrolling");
          await search.fill("[CORE-01]");
          assert.match(await loc(".switchPortOverview summary").innerText(), /1 \/ 194/);
          assert.equal(await loc(".switchPortOverview tbody tr:visible").count(), 1);
          await search.fill("leaf");
          assert.equal(await loc(".switchPortOverview tbody tr:visible").count(), 10);
          await loc(".switchPortOverview button[data-page='1']").first().click();
          await search.fill("no-such-switch");
          assert.ok(await loc(".switchPortOverview [role=status]").isVisible());
          await search.fill("");
          assert.equal(await loc(".switchPortOverview [aria-current=page]").innerText(), "1");
        }
      }
      await go("/topology?environment=plan:hca-examples/core-01");
      const map = loc('#detail svg[data-layout="3d"]');
      const count = role => map.locator(`a[data-role="${role}"]`).count();
      const cables = kind => map.locator(".cable."+kind).evaluateAll(paths =>
        paths.reduce((n,path) => n + Number(path.dataset.count), 0));
      async function checkOverview(cards, pods) {
        const cores = pods === 2 ? 2 : 0;
        const hosts = 256 * pods;
        const access = cards * hosts;
        const uplinks = access + cores * 32 * pods;
        const overview = async () => {
          assert.equal(await count("core"), cores);
          assert.equal(await count("spine"), 2 * pods);
          assert.equal(await count("leaf"), cards * pods);
          assert.equal(await count("node-group"), 8 * pods);
          assert.equal(await count("node"), 0);
          assert.equal(await cables("access"), access);
          assert.equal(await cables("uplink"), uplinks);
          assert(await loc("#grouping").isVisible());
          assert(await loc("#topologyControls").evaluate(el => el.scrollWidth <= el.clientWidth));
        };
        await overview();
        const labels = (role, text) => map.locator(`a[data-role="${role}"]`).filter({hasText:text}).count();
        assert.equal(await labels("node-group", "32 Node · "+32*cards+" HCA"), 8*pods);
        assert.equal(await labels("spine", 128*cards+" HCA/台"), 2*pods);
        assert.equal(await labels("leaf", "32 HCA/台"), cards*pods);
        assert.equal(await labels("leaf", "合计 256 HCA"), cards*pods);
        if (cores) assert.equal(await labels("core", "4096 HCA"), cores);
        const stacks = map.locator('a[data-group] title');
        const members = (await stacks.allTextContents()).map(text => text.split("\n"));
        assert.equal(new Set(members.flat()).size, pods * (32 + 8*cards));
        for (const group of members) {
          assert.equal(group.length, group[0].startsWith("spine-") ? 16 : 8);
          assert(group.every(name => name.slice(0,-2) === group[0].slice(0,-2)), "mixed Pod or plane");
        }
        assert.equal(await loc("#nodeGroups, #topologyControls [data-node-group]").count(), 0);
        await map.locator('a[data-role="node-group"]').last().click();
        assert.equal(await count("node-group"), 8 * pods - 1);
        assert.equal(await count("node"), 32);
        assert.equal(await labels("node", cards+" HCA · "+cards+" 口"), 32);
        assert.equal(await cables("access"), access);
        await page.click("#grouping");
        assert.equal(await count("node"), hosts);
        assert.equal(await count("node-group"), 0);
        assert.equal(await count("leaf"), 8 * cards * pods);
        assert.equal(await count("spine"), 32 * pods);
        assert.equal(await cables("uplink"), uplinks);
        assert.equal(await map.locator(".cable.access").count(), access);
        await page.click("#grouping");
        await overview();
        await page.selectOption("#rail", {index:1});
        assert.equal(await count("leaf"), 1);
        assert.equal(await count("spine"), 1);
        assert.equal(await cables("access"), 256);
        assert.equal(await cables("uplink"), 256 + cores * 16);
        await map.locator('a[data-role="spine"]').first().click();
        assert.equal(await count("spine"), 16);
        assert.equal(await count("leaf"), 1);
        assert.equal(await count("node"), 0);
        await page.click("#grouping");
        assert.equal(await count("leaf"), 1);
        await page.click("#reset");
        await overview();
      }
      const rows = loc("#vlanPaths tbody tr");
      await rows.first().waitFor();
      assert.equal(await loc("#vlanFrom option").count(), 512);
      await checkOverview(8,2);
      await page.click("#flatView");
      const flatGroups = loc("#detail svg a[data-node-group]");
      assert.equal(await flatGroups.count(), 16);
      const flatStacks = loc("#detail svg a[data-group]");
      const before = await flatStacks.count();
      await flatStacks.first().click();
      assert.equal(await flatStacks.count(), before - 1);
      assert.equal(await flatGroups.count(), 16);
      assert.match(await flatGroups.last().textContent(), /256 HCA/);
      await flatGroups.last().click();
      assert.equal(await flatGroups.count(), 15);
      assert.equal(await flatStacks.count(), before - 1);
      await page.click("#reset");
      await page.click("#coreView");
      await page.selectOption("#vlanTo", "node-4096-257");
      for (const core of ["core-01","core-02"])
        assert.equal(await rows.filter({hasText:"["+core+"] · 256 种 Spine 组合"}).count(), 8);
      assert.match(await rows.first().innerText(), /10.120.6.1/);
      for (const [prefix, count] of [["512",2], ["2048",8]]) {
        await page.click("#environment");
        await loc('[data-env-id="plan:hca-examples/leaf-a'+prefix+'01"]').click();
        await loc('#vlanTo option[value="node-'+prefix+'-033"]').waitFor({state:"attached"});
        assert.equal(await loc("#vlanFrom option").count(),256);
        await checkOverview(count,1);
        await page.selectOption("#vlanTo", "node-"+prefix+"-033");
        assert.equal(await rows.count(),count);
        assert.doesNotMatch(await loc("#vlanPaths").innerText(), /core/i);
      }
      assert.deepEqual(errors, []);
      return;
    }
    if (scenario === "single-pod" || scenario === "dual-vlan") {
      await go("/topology");
      await signIn();
      const map = loc('#detail svg[data-layout="3d"]');
      await map.waitFor();
      const vlan = loc("#vlanPaths");
      await vlan.locator("tbody tr").first().waitFor();
      assert.equal(await vlan.locator("tbody tr").count(), cards);
      assert.equal(await vlan.locator("tbody tr").filter({hasText:"同 Leaf"}).count(), cards);
      const target = cards === 2 ? "node-009" : "node-033";
      await page.selectOption("#vlanTo", target);
      const paths = await vlan.innerText();
      for (let r=0; r<cards; r++) {
        assert(paths.includes("VLAN " + (120+r)));
        assert(paths.includes("10." + (120+r) + ".0." + Number(target.slice(-3))));
      }
      assert.match(paths, /spine-a0/i);
      assert.match(paths, /spine-b0/i);
      assert.doesNotMatch(paths, /core/i);
      assert.equal(await map.locator('a[data-role="core"]').count(), 0);
      if (scenario === "dual-vlan") {
        await page.selectOption("#vlanTo", "node-004");
        assert.match(await vlan.innerText(), /bond0/);
        assert.match(await map.locator('a[data-role="node"][href*="node-004"]').textContent(), /2 HCA · 3 口/);
        await go("/");
        await loc(".accessNumbers small").first().waitFor();
        assert.deepEqual(await loc(".accessNumbers small").allTextContents(), [
          "每台覆盖 32 张 HCA", "每台直连 8 张 HCA", "每台 2 张 HCA", "65 个接入口 · 每卡接 1–2 口",
        ]);
        assert.deepEqual(errors, []);
        return;
      }
      const key = loc("#planeLegend");
      assert.deepEqual(await key.locator("span").allTextContents(), ["平面 A· 16 Leaf", "平面 B· 16 Leaf"]);
      assert.deepEqual(await key.locator("span").evaluateAll(items =>
        items.map(el => getComputedStyle(el,"::before").backgroundColor)),
        ["rgb(63, 216, 176)", "rgb(187, 154, 255)"]);
      const checkNodes = async () => {
        const names = await map.locator('a[data-role="node"] text:first-of-type').allTextContents();
        assert.deepEqual(names.sort(), Array.from({length:128}, (_,i) =>
          "node-" + String(i+1).padStart(3,"0")));
      };
      await checkNodes();
      const cables = map.locator(".cable.access");
      const titles = await cables.locator("title").allTextContents();
      assert.equal(titles.length, 1024);
      assert.equal(new Set(titles).size, 1024);
      const controls = loc("#coreAngle > *");
      assert(await controls.evaluateAll(items => {
        const centers = items.map(el => {
          const rect = el.getBoundingClientRect();
          return rect.top + rect.height/2;
        });
        return Math.max(...centers) - Math.min(...centers) <= 2;
      }));
      assert.equal(await loc("#nodeGroups").count(), 0);
      await page.click("#orientation");
      assert.equal(await map.getAttribute("data-orientation"), "horizontal");
      assert.equal(await cables.count(), 1024);
      const left = role => map.locator('[data-role="'+role+'"]').first().evaluate(el => el.getBBox().x);
      assert(await left("spine") < await left("leaf"));
      assert(await left("leaf") < await left("node"));
      for (const role of ["spine", "leaf"]) {
        assert(await map.locator('a[data-role="'+role+'"]').evaluateAll(devices =>
          devices.every(device => {
            const bottom = Math.max(...Array.from(device.querySelectorAll("polygon"), polygon => {
              const box = polygon.getBBox();
              return box.y + box.height;
            }));
            return [...device.querySelectorAll("text")].every(text => text.getBBox().y > bottom);
          })), role + " descriptions must stay below the chassis");
      }
      assert(await map.locator("path.cable").evaluateAll(paths => paths.every(path =>
        path.getPointAtLength(4).x > path.getPointAtLength(0).x
      )), "horizontal cables must leave the right side of each switch");
      await checkNodes();
      await go("/topology");
      await map.waitFor();
      await checkNodes();
      assert.equal(await map.getAttribute("data-orientation"), "horizontal");
      await page.click("#orientation");
      assert.equal(await map.getAttribute("data-orientation"), "vertical");
      await page.click("#reset");
      await page.click("#flatView");
      assert.equal(new URL(page.url()).searchParams.get("view"), "2d");
      await go("/topology");
      await loc('#detail svg[data-layout="vertical"]').waitFor();
      const hosts = loc('#detail svg a[href*="device=node-"] rect');
      assert.equal(await hosts.count(), 4);
      const groups = loc('#detail svg a[data-node-group]');
      assert.equal(await groups.count(), 4);
      await groups.first().click();
      assert.equal(await hosts.count(), 35);
      assert.equal(await groups.count(), 3);
      await page.reload();
      await hosts.first().waitFor();
      assert.equal(await hosts.count(), 35);
      await groups.first().press("Enter");
      assert.equal(await hosts.count(), 66);
      await page.click("#reset");
      assert.equal(await hosts.count(), 4);
      await page.click("#coreView");
      await checkNodes();
      await page.click("#grouping");
      assert.equal(await map.locator('a[data-role="leaf"]').count(), 32);
      assert.equal(await cables.count(), 1024);
      assert.equal(await map.locator('.cable[data-count="16"]').count(), 64);
      await page.locator("#yaw").press("ArrowLeft");
      await page.click("#plus");
      const zoom = await loc("#zoom").textContent();
      await go("/topology?view=2d");
      await loc('#detail svg[data-layout="vertical"]').waitFor();
      await go("/topology");
      await map.waitFor();
      assert.equal(await map.getAttribute("data-orientation"), "vertical");
      assert.equal(await loc("#yaw").inputValue(), "16");
      assert.equal(await loc("#zoom").textContent(), zoom);
      assert.equal(await map.locator("a").count(), 164);
      await page.click("#toNodes");
      await map.locator('a[data-role="node"]').last().click();
      assert.equal(await map.locator(".cable.access").count(), 8);
      await checkNodes();
      await page.selectOption("#device", "leaf-a0");
      assert.equal(await map.locator(".cable.access").count(), 32);
      await checkNodes();
      await page.click("#grouping");
      assert.equal(await map.locator('a[data-role="leaf"]').count(), 8);
      await page.selectOption("#rail", "0");
      await checkNodes();
      assert.equal(await cables.count(), 128);
      const leafGroups = map.locator('a[data-role="leaf"]');
      assert.equal(await map.locator('a[data-role="spine"]').count(), 2);
      assert.equal(await leafGroups.count(), 2);
      assert.equal(await map.locator('.cable[data-count="32"]').count(), 4);
      await leafGroups.first().click();
      assert.equal(await leafGroups.count(), 3);
      assert.equal(await map.locator('a[data-role="leaf"][data-group]').count(), 1);
      await page.click("#grouping");
      assert.equal(await leafGroups.count(), 2);
      assert.deepEqual(errors, []);
      return;
    }
    await go("/performance");
    await signIn();
    if (scenario === "same-hostname") {
      // The fixture uses real inventory scans. n is the switch ID and p the first server ID.
      await go("/topology?view=2d");
      const wires = loc(".observedMap .cable");
      await wires.first().waitFor({state:"attached"});
      assert.equal(await wires.count(), 2);
      assert.match(await loc("#planeLegend").innerText(), /default pannel/);
      assert.equal(await loc("#wires tbody td:first-child").filter({hasText:"default pannel"}).count(), 2);
      assert.equal(await loc(".observedMap .oneWay").getAttribute("stroke"), "#facc15");
      assert.equal(await loc(".observedMap .cable:not(.oneWay)").getAttribute("stroke"), "#49daba");
      assert.match(await loc(".observedMap .oneWay").locator("..").textContent(), /Eth1\/4.*NODE-2.*eno1/);
      assert.equal(await loc(".observedMap a[href*='port=eth']").count(), 0);
      await page.click("#coreView");
      const map = loc('#detail svg[data-layout="3d"]');
      assert.equal(await map.locator(".cable.observed").count(), 2);
      assert.equal(await map.locator(".cable.observed.oneWay").count(), 1);
      assert.equal(await map.locator('[data-role="node"]').count(), 2);
      await page.click("#flatView");
      assert.equal(await wires.count(), 2);

      await go("/switches?id=" + n + "&tab=ports");
      const dialog = loc("dialog.lldpDialog");
      for (const [port, status, method, target] of [
        [1, "双向确认", "反向 LLDP 唯一", "NODE-1"],
        [2, "双向确认", "反向 LLDP 唯一", "NODE-2"],
        [4, "单向上报", "同名服务器中网卡名唯一", "NODE-2"],
        [5, "未匹配", "名称不唯一", null],
        [6, "邻接冲突", "端口记录冲突", null],
        [3, "双向确认", "同名服务器中网卡名唯一", "NODE-1"],
      ]) {
        await loc(`.detailCard .lldpDetails[data-iface="Eth1/${port}"]`).click();
        assert.equal(await dialog.locator(".lldpProof .row b").innerText(), status);
        assert((await dialog.locator(".lldpReport").first().innerText()).includes(method));
        const peer = dialog.locator(".peerLink");
        if (target) assert((await peer.innerText()).includes("[" + target + "]"));
        else assert.equal(await peer.count(), 0);
        if (port === 3) await peer.click();
        else await page.keyboard.press("Escape");
        await dialog.waitFor({state:"detached"});
      }
      const current = loc('.detailCard tr[aria-current="true"] .portName').first();
      assert.equal(await current.innerText(), "enp129s0f1");
      assert.equal(new URL(page.url()).searchParams.get("id"), p);
      assert.deepEqual(errors, []);
      return;
    }
    if (scenario === "monitor") {
      const lengths = await page.evaluate(() => [1, 2].map(seconds => {
        const {update, trend} = diagnosticCharts(seconds === 1);
        const card = {};
        const sample = (at, elapsed) => update(card, {Counters:{rx_bytes:String(at)}}, at, elapsed);
        for (let at=0; at<=360000; at+=seconds*1000) sample(at, seconds);
        const length = card.history.length;
        sample(375000);
        sample(375000 + seconds*1000, seconds);
        const gaps = (trend(card.history, ["rx_bytes"]).match(/M/g) || []).length;
        sample(700000);
        return [length, gaps, card.history.length];
      }));
      assert.deepEqual(lengths, [[300,2,0],[150,2,0]]);
      const openMail = async () => {
        await page.click("#settings");
        await page.click("#openMail");
        await loc("#mailForm").waitFor();
      };
      await openMail();
      const mail = loc("#mailForm");
      assert.equal(await mail.locator("[name=Enabled]").isChecked(), false);
      const security = mail.locator("[name=Security]"), smtpPort = mail.locator("[name=Port]");
      assert.equal(await smtpPort.inputValue(), "587");
      for (const [mode, port] of [["tls", "465"], ["none", "25"], ["starttls", "587"]]) {
        await security.selectOption(mode);
        assert.equal(await smtpPort.inputValue(), port);
      }
      await smtpPort.fill("2525");
      await security.selectOption("tls");
      assert.equal(await smtpPort.inputValue(), "2525");
      await smtpPort.fill("");
      await security.selectOption("starttls");
      assert.equal(await smtpPort.inputValue(), "587");
      const checkMailBorder = async () => {
        await mail.locator('[data-panel][aria-pressed="false"]').hover();
        assert(await mail.locator(".mailTabs .buttons").evaluate(group => {
          const left = group.firstElementChild.getBoundingClientRect();
          const edge = document.elementFromPoint(left.right - 0.5, left.y + left.height / 2);
          return edge.closest("button")?.getAttribute("aria-pressed") === "true";
        }));
      };
      await checkMailBorder();
      await mail.locator("[name=Host]").fill("smtp.example.org");
      await mail.locator("[name=Username]").fill("alerts");
      await mail.locator("[name=Password]").fill("test-only-secret");
      await mail.locator("[name=From]").fill("sender@example.org");
      await mail.locator("[data-panel=receivers]").click();
      await checkMailBorder();
      for (const [address, event] of [["first@example.org","pfc"],["second@example.org","scan"]]) {
        await mail.locator("#addRecipient").click();
        const item = mail.locator("fieldset").last();
        await item.locator("[type=email]").fill(address);
        await item.locator('[value="'+event+'"]').check();
      }
      const recipient = mail.locator("fieldset [type=email]").last();
      await recipient.fill("invalid-address");
      await mail.locator("[type=submit]").click();
      await mail.locator("[role=alert]").filter({hasText:/\S/}).waitFor();
      assert.deepEqual(errors.splice(0), [new URL("/api/v1/mail", page.url()).href + " 400"]);
      assert.equal(await recipient.inputValue(), "invalid-address");
      await recipient.fill("second@example.org");
      await mail.locator("[type=submit]").click();
      await loc("#preferences").waitFor({state:"hidden"});
      await openMail();
      assert.equal(await mail.locator("[name=Password]").inputValue(), "");
      assert.match(await mail.locator("[name=Password]").getAttribute("placeholder"), /已设置/);
      await mail.locator("[data-panel=receivers]").click();
      assert.deepEqual(await mail.locator("[data-event]:checked").evaluateAll(nodes=>nodes.map(n=>n.value)), ["pfc","scan"]);
      await page.setViewportSize({width:390, height:840});
      assert(await loc("#preferences").evaluate(el => el.scrollWidth <= el.clientWidth));
      await mail.locator("[data-remove]").last().click();
      assert.equal(await mail.locator("fieldset").count(),1);
      await page.click("#dismiss");
      await page.setViewportSize({width:1366, height:900});
      const check = async (env, count, name) => {
        await loc("#congestionCount.hot").filter({hasText: new RegExp("^" + count + "$")}).waitFor();
        await loc("#metrics tbody tr").filter({hasText: name}).first().waitFor();
        assert.equal(await loc("#metrics tbody tr").count(), count);
        assert((await loc("#metrics").innerText()).includes("1.00 / 2.00 Gbps"));
        assert(await loc("#ops").isHidden());
        await page.click("#history > summary");
        await loc("#log tbody tr").filter({hasText: name}).first().waitFor();
        assert.equal(await loc("#log tbody tr").count(), count);
        assert.equal(new URL(page.url()).searchParams.get("environment") || "", env);
      };
      // Switch snapshots can exist without a fabric or assigned plane.
      await mockView(view => {
        const sw = view.Devices.find(d => d.Name === "node-2");
        sw.Snapshot.Interfaces = ["up", "connected", "down", "unreported"]
          .map((State, i) => ({Name: "eth" + i, State}));
        view.Devices.push(
          {...sw, ID: 3, Name: "offline", Sync: {Failed: true},
            Snapshot: {Interfaces: [{Name: "eth0", State: "down"}]}},
          {...sw, ID: 4, Name: "pending", Target: "192.0.2.55:22", Snapshot: null},
        );
      }, {times: 1});
      await go("/");
      const usage = loc(".switchPortOverview");
      await usage.locator("summary").click();
      assert.match(await usage.innerText(), /2 \/ 3 台交换机/);
      assert.deepEqual(await usage.locator(".portLegend b").allTextContents(), ["2", "2", "1"]);
      assert.match(await usage.locator(".portTotals").innerText(), /端口总数 5 · 使用率 40%/);
      const rows = usage.locator("tbody tr");
      assert.equal(await rows.count(), 3);
      assert.match(await rows.first().innerText(), /NODE-2.*50%/s);
      assert.match(await rows.nth(1).innerText(), /最近扫描失败/);
      assert.match(await rows.last().innerText(), /无端口数据.*—/s);
      const portSearch = usage.locator("input[type=search]");
      await portSearch.fill("192.0.2.55");
      assert.equal(await usage.locator("tbody tr:visible").count(), 1);
      assert.match(await usage.locator("tbody tr:visible").innerText(), /PENDING/);
      assert.match(await usage.locator(".portTotals").innerText(), /端口总数 5 · 使用率 40%/);
      await portSearch.fill("");
      await page.setViewportSize({width: 390, height: 844});
      assert(await usage.evaluate(el => el.scrollWidth <= el.clientWidth));
      await page.setViewportSize({width: 1366, height: 900});
      const chart = loc("#traffic");
      const hca = chart.locator('[data-traffic="Servers"]');
      const switches = chart.locator('[data-traffic="Switches"]');
      await hca.locator("path.RX").waitFor({state:"attached"});
      await switches.locator("path.RX").waitFor({state:"attached"});
      assert.equal(await chart.locator("select").count(), 0);
      await page.click("#toggle");
      await loc('#toggle[aria-expanded="false"]').waitFor();
      const environment = loc(".brand #environment");
      assert(await environment.locator("svg:first-child").isHidden());
      assert(await environment.locator("svg:last-child").isVisible());
      await environment.click();
      await loc("#envMenu [data-env-id]").first().waitFor();
      await page.keyboard.press("Escape");
      const centers = await loc("#navigation > a").evaluateAll(links =>
        links.map(link => {
          const box = link.querySelector("svg").getBoundingClientRect();
          return box.y + box.height / 2;
        }),
      );
      const gaps = centers.slice(1).map((y, i) => y - centers[i]);
      assert(gaps.length >= 2 && Math.min(...gaps) > 0);
      assert(Math.max(...gaps) - Math.min(...gaps) < 1, "uneven collapsed navigation");
      await page.click("#toggle");
      assert.match(await chart.innerText(), /1 Gbit\/s/);
      assert.match(await chart.innerText(), /2 Gbit\/s/);
      const ranges = chart.locator("[data-seconds]");
      assert.deepEqual(await ranges.allTextContents(), ["5 分钟", "15 分钟", "60 分钟"]);
      assert.equal(await chart.locator("[aria-pressed=true]").getAttribute("data-seconds"), "300");
      for (const seconds of [900, 3600, 300]) {
        await chart.locator(`[data-seconds="${seconds}"]`).click();
        assert.equal(await chart.locator("[aria-pressed=true]").getAttribute("data-seconds"), String(seconds));
        const ticks = await hca.locator(".trafficAxis span").allTextContents();
        const at = t => t.split(":").reduce((sum, part) => sum * 60 + Number(part), 0);
        assert.equal((at(ticks.at(-1)) - at(ticks[0]) + 86400) % 86400, seconds);
      }
      await hca.locator("input").press("End");
      assert.equal(await chart.locator("output:visible").count(), 2);
      assert.match(await hca.locator("output").innerText(), /RX 1 Gbit\/s/);
      await page.click("#environment");
      await page.click('[data-env-id="label:B"]');
      await page.waitForURL(url => url.searchParams.get("environment") === "label:B");
      await switches.locator("path.TX").waitFor({state:"attached"});
      assert.equal(await hca.locator("path.TX").count(), 0);
      assert.match(await hca.innerText(), /当前范围没有这类端口/);
      assert.deepEqual(await usage.locator(".portLegend b").allTextContents(), ["0", "0", "1"]);
      await usage.locator("summary").click();
      await rows.locator("a").click();
      await loc('.tabs [aria-current][href*="tab=ports"]').waitFor();
      assert.equal(new URL(page.url()).searchParams.get("environment"), "label:B");
      const longLabel = "华东生产环境一号机房高性能计算集群";
      const railWidth = (await loc("header").boundingBox()).width;
      await mockView(view => {
        view.Environments.find(e => e.ID === "label:甲 & A").Label = longLabel;
      }, {times: 1});
      await go("/?environment=" + encodeURIComponent("label:甲 & A"));
      await usage.filter({hasText: "当前环境暂无交换机"}).waitFor();
      assert.equal((await loc("header").boundingBox()).width, railWidth);
      assert.equal(await environment.getAttribute("title"), longLabel);
      assert(await environment.locator("bdi").evaluate(el =>
        el.clientWidth > 0 && el.scrollWidth > el.clientWidth &&
        getComputedStyle(el).textOverflow === "ellipsis"));
      assert.equal(await usage.locator(".portTotals").count(), 0);
      for (const [path, name, scope] of [
        ["/servers", "node-1", "label:甲 & A"],
        ["/switches", "node-2", "label:B"],
      ]) {
        await go(path + "?environment=" + encodeURIComponent(scope));
        const spark = loc('#assets .deviceTraffic[data-device="' + name + '"]');
        await spark.locator("svg").waitFor();
        assert.match(await loc("#assets thead").innerText(), /近 5 分钟流量/);
        assert.match(await spark.innerText(), /RX\s*1 Gbit\/s\s*TX\s*2 Gbit\/s/);
        assert.match(await spark.getAttribute("title"), /有效端口 1\/1/);
        // The simulated eight-second intervals leave gaps inside the five-minute window.
        for (const key of ["RX", "TX"]) {
          const d = await spark.locator("path." + key).getAttribute("d");
          assert.match(d, /^M946\.67 .*M973\.33 .*M1000\.00 /);
          assert(!d.includes("L"));
        }
      }
      await mockView(view => {
        const server = view.Devices.find(d => d.Name === "node-1");
        for (let i = 0; i < 10; i++)
          view.Devices.unshift({...server, ID: 10+i, Name: "pending-" + i, Snapshot: null});
      }, {times: 1});
      await go("/servers");
      await loc("#assets .deviceTraffic").first().filter({hasText:"暂无数据"}).waitFor();
      assert.equal(await loc("#assets .deviceTraffic svg").count(), 0);
      await loc('#assets [data-page="1"]').first().click();
      await loc("#assets .deviceTraffic svg").waitFor();
      await page.fill("#deviceSearch", "pending-1");
      await loc("#assets .deviceTraffic:visible").filter({hasText:"暂无数据"}).waitFor();
      const refreshed = page.waitForRequest(req => {
        const url = new URL(req.url());
        return url.pathname === "/api/v1/performance/traffic" &&
          url.searchParams.getAll("device").join() === "node-1" && url.searchParams.has("since");
      });
      await page.fill("#deviceSearch", "node-1");
      await refreshed;
      await loc("#assets .deviceTraffic:visible svg").waitFor();
      await mockView(view => {
        const snapshot = view.Devices.find(d => d.Name === "node-1").Snapshot;
        snapshot.NetworkServices = {
          NetworkManager: {ActiveState:"active", UnitFileState:"disabled"},
          Network: {LoadState:"loaded", ActiveState:"active", SubState:"exited", UnitFileState:"generated"},
          LLDPD: {ActiveState:"active", UnitFileState:"enabled"},
          Lossless: {Name:"roce-checker.service", ActiveState:"inactive", UnitFileState:"static", LastResult:"success",
            Timer:{ActiveState:"active", SubState:"waiting", UnitFileState:"enabled"}},
          NMCLI: true, LLDPADActive: true,
        };
        snapshot.LLDP = "unavailable";
      }, {times: 1});
      await go("/servers?id=1");
      const overview = await page.innerText(".detailpage > .metrics + .networkServices");
      assert.match(overview, /NetworkManager\s*运行中 · 未开机启用 · nmcli 可读取/);
      assert.doesNotMatch(overview, /network\.service/);
      assert.match(overview, /LLDP · lldpd\s*运行中 · 开机启用 · lldpcli 不可用/);
      assert.match(overview, /lldpad.*DCBX/s);
      assert.match(overview, /roce-checker\.service\s*等待触发.*上次执行成功.*定时器运行中.*开机启用/);
      await page.route("**/api/v1/devices/1/qos", route => route.fulfill({json:{Ports:[]}}), {times:1});
      await page.click('.tabs [href*="tab=qos"]');
      assert.match(await page.innerText(".qosCard .networkServices"), /roce-checker\.service\s*等待触发/);
      await page.click('.tabs [href*="tab=network"]');
      assert.match(await page.innerText(".netObserved .networkServices"), /NetworkManager.*nmcli 可读取.*lldpcli 不可用/s);
      assert.equal(await loc("[data-install-service]").count(), 0);
      // An incomplete systemd read must not be treated as a missing service.
      await mockView(view => {
        const node = view.Devices.find(d => d.Name === "node-1");
        Object.assign(node, {Driver:"linux-ssh", AccessMethod:"join", ConnectionStatus:"connected"});
        node.Snapshot.LLDP = "lldpcli";
        node.Snapshot.NetworkServices = {Lossless:{Name:"",LoadState:"",ActiveState:"",UnitFileState:""}};
      }, {times:1});
      await go("/servers?id=1");
      const unreadable = await loc(".losslessService").innerText();
      assert.match(unreadable, /未能读取服务状态，请重新扫描/);
      assert.doesNotMatch(unreadable, /运行状态未知|开机状态未知|未找到服务/);
      assert.equal(await loc("[data-install-service]").count(), 0);
      // Service installation is independent of RDMA and saved policy availability.
      for (const mode of ["no-rdma", "only", "apply", "failed-restore"]) {
        const failed = mode === "failed-restore";
        const failure = {ID:901, Action:"config.installService", Target:"node-1 #1 · goroce.service · v4",
          State:"failed", Created:1, Finished:2, Actor:"admin",
          Error:"eth1 预检失败，缺少 /sys/class/net/eth1/ecn/roce_np/enable/3\n错误日志 · exit=1\ngoroce.service · Stage=NP Reason=missing <test>"};
        let installed = false, writes = 0;
        await mockView(view => {
          const node = view.Devices.find(d => d.Name === "node-1");
          Object.assign(node, {Driver:"linux-ssh", AccessMethod:"join", ConnectionStatus:"connected", Revision:9});
          node.Snapshot.LLDP = "lldpcli";
          if (mode === "no-rdma") node.Snapshot.Interfaces = [{Name:"eth0",State:"up"}];
          node.Snapshot.NetworkServices = {Lossless: installed
            ? {Name:"goroce.service", LoadState:"loaded", ActiveState:"active", SubState:"exited", UnitFileState:"enabled"}
            : {Name:"goroce.service", LoadState:"not-found", ActiveState:"inactive"}};
        }, {times:failed ? 1 : 2});
        const digest = "a".repeat(64);
        await page.route("**/api/v1/devices/1/lossless-service", async route => {
          const request = route.request().postDataJSON();
          assert.equal(request.DeviceRevision, 9);
          if (request.Confirm) {
            assert.equal(!!request.InstallOnly, mode !== "apply" && !failed);
            assert.equal(request.Digest, digest);
            writes++;
            return route.fulfill({json:{ID:901, State:"queued"}});
          }
          return route.fulfill({json:{
            Arch:"arm64", Digest:digest, ...(mode === "no-rdma" ? {Ports:[], QoS:null} :
              {Revision:4, Ports:["eth1", "eth2"], QoS:{NP:true, RP:true, PFC:false}}),
          }});
        }, {times:3});
        await page.route("**/api/v1/tasks/901", route => {
          if (failed) return route.fulfill({json:failure});
          installed = true;
          return route.fulfill({json:{ID:901, State:"succeeded", Finished:1}});
        }, {times:1});
        await go("/servers?id=1" + (mode === "no-rdma" ? "&tab=qos" : ""));
        const install = loc("[data-install-service]");
        assert.match(await loc(".losslessService").innerText(), /goroce\.service\s*未找到服务/);
        await install.click();
        if (mode === "no-rdma") {
          assert.match(await decision.innerText(), /空配置.*不修改网卡.*确认安装/s);
          assert.doesNotMatch(await decision.innerText(), /PF ·|排空|保存目标|安装并下发/);
        } else {
          assert.match(await decision.innerText(), /Linux arm64.*libexec\/goroce.*goroce.service.*lossless.json.*v4.*NP 开启.*PFC 关闭.*eth1, eth2.*仅安装/s);
        }
        await decision.locator("[data-cancel]").click();
        assert.equal(writes, 0);
        await install.click();
        if (mode === "only") await decision.locator("[data-secondary]").click();
        else await accept.click();
        if (failed) {
          await loc(".losslessService small.failure").filter({hasText:"Stage=NP"}).waitFor();
          assert.equal(await install.isEnabled(), true);
          assert.equal(writes, 1);
          await page.route("**/api/v1/tasks", route => route.fulfill({json:{Items:[failure]}}), {times:1});
          await page.click("#openTasks");
          assert.equal(await loc("#taskPanel .serviceLog").innerText(), failure.Error);
          await page.click("#dismiss");
          continue;
        }
        await loc(".losslessService").filter({hasText:"开机启用"}).waitFor();
        assert.equal(writes, 1);
        assert.equal(await install.count(), 0);
      }
      await mockView(view => {
        const node = view.Devices.find(d => d.Name === "node-1");
        const snapshot = node.Snapshot;
        const Members = ["enp1s0f0np0", "enp1s0f1np1"];
        const Bond = {Name:"bond1-roce", Mode:"active-backup", Members, MIIMon:100, UpDelay:100, DownDelay:100, Primary:""};
        const base = {Interface:Bond.Name, VLAN:0, Up:true, MTU:5500, Addresses:[]};
        const Links = [base, {...base, VLAN:852, VLANDevice:"ipsan-0", Addresses:["192.0.2.11/24"]}];
        node.BondPairs = [{Card:"0000:01:00", Members}];
        snapshot.Bonds = [Bond];
        snapshot.Networks = Links;
        snapshot.Interfaces = Members.map((Name,i) => ({
          Name, Bond:Bond.Name, BondMode:Bond.Mode, MemberState:i ? "backup" : "active", State:"up", MTU:5500,
        }));
        snapshot.NetworkServices = {
          Network: {LoadState:"loaded", ActiveState:"active", SubState:"exited", UnitFileState:"generated", BootState:"enabled"},
          NetworkManager: {LoadState:"masked", ActiveState:"inactive", SubState:"dead"},
          LLDPD: {ActiveState:"active", UnitFileState:"enabled"}, NMCLI:false,
          Lossless: {Name:"goroce.service", ActiveState:"active", SubState:"exited", UnitFileState:"enabled"},
          Ifcfg:[{Bond, Links, Ports:Members.map(Interface => ({...base,Interface}))}],
        };
        snapshot.LLDP = "lldpcli";
      }, {times: 1});
      await go("/servers?id=1&tab=network");
      const services = loc(".netObserved .networkServices");
      assert.match(await services.innerText(), /network\.service\s*已执行 \(active\/exited\).*开机启用/);
      assert.doesNotMatch(await services.innerText(), /NetworkManager|nmcli|roce-checker/);
      assert.match(await services.innerText(), /goroce\.service\s*已执行 .*开机启用/);
      assert.match(await services.innerText(), /LLDP · lldpd\s*运行中 · 开机启用 · lldpcli 可读取/);
      assert.equal(await services.locator(".diagState.free").count(), 0);
      await loc(".bondBox").filter({hasText:"可保存 Bond 目标"}).waitFor();
      const startup = loc(".ifcfgBond");
      assert.match(await startup.innerText(), /自动选择主口.*updelay 100.*downdelay 100.*当前活动口 enp1s0f0np0.*与运行配置匹配/s);
      await startup.locator("[data-import-ifcfg]").click();
      await accept.click();
      await loc("form.network[data-dirty]").waitFor();
      assert.equal(await loc(".netLine [name=VLANDevice]:enabled").inputValue(), "ipsan-0");
      assert.equal(await loc(".netLine [name=Addresses]").last().inputValue(), "192.0.2.11/24");
      assert.equal(await loc("[data-apply-bond]").count(), 0);
      await loc("[data-edit-bond]").click();
      assert.equal(await loc("#bondEditor [name=Primary]").inputValue(), "");
      assert.equal(await loc("#bondEditor [name=UpDelay]").inputValue(), "100");
      assert.equal(await loc("#bondEditor [name=DownDelay]").inputValue(), "100");
      await loc("#bondEditor [data-cancel]").click();
      await go("/performance");
      await check("", 2, "NODE-1");
      await page.click("#environment");
      await page.click('[data-env-id="label:甲 & A"]');
      await check("label:甲 & A", 1, "NODE-1");
      await page.click("#metrics [data-port-trend]");
      await loc("dialog.portTrend .diagTrend").first().waitFor();
      assert.match(await page.innerText("dialog.portTrend"), /最近 5 分钟.*1 Gbit\/s.*2 Gbit\/s.*ECN/s);
      const axes = loc("dialog.portTrend .trendAxes");
      assert.match(await axes.first().locator(".trendY").innerText(), /Gbit\/s/);
      assert.match(await axes.nth(1).locator(".trendY").innerText(), /包/);
      assert.match(await axes.first().locator(".trendX").innerText(), /\d\d:\d\d:\d\d/);
      await page.click("dialog.portTrend button");
      const trendStart = await page.evaluate(() => new Date(2026, 0, 1, 12, 0, 1).getTime());
      await page.route("**/api/v1/performance/trend?*", route => route.fulfill({json:[
        {At:trendStart, Bytes:true, RX:1, TX:2},
        {At:trendStart+300000, Bytes:true, RX:30, RXOverLimit:true, TX:2},
      ]}), {times:1});
      await page.click("#metrics [data-port-trend]");
      await loc("dialog.portTrend .rateFlag").waitFor();
      assert.match(await page.innerText("dialog.portTrend"), /30 Gbit\/s 异常.*2 Gbit\/s/s);
      assert.equal(await loc("dialog.portTrend .rateOutlier").count(),1);
      assert.deepEqual(await axes.locator(".trendY span").allTextContents(), ["30 Gbit/s", "20", "10", "0"]);
      const times = await axes.locator(".trendX span").allTextContents();
      assert.deepEqual(times, ["12:00:01", "12:01:16", "12:02:31", "12:03:46", "12:05:01"]);
      assert.match(await loc("dialog.portTrend rect title").last().textContent(),/30 Gbit\/s（异常）/);
      await page.click("dialog.portTrend button");
      assert.match(await page.innerText("#metrics"), /HCA RX \+20 · 2\.50 pkt\/s · 20\.00%/);
      await page.click("#log [data-impact]");
      await loc("dialog.snapshot .alertReason").filter({hasText: "新增 ECN 标记"}).waitFor();
      assert.match(await page.innerText("dialog.snapshot .incidentState"), /L3 严重/);
      assert.match(await page.innerText("dialog.snapshot .alertRates"), /HCA RX · ECN\s*20\.00%/);
      assert.equal(await loc(".sampleData").isVisible(), false);
      await loc(".sampleDetails summary").click();
      assert.match(await loc(".sampleData").innerText(), /HCA RX \+20/);
      await page.click(".snapshotClose");
      await page.click("#environment");
      await page.click('[data-env-id="label:B"]');
      await check("label:B", 1, "NODE-2");
      assert.match(await page.innerText("#metrics"), /交换机 RX \+2 · 0\.25 pkt\/s · 2\.00%/);
      assert.match(await page.innerText("#log"), /交换机 TX \+20 · 2\.50 pkt\/s · 20\.00%/);
      await page.click("#log [data-impact]");
      await loc("dialog.snapshot .alertRates").filter({hasText:"交换机 TX · ECN"}).waitFor();
      assert.doesNotMatch(await page.innerText("dialog.snapshot"), /累计 20|P99 —/);
      await loc(".sampleDetails summary").click();
      assert.match(await page.innerText("dialog.snapshot"), /累计 20/);
      assert.equal(await loc(".counterConflict").count(), 0);
      await page.click(".snapshotClose");
      // Replay a marked interval with zero byte deltas and a fractional
      // overlap with the preceding read (archived Onyx event 103011).
      await page.route(/\/api\/v1\/events\/\d+/, async route => {
        const json = await (await route.fetch()).json();
        const s = json.Snapshot;
        Object.assign(s, {ByCycle:false, BucketSeconds:1, TXGbps:0, RXGbps:0, PostPending:false, Seconds:5,
          TXBytes:1495704388, RXBytes:1891240,
          Buckets:[1.052551, 7.657946, 1.072498, 1.975668, 0.206972].map((TX,i) => ({
            TX, RX:[0.001300846, 0.009714912, 0.001360576, 0.002492472, 0.000261112][i], Seconds:1,
          }))});
        Object.assign(s.Observation, {TXpps:0, RXpps:0, ECNKnown:false, RXMarks:null,
          TXMarks:{Counter:"tx_ecn_marks", Total:"4233156", Delta:"308", PerSecond:353.653086}});
        await route.fulfill({json});
      }, {times:1});
      await page.click("#log [data-impact]");
      const dialog = loc("dialog.snapshot");
      await dialog.locator(".counterConflict").waitFor();
      assert.match(await dialog.innerText(), /TX 字节未增加/);
      await dialog.locator(".sampleDetails summary").click();
      assert.match(await dialog.innerText(), /0\.871 s · TX Δ 0 B · RX Δ 0 B/);
      assert.match(await dialog.locator(".alertRates").innerText(), /触发前 3 秒均值/);
      assert.equal(await dialog.locator(".alertRates .tx").innerText(), "3.26 Gbps");
      assert.equal(await dialog.locator(".alertRates .rx").innerText(), "4.13 Mbps");
      await dialog.locator(".alertTrend > .buckets").waitFor();
      assert.equal(await dialog.locator(".bucket .tx").nth(2).innerText(), "1.07 Gbps");
      assert.equal(await dialog.locator(".bucket .rx").nth(2).innerText(), "1.36 Mbps");
      await page.click(".snapshotClose");
      // Onyx archive 104808. Preserve the valid RX and four other TX reads.
      await page.route(/\/api\/v1\/events\/\d+/, async route => {
        const json = await (await route.fetch()).json();
        Object.assign(json.Snapshot, {LinkGbps:25, ByCycle:true, TriggerIndex:3, PostPending:false,
          Seconds:9.764194548, TXBytes:28935600000,
          Buckets:[18.76,24.69,24.70,16.50,37.56].map((TX,i) => ({
            TX, RX:0.09892, Seconds:[2,2.03,2.03,2.16,1.547][i], TXOverLimit:i===4,
          }))});
        await route.fulfill({json});
      }, {times:1});
      await page.click("#log [data-impact]");
      await dialog.locator(".alertTrend > .buckets").waitFor();
      const combined = dialog.locator(".alertTrend > .grouped");
      const rawTraffic = dialog.locator(".rawTraffic");
      assert.equal(await combined.locator(".rx").last().innerText(), "98.92 Mbps");
      assert.equal(await combined.locator(".tx").nth(2).innerText(), "24.70 Gbps");
      assert.equal(await combined.locator(".tx").last().innerText(), "TX · 2 周期均值 · 25.29 Gbps");
      assert.match(await dialog.innerText(), /全窗口均值 23\.71 Gbps/);
      assert.doesNotMatch(await dialog.innerText(), /37\.56 Gbps/);
      await rawTraffic.locator("summary").click();
      assert.equal(await rawTraffic.locator(".bucket .tx").last().innerText(), "37.56 Gbps 异常");
      await page.click(".snapshotClose");
      // Replay the Onyx counter deltas from 106512. Keep the 5 RX samples,
      // accept the small TX overshoot and preserve the pre-alert mean.
      const replay = async (durations, rates, customize) => {
        await page.route(/\/api\/v1\/events\/\d+/, async route => {
          const json = await (await route.fetch()).json();
          json.IsSwitch = true;
          const Buckets = rates.map((TX,i) => ({
            TX, RX:0.06675, Seconds:durations[i], TXOverLimit:TX > 26.25,
          }));
          const Seconds = durations.reduce((sum,v) => sum + v, 0);
          Object.assign(json.Snapshot, {LinkGbps:25, ByCycle:true, TriggerIndex:3, PostPending:false,
            TXGbps:rates[2], RXGbps:0.06675, Seconds, Buckets, Options:[], CandidateCount:0,
            Ports:[{Port:json.Port, Valid:false}], RXBytes:0.06675 * Seconds / 8e-9,
            TXBytes:Buckets.reduce((sum,b) => sum + b.TX * b.Seconds / 8e-9, 0)});
          customize?.(json);
          await route.fulfill({json});
        }, {times:1});
        await page.click("#log [data-impact]");
        await dialog.locator(".alertTrend > .buckets").waitFor();
      };
      await replay([2.009674799,1.993431209,1.997795458,2.002494556,2.001323502],
        [24.286939,24.701480,25.343656,24.948745,24.861503]);
      assert.match(await dialog.locator(".alertRates").innerText(), /24\.78 Gbps\s*99\.11%/);
      assert.equal(await combined.count(), 0);
      assert.equal(await dialog.locator(".bucket .tx").nth(2).innerText(),"25.34 Gbps");
      await dialog.locator(".sampleDetails summary").click();
      assert.doesNotMatch(await dialog.innerText(), /出口单周期速率超限|TX 25\.34 Gbps 异常/);
      assert.match(await dialog.innerText(), /触发前 TX 峰值 25\.34 Gbps/);
      await page.click(".snapshotClose");
      await replay([2,2,2,2,2], [12.52,24.02,25.01,25.23,22.51], event => {
        Object.assign(event.Snapshot, {AnalysisSeconds:5, AnalysisAt:event.Snapshot.At, CandidateCount:2,
          Options:[{Port:"Eth1/12",Stop:"archive"},{Port:"Eth1/5",Stop:"archive"}].map(o => ({...o,Overlap:5,Incomplete:true})),
          Ports:[{Port:event.Port,Valid:true,Reconstructed:true,RXBytes:18750000,TXBytes:12200000000},
            {Port:"Eth1/12",Valid:true,Matched:true,Peer:"node-1",Remote:"nic0",RXBytes:5712500000,TXBytes:0},
            {Port:"Eth1/5",Valid:true,Matched:true,Peer:"node-2",Remote:"nic0",RXBytes:5231250000,TXBytes:0}]});
      });
      assert.match(await dialog.innerText(), /同期候选入口 · 2.*Eth1\/12.*9\.14 Gbps.*Eth1\/5.*8\.37 Gbps/s);
      assert.match(await dialog.innerText(), /19\.52 Gbps.*按归档周期重算/s);
      assert.doesNotMatch(await dialog.innerText(), /出口计数未覆盖分析窗口|窗口不完整/);
      await page.click(".snapshotClose");
      await replay([2,2,2,2,2], [25,26,26.25,10,20]);
      assert.equal(await combined.count(), 0);
      assert.equal(await dialog.locator(".bucket .tx").nth(2).innerText(),"26.25 Gbps");
      assert.doesNotMatch(await dialog.innerText(), /出口单周期速率超限/);
      await page.click(".snapshotClose");
      // The pre-alert rate is 26.5 Gbps even though the full window fits.
      // Post-alert counters must not correct it or affect the reported mean.
      await replay([1,2,3,2,2], [21,24,30,10,30]);
      await dialog.locator(".sampleDetails summary").click();
      assert.match(await dialog.innerText(), /出口单周期速率超限/);
      assert.equal(await dialog.locator(".alertRates .tx").innerText(), "—");
      assert.equal(await combined.locator(".tx").nth(2).innerText(),"—");
      assert.equal(await combined.locator(".tx.combined").innerText(),"TX · 2 周期均值 · 20.00 Gbps");
      await page.click(".snapshotClose");
      // Onyx 107556. The first post-trigger interval exceeds 105% of line rate.
      // The three-interval mean fits and must not change the peak.
      await replay([1.995980994,1.995745153,2.409066132,1.621846605,1.980687285],
        [16.236799882,24.978379648,15.2953696,37.249640792,25.912075367]);
      assert.deepEqual(await combined.locator(".tx").allInnerTexts(),
        ["16.24 Gbps","24.98 Gbps","TX · 3 周期均值 · 24.72 Gbps"]);
      assert.equal(await combined.locator(".rx").count(),5);
      assert.match(await dialog.innerText(),/触发前 TX 峰值 24\.98 Gbps/);
      assert.match(await dialog.innerText(),/TX 全窗口均值 23\.08 Gbps/);
      assert.doesNotMatch(await dialog.innerText(),/37\.25 Gbps|25\.91 Gbps/);
      await rawTraffic.locator("summary").click();
      assert.equal(await rawTraffic.locator(".rateFlag").count(),1);
      await page.click(".snapshotClose");
      await replay([2,2,0,2,2], [16,16,0,30,26]);
      assert.equal(await combined.locator(".tx.combined").count(),0);
      assert.deepEqual(await combined.locator(".tx").allInnerTexts(),["16.00 Gbps","16.00 Gbps","—","—","26.00 Gbps"]);
      await page.click(".snapshotClose");
      assert.deepEqual(errors, []);
      return;
    }
    if (scenario === "trace-deep") {
      await go("/performance?snapshot=" + n);
      const dialog = loc("dialog.snapshot");
      for (const branch of ["1", "1.1", "1.1.1", "1.1.1.1"])
        await dialog.locator('[data-branch="' + branch + '"] > summary').click();
      const terminal = dialog.locator('.evidence').filter({has:loc('a[href*="branch=1.1.1.1.1"]')});
      await terminal.locator(".traceSupport").click();
      await terminal.locator(".traceStop").filter({hasText:"已到物理网卡"}).waitFor();
      await dialog.locator('a[href*="branch=1.1.1.1.1"]').click();
      await loc("#detail .congestedLink").waitFor();
      assert.equal(await loc("#detail .inferredLink").count(), 5);
      await page.click("#coreView");
      assert.equal(await loc('#detail svg[data-layout="3d"] .inferredLink').count(), 5);
      assert.equal(await loc("#detail .congestedLink").count(), 1);
      await page.click("#flatView");
      assert.equal(await loc("#wires tbody tr").count(), 6);
      await page.selectOption("#source", "one");
      await page.selectOption("#dest", "four");
      await loc("#routes tbody tr").first().waitFor();
      const routes = await loc("#routes").innerText();
      assert.doesNotMatch(routes, /\[SPINE-X\] → \[LEAF-C\]/);
      assert.match(routes, /\[SPINE-X\] → \[CORE\] → \[SPINE-Y\]/);
      assert.doesNotMatch(routes, /\[SPINE-X\] → \[CORE\] → \[SPINE-X\]/);
      assert.deepEqual(errors, []);
      return;
    }
    if (scenario === "trace") {
      const counts = "**/api/v1/performance/congestion";
      await page.route(counts, route => route.fulfill({
        json: { Active: 2, Valid: 20, Total: 20 },
      }));
      await go("/");
      await loc("#overviewCongestion").filter({hasText: "全网未恢复的拥塞端口 2 个"}).click();
      await loc('#history[open] #congestionOnly[aria-pressed="true"]').waitFor();
      await loc('#log [data-impact="' + n + '"]').waitFor();
      await loc("#congestionCount.hot").filter({hasText: /^2$/}).waitFor();
      await page.click("#toggle");
      assert(await loc("#congestionCount.hot").isVisible());
      await page.click("#toggle");
      await page.unroute(counts);
      await loc("#congestionCount:not(.hot)").filter({hasText: /^0$/}).waitFor();
      await go("/performance?snapshot=" + n);
      const dialog = loc("dialog.snapshot");
      await dialog.locator('[data-branch="1"] > summary').click();
      await dialog.locator('[data-branch="1.1"] > summary').click();
      await dialog.locator('[data-branch="1.1"] .traceSupport').first().click();
      await dialog.locator(".traceStop").waitFor();
      const full = dialog.locator(".snapshotFull");
      await full.click();
      await dialog.locator('.snapshotFull[aria-label="退出全屏"]').waitFor();
      assert(await dialog.locator(".snapshotView").evaluate(v =>
        v.offsetWidth >= innerWidth - 2 && v.offsetHeight >= innerHeight - 2));
      await page.keyboard.press("Escape");
      await dialog.locator('.snapshotFull[aria-label="全屏"]').waitFor();
      assert.equal(await dialog.locator(".upstream[open]").count(), 2);
      assert.equal(await dialog.locator(".portTraffic:visible").count(), 3);
      assert.match(await dialog.innerText(), /可能性 1\.1\.1.*\[ONE\] · eth0.*\[LEAF-A\]/s);
      await dialog.locator(".traceSupport").first().click();
      assert.match(await dialog.locator(".flowPath").first().innerText(), /拥塞出口/);
      assert.match(await dialog.locator(".flowPath").last().innerText(), /上游出口/);
      assert.match(await dialog.locator(".traceSupport").first().innerText(), /模型支持有贡献/);
      assert.match(await dialog.innerText(), /已到物理网卡/);
      await page.setViewportSize({width:390,height:840});
      assert(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth));
      assert.equal(await dialog.locator(".flowPath").first().evaluate(e => getComputedStyle(e).flexDirection), "column");
      assert(await dialog.locator(".portTraffic .deviceName").evaluateAll(labels =>
        labels.length > 0 && labels.every(l => getComputedStyle(l).whiteSpace === "nowrap")));
      await dialog.locator('a[href*="branch=1.1.1"]').click();
      await loc("#detail .congestedLink").waitFor();
      assert.equal(await loc("#detail .inferredLink").count(), 3);
      assert.equal(await loc("#wires tbody tr").count(), 4);
      assert.match(await loc("#portFocus").innerText(), /可能性 1\.1\.1/);
      await page.click("#flatView");
      await page.click("#orientation");
      assert.equal(await loc("#detail .inferredLink").count(), 3);
      await page.click("#portFocus > a");
      await dialog.locator('[data-branch="1"]').waitFor();
      // A device outside a saved plan must not acquire a plane or an edge.
      await mockView(view => {
        view.Devices = [
          { ID: 901, Name: "extra-host", Driver: "linux-ssh", AccessMethod: "join", ConnectionStatus: "pending", Snapshot: null },
          { ID: 902, Name: "leaf-15-7", Driver: "maipu-nss5820-54xqfp", Target:"10.10.100.7:22", Hostname:"switch", Snapshot: null },
        ];
      }, {times: 1});
      await go("/topology?device=extra-host");
      const focused = loc('#detail a[data-focus]:has([data-wiring="pending"])');
      await focused.waitFor();
      assert.match(await focused.locator("title").textContent(), /EXTRA-HOST.*待接线 · 服务器 · 无规划接线/i);
      const pendingSwitch = loc('#detail a[href*="device=leaf-15-7"]');
      const hostBox = await focused.boundingBox(), switchBox = await pendingSwitch.boundingBox();
      assert.ok(switchBox.y + switchBox.height < hostBox.y);
      for (const view of ["#flatView", "#coreView"]) {
        await page.click(view);
        assert.equal(await loc('#detail [data-wiring="pending"]').count(), 2);
        assert.equal(await pendingSwitch.locator('[data-wiring="pending"]').count(), 1);
        assert.match(await pendingSwitch.locator("title").textContent(), /switch · maipu-nss5820-54xqfp · 10\.10\.100\.7.*待接线 · 交换机/);
      }
      await pendingSwitch.click();
      assert.equal(await loc("#portFocus a").getAttribute("href"), "/switches?id=902");
      assert.equal(await loc("#wires tbody tr").count(), 0);
      assert.deepEqual(errors, []);
      console.log("Core, Spine, Leaf and terminal NIC passed");
      return;
    }
    assert.equal(await loc(".top #json").count(), 0);
    await loc(".top #reload").waitFor();
    await loc("#metrics table").first().waitFor();
    assert(await loc("#stats").isHidden());
    assert((await loc(".liveSearch svg").first().boundingBox()).width <= 20);
    await page.fill("#metricsSearch", "[NODE-1] · enp1s0f0");
    assert((await loc("#metrics tbody tr").count()) > 0);
    assert(
      (await loc("#metrics tbody tr").allInnerTexts()).every(
        (x) => x.includes("[NODE-1]") && x.includes("enp1s0f0") && !x.includes("[enp1s0f0]"),
      ),
    );
    await page.fill("#metricsSearch", "no-such-port");
    assert.equal(await loc("#metrics tbody tr").count(), 0);
    await page.fill("#metricsSearch", "");
    await loc("#notices").getByText("无损队列丢弃").first().waitFor();
    await loc("#congestionCount").filter({hasText: /^0$/}).waitFor();
    assert.equal(await loc("#congestionCount.hot").count(), 0);
    assert.match(await page.innerText("#history>summary"), /当前拥塞 0/);
    assert.match(await page.innerText("#notices"), /\[NODE-1\].*enp1s0f0/s);
    assert.equal(await page.innerText("h1"), "实时性能");
    await checkTitleIcons();
    async function checkTitleIcons() {
      const untitled = await page.evaluate(() =>
        [
          ...document.querySelectorAll(
            ".panel h2, details.panel > summary, #live summary",
          ),
        ]
          .filter((el) =>
            ["", "undefined", "null"].includes(
              el.querySelector(":scope > .panelNote")?.textContent.trim() ?? "",
            ),
          )
          .map((el) => el.textContent.trim()),
      );
      assert.deepEqual(
        untitled,
        [],
        "Missing panel descriptions on " + page.url(),
      );
      const missing = await page.evaluate(() =>
        [
          ...document.querySelectorAll(
            "h2, h3, summary, legend, article > small:first-child",
          ),
        ]
          .filter((el) => {
            if (!el.textContent.trim()) return false;
            const icons = el.querySelectorAll(":scope > svg");
            const path = icons[0]?.querySelector("path")?.getAttribute("d");
            return (
              icons.length !== 1 ||
              !path?.startsWith("M") ||
              icons[0].getAttribute("aria-hidden") !== "true"
            );
          })
          .map((el) => el.textContent.trim()),
      );
      assert.deepEqual(
        missing,
        [],
        "Missing or duplicated panel icons on " + page.url(),
      );
    }
    async function configureQoS(server) {
      if (server) {
        let reads = 0;
        await page.route(/\/api\/v1\/devices\/\d+\/qos(?:\?refresh=1)?$/, async (route) => {
          assert.equal(new URL(route.request().url()).search, reads ? "?refresh=1" : "");
          const result = await (await route.fetch()).json();
          result.Cached = reads === 0;
          result.RoCE = {};
          for (const [i, name] of Object.keys(result.Ports).entries()) {
            result.Ports[name] = { NP: reads > 0 && i === 0, RP: true, PFC: true };
            result.RoCE[name] = { ECNPriority: 3, Trust: "dscp", CMAToS: 106, CNPDSCP: 48,
              DSCPToPriority: {26: 3, 48: reads && i === 0 ? 0 : 6} };
            if (reads === 1 && i === 0) {
              result.Ports[name] = { PFC: false };
              result.RoCE[name].MissingECN = ["NP", "RP"];
            }
          }
          reads++;
          await route.fulfill({ json: result });
        }, { times: 3 });
      }
      await page.click('a[href$="tab=qos"]');
      await loc(".qos [type=submit]:enabled").waitFor();
      await checkTitleIcons();
      assert.equal(await page.inputValue(".qos [name=PFC]"), "");
      assert.equal(await page.innerText('a[href$="tab=qos"]'), "无损参数");
      const priority = ".qos [name=RDMAPriority]";
      assert.equal(await loc(".qos fieldset:has([name=RDMAPriority]) legend").innerText(), "RDMA 流量分类 / ECN");
      if (server) {
        assert.match(await page.innerText("form.qos"), /物理口（PF）.*无需配置 VLAN/s);
        const rdma = loc(".qos fieldset:has([name=RDMAPriority])");
        assert.equal(await rdma.locator("[name=NP], [name=RP]").count(), 2);
        assert.equal(await rdma.locator("[name=PFC]").count(), 0);
        assert.deepEqual(await rdma.locator("input, select").evaluateAll(els => els.map(el => el.name)),
          ["RDMAPriority", "NP", "RP"]);
        assert.match(await rdma.innerText(), /DSCP 26.*ToS 106.*enable\/3.*接收端 NP.*发送端 RP/s);
        const feedback = loc(".qos fieldset:has([name=CNPPriority])");
        assert.match(await feedback.innerText(), /DSCP 48 → UP 6.*enable\/6/s);
        assert.equal(await feedback.locator("select").count(), 0);
        const cnp = feedback.locator("[name=CNPPriority]");
        assert(await cnp.evaluate(el => el.readOnly));
        assert.equal(await cnp.inputValue(), "6");
        assert.match(await page.innerText(".qosObserved"), /RDMA DSCP 26 → UP 3.*CNP DSCP 48 → UP 6/s);
        assert.match(await page.innerText(".nodeSource"), /节点缓存/);
        assert.match(await page.innerText(".nodeCurrent"), /NP 关闭.*RP 开启.*PFC 开启/);
        assert.equal(await page.inputValue(".qos [name=NP]"), "off");
        await page.click(".qos .refresh");
        await loc(".ecnWarning").waitFor();
        assert.match(await page.innerText(".ecnWarning"), /\S+ \(NP\/RP\).*enable\/3.*PFC/);
        await loc(".ecnWarning").evaluate(warning => {
          const style = getComputedStyle(warning);
          if (!parseFloat(style.borderTopWidth) || !parseFloat(style.borderRadius) ||
              !parseFloat(style.paddingTop) || style.backgroundColor === "rgba(0, 0, 0, 0)")
            throw Error("ECN warning card is missing its border, padding or background");
          const form = warning.closest("form");
          const scope = form.querySelector(".coverage").getBoundingClientRect().left;
          const field = form.querySelector("[name=RDMAPriority]").getBoundingClientRect().left;
          const range = document.createRange();
          range.selectNodeContents(warning);
          const aligned = () => [...range.getClientRects()].every(line =>
            Math.abs(line.left - scope) < 1 && Math.abs(line.left - field) < 1);
          if (!aligned()) throw Error("ECN warning is not aligned with scope and RDMA fields");
          warning.style.maxWidth = "320px";
          if (range.getClientRects().length < 2 || !aligned()) throw Error("Wrapped ECN warning is misaligned");
          warning.style.removeProperty("max-width");
        });
        await page.click(".qos .refresh");
        await loc(".nodeCurrent").filter({ hasText: "各卡不一致" }).waitFor();
        assert(await loc(".ecnWarning").isHidden());
        assert.equal(await cnp.inputValue(), "6");
        assert.match(await page.innerText(".qosObserved"), /CNP DSCP 48 → UP 0/);
        assert.equal(await page.inputValue(".qos [name=NP]"), "");
        await page.selectOption(".qos [name=NP]", "on");
      }
      const helpLayout = await loc(".qosFields").evaluateAll((rows) => rows.map((row) => {
        const controls = [...row.querySelectorAll("select,input")].map(el => el.getBoundingClientRect());
        const hint = row.querySelector(":scope > small, .ecnHelp summary").getBoundingClientRect();
        return controls.every(c => hint.left >= c.right
          ? Math.abs(hint.top + hint.height / 2 - c.top - c.height / 2) < 1
          : hint.top >= c.bottom);
      }));
      assert.deepEqual(helpLayout, server ? [true, true, true, true] : [true, true, true]);
      const up = "3";
      assert.equal(await page.inputValue(priority), up);
      assert(await loc(priority).evaluate(el => el.readOnly));
      assert.match(await page.innerText(".qos .priorityHint"), /DSCP 26 → UP 3 → 队列 3/);
      assert.equal(await page.inputValue(".qos [name=PFC]"), "");
      if (server)
        assert.match(
          await page.innerText(".pfcTarget"),
          new RegExp("优先级 " + up),
        );
      assert.equal(await loc(".qos [name=port]").count(), 0);
      if (!server) {
        assert.equal(await loc(".qosObserved tbody tr:not([hidden])").count(), 10);
      }
      const checks = loc(".maskGrid [name=enabled]");
      const selected = () =>
        loc(".maskGrid [name=enabled]:checked").evaluateAll((xs) =>
          xs.map((x) => x.value).sort(),
        );
      let mask = null;
      if (server) {
        assert.equal(await checks.count(), 0);
        assert.equal(await loc(".qosObserved tbody tr").count(), cards * ports);
        await page.selectOption(".qos [name=RP]", "off");
      } else {
        await page.fill(".qos [name=MinKiB]", "64");
        await page.fill(".qos [name=MaxKiB]", "32");
        await page.fill(".qos [name=Probability]", "10");
        assert.equal(
          await loc("form.qos").evaluate((f) => f.checkValidity()),
          false,
        );
        await page.fill(".qos [name=MaxKiB]", "256");
        await page.selectOption(".qos [name=PFC]", "on");
        assert.equal(await page.inputValue(".qos [name=PFCPriority]"), "3");
        assert.equal(
          await loc("form.qos").evaluate((f) => f.checkValidity()),
          false,
        );
        await page.selectOption(".qos [name=PFCPriority]", "2");
        await loc('[name=pfcEnabled][value="Eth1/1"]').check();
        assert.equal(await checks.count(), 16);
        for (const [pick, count] of [
          ["none", 0],
          ["all", 16],
          ["linked", 2 * ports + 1],
        ]) {
          await page.click(".qos [data-pick=" + pick + "]");
          assert.equal((await selected()).length, count);
        }
        await loc('.maskGrid [name=enabled][value="Eth1/1"]').uncheck();
        mask = await selected();
        assert.equal(mask.length, 2 * ports);
        assert(mask.includes("Eth1/16"));
        assert(!mask.includes("Eth1/1"));
      }
      const saved = page.waitForResponse(
        (r) =>
          r.request().method() === "PUT" && r.url().includes("/api/v1/qos?"),
      );
      await page.click(".qos [type=submit]");
      const response = await saved;
      const payload = await response.json();
      const { QoS, Revision, EnabledPorts } = payload;
      assert.deepEqual(EnabledPorts, mask);
      if (!server) {
        assert.equal(payload.PFCPriority, 2);
        assert.deepEqual(payload.PFCPorts, ["Eth1/1"]);
      }
      assert.equal(payload.RDMAPriority, Number(up));
      const alias = new URL(response.url());
      assert(!alias.searchParams.has("port"));
      alias.searchParams.set("port", server ? "enp2s0f0" : "Eth1/2");
      assert.deepEqual(
        await (await page.request.get(alias.href)).json(),
        payload,
      );
      assert.equal(Revision, 1);
      assert.deepEqual(
        QoS,
        server
          ? { NP: true, RP: false }
          : {
              Marking: true,
              MinKiB: 64,
              MaxKiB: 256,
              Probability: 10,
              PFC: true,
            },
      );
      await page.reload({ waitUntil: "domcontentloaded" });
      await loc(".qos [type=submit]:enabled").waitFor();
      assert.deepEqual((await page.innerText(".qos .saved")).split("\n"), [
        "RDMA 优先级 " + up,
        server ? "NP 开启 · RP 关闭" : "ECN 开启 · 64–256 KiB · 10%",
        server ? "PFC 保持原配置" : "PFC 开启（优先级 2 · 1 个端口）",
      ]);
      assert.equal(await page.inputValue(priority), up);
      assert(await loc(".qos .preview").isHidden());
      if (!server) {
        assert.deepEqual(await selected(), mask);
        assert.equal(await page.inputValue(".qos [name=PFCPriority]"), "2");
        assert.deepEqual(
          await loc("[name=pfcEnabled]:checked").evaluateAll((xs) =>
            xs.map((el) => el.value),
          ),
          ["Eth1/1"],
        );
      }
      assert.equal(
        await page.inputValue(".qos [name=PFC]"),
        server ? "" : "on",
      );
    }
    async function add(path, name, driver) {
      await go(path);
      await page.click("#add");
      const [prefix, suffix] = name.split(/-(.*)/);
      await page.fill("#popup [name=Name]", suffix.toUpperCase());
      assert.equal(await page.innerText("#labelHint"), "[LEAF-" + suffix.toUpperCase() + "]");
      await page.selectOption("#popup select.labelPrefix", prefix);
      assert.equal(await page.innerText("#labelHint"), "[" + name.toUpperCase() + "]");
      await page.selectOption("[name=Driver]", driver);
      await page.fill("[name=Target]", name);
      await page.click("#testConnection");
      await loc("#popup [role=status]")
        .filter({ hasText: "连接成功" })
        .waitFor();
      const scanned = page.waitForResponse((r) => r.url().endsWith("/scan"));
      await page.click("#popup [type=submit]");
      const snap = await (await scanned).json();
      assert(snap.Neighbors.length);
      const row = loc("#assets tbody tr").filter({ hasText: name }).first();
      await row.locator("[data-view]:enabled").waitFor({ state: "attached" });
      const more = row.locator("[data-more]");
      assert.equal(await more.innerText(), "");
      assert.equal(await more.locator("svg").count(), 1);
      assert.match(await more.getAttribute("aria-label"), /更多操作/);
      await more.click();
      assert.equal((await row.locator(".moreMenu [data-diag]").innerText()).trim(), "实时性能");
      await row.locator("[data-view]").click();
      await loc("#popup .rack").waitFor();
      await checkTitleIcons();
      await page.click("#close");
    }
    if (scenario === "dual") {
      // Fully occupied switches still count as deployed. Two ports on
      // one card, a virtual function and a pending node add no new HCAs.
      await mockView(view => {
        for (const d of view.Devices) {
          if (!d.Driver.startsWith("linux"))
            for (const port of d.Snapshot.Interfaces) port.State = "up";
        }
        const server = view.Devices.find(d => d.Name === "node-1");
        const nic = server.Snapshot.Interfaces[0];
        server.Snapshot.Interfaces.push(
          {...nic, Name:"second-port", PCI:nic.PCI.replace(/\.0$/, ".1")},
          {...nic, Name:"vf", PCI:"0000:ff:00.0", VirtualFunction:true},
        );
        view.Devices.push({...server, ID:1001, Name:"pending", ConnectionStatus:"pending"});
      }, {times:1});
      await go("/");
      await loc(".accessNumbers").waitFor();
      assert.deepEqual(await loc(".accessNumbers strong").allTextContents(), ["1","2","2","4"]);
      assert(await loc(".expansionNumbers").isHidden());
      await loc(".accessCapacity summary").click();
      assert.deepEqual(await loc(".expansionNumbers strong").allTextContents(), ["0","0","0","0"]);
      // Adding a Leaf needs one port on A0 and two on A1. Reserve both
      // planned links even while down, and exclude unknown or busy ports.
      await mockView(view => {
        const base = view.Devices.find(d => d.Name === "spine-a0");
        view.Devices.push({...base, ID:1000, Name:"spine-a1", LLDPPeers:{},
          Snapshot:{Neighbors:[], Interfaces:Array.from({length:16}, (_,i) =>
            ({Name:"Eth1/"+(i+1), State:i === 2 ? "unknown" : i === 3 ? "up" : "down"}))}});
        view.Fabric.Switches.push({...view.Fabric.Switches.find(s => s.Name === "spine-a0"), Name:"spine-a1"});
        for (const port of [1,2]) view.Fabric.Uplinks.push({
          Leaf:"leaf-a0", Spine:"spine-a1", LeafPort:13+port, SpinePort:port,
        });
      }, {times:1});
      await go("/");
      await loc(".accessNumbers").waitFor();
      assert.deepEqual(await loc(".accessNumbers strong").allTextContents(), ["2", "2", "2", "4"]);
      await loc(".accessCapacity summary").click();
      assert.deepEqual(await loc(".expansionNumbers strong").allTextContents(), ["24", "6", "78", "102"]);
      await go("/");
      await loc("#assets .strip").waitFor();
      // Overview counts include unclassified switches and verified extra links.
      assert(await loc("#stats").isVisible());
      const totals = await loc("#stats article b").allTextContents();
      assert.deepEqual([totals[0], totals[1], totals[3]], ["3", "2", "5"]);
      assert.match(await page.innerText(".discoveryIssues summary"), /× 2/);
      assert.match(await page.innerText(".inventoryOverview"), /5 \/ 5/);
      assert.match(await loc(".roceOverview .panelNote").innerText(), /GoRoCE 规范.*固定.*不支持自定义/);
      const flow = loc(".roceFlow");
      assert.match(await flow.locator(".sender .roceData").innerText(), /RDMA.*A → B.*DSCP 26 → UP 3 → Q3/s);
      assert.match(await flow.locator(".roceSwitch").innerText(), /交换机.*Q3 拥塞.*ECN.*CE/s);
      const queues = flow.locator(".roceSwitch li");
      assert.deepEqual(await queues.locator("span").allTextContents(), ["Q0","Q1","Q2","Q3","Q4","Q5","Q6","Q7"]);
      const checkQueueLayout = async () => {
        const heading = flow.locator(".roceSwitch > strong");
        assert.match(await heading.innerText(), /交换机\s*8 个优先级队列示例/);
        const titleBox = await heading.boundingBox();
        const queueBox = await flow.locator(".roceQueues").boundingBox();
        assert(titleBox.y + titleBox.height <= queueBox.y);
        const boxes = await queues.evaluateAll(rows => rows.map(row => row.getBoundingClientRect().toJSON()));
        assert(boxes.every((box,i) => box.left === boxes[0].left && (!i || box.top >= boxes[i-1].bottom)));
        assert.equal(await flow.locator(".roceHost .roceHCA:visible").count(), 2);
        for (const side of [".sender", ".receiver"])
          assert.equal(await flow.locator(side + " .roceJack").count(), 2);
        assert.match(await queues.nth(3).innerText(), /RDMA →/);
        assert.match(await queues.nth(6).innerText(), /← CNP/);
        await page.waitForFunction(() => {
          const wires = document.querySelectorAll(".roceCables path");
          const jacks = document.querySelectorAll(".roceHost .roceJack");
          const box = document.querySelector(".roceQueues").getBoundingClientRect();
          const plugs = new Set();
          return wires.length === 4 && [...wires].every((wire, i) => {
            if (!wire.getTotalLength()) return false;
            const jack = jacks[i].getBoundingClientRect();
            const point = length => wire.getPointAtLength(length).matrixTransform(wire.getScreenCTM());
            const start = point(0), end = point(wire.getTotalLength());
            plugs.add([Math.round(end.x), Math.round(end.y)].join(","));
            return Math.abs(start.x - jack.left - jack.width / 2) < 1 &&
              Math.abs(start.y - jack.top - jack.height / 2) < 1 &&
              Math.min(Math.abs(end.x - box.left), Math.abs(end.x - box.right)) < 1 &&
              end.y > box.top && end.y < box.bottom;
          }) && plugs.size === 4;
        });
      };
      await checkQueueLayout();
      const color = el => el.evaluate(node => getComputedStyle(node).color);
      for (const label of [".roceData", ".roceFeedback"]) {
        assert(await flow.locator(label).evaluate(el => {
          const text = getComputedStyle(el.parentElement.querySelector(":scope > span"));
          return [...el.children].every(line => {
            const style = getComputedStyle(line);
            return style.color === text.color && style.fontWeight === text.fontWeight;
          });
        }));
      }
      assert.notEqual(await color(queues.nth(3)), await color(queues.nth(6)));
      assert.match(await flow.locator(".receiver").innerText(), /接收端 B.*HCA.*NP.*UP 3.*发回 CNP/s);
      assert.match(await flow.locator(".receiver .roceFeedback").innerText(), /CNP.*A ← B.*DSCP 48 → UP 6 → Q6/s);
      assert.match(await flow.locator(".sender").innerText(), /发送端 A.*HCA.*RP.*UP 3.*降低/s);
      const flowBoxes = () => flow.locator(":scope > div").evaluateAll(els =>
        els.map(el => el.getBoundingClientRect().toJSON()));
      assert.doesNotMatch(await flow.locator(".roceSwitch").innerText(), /DSCP/);
      const [sender, sw, receiver] = await flowBoxes();
      assert(sender.right <= sw.left && sw.right <= receiver.left);
      await page.setViewportSize({width:390, height:844});
      await checkQueueLayout();
      const mobile = await flowBoxes();
      assert(mobile.every((box,i) => (!i || box.top >= mobile[i-1].bottom) && box.right <= 390));
      assert(await loc(".roceOverview").evaluate(el => el.scrollWidth <= el.clientWidth));
      await page.setViewportSize({width:1366, height:900});
      const capacityBox = loc(".inventoryOverview .accessCapacity");
      const deployed = capacityBox.locator(".accessNumbers strong");
      assert.deepEqual(await deployed.allTextContents(), ["1", "2", "2", "4"]);
      await capacityBox.locator("summary").click();
      const estimates = capacityBox.locator(".expansionNumbers strong");
      // Two 16-port Leaves, three occupied ports each. Only A has a Spine.
      assert.deepEqual(await estimates.allTextContents(), ["26", "15", "225", "251"]);
      await capacityBox.locator("select").selectOption("2");
      assert.deepEqual(await estimates.allTextContents(), ["12", "15", "105", "117"]);
      assert.deepEqual(await deployed.allTextContents(), ["1", "2", "2", "4"]);
      assert.match(await capacityBox.locator("tbody").innerText(), /SPINE-A0.*15.*1.*15.*15.*7/s);
      await capacityBox.locator("summary").click();
      assert.match(await loc(".switchUsage a").first().innerText(), /LEAF-A0.*19%/s);
      await checkTitleIcons();
      assert(await loc("#settingsMenu").isHidden());
      assert.equal(await loc("#navUser bdi").innerText(), "admin");
      assert.equal(await loc("#navUser small").innerText(), "管理员");
      await page.click("#toggle");
      for (const item of ["#about", "#openAccess"]) {
        await page.click("#settings");
        await page.click(item);
        await loc("#prefTitle").waitFor();
        await checkTitleIcons();
        if (item === "#about") {
          assert(
            (await page.innerText("#prefBody")).includes(new URL(base).host),
          );
          assert.match(await page.innerText("#prefBody"), /GoRoCE .+ · go1\./);
        } else {
          const defaultRow = loc("#keyRows tbody tr").first();
          await defaultRow.filter({hasText:"默认管理员令牌"}).waitFor();
          assert.match(await defaultRow.innerText(), /有效.*管理员（固定）/s);
          assert.equal(await defaultRow.locator("button").count(), 1);
          await page.fill("#keySearch", "默认 admin");
          await defaultRow.locator("[data-default-rotate]").click();
          assert.equal(await loc("#rotateDefault input").getAttribute("type"), "password");
          await page.click("#cancelKey");
          await page.click("#newKey");
          await page.fill("#keyEditor [name=Name]", "test-key");
          const allPermissions = loc("#allPermissions");
          const downloadGrant = loc("#keyEditor [value=credential_export]");
          await allPermissions.check();
          assert.equal(await loc("#keyEditor [name=permission]:not(:checked)").count(), 0);
          assert(await downloadGrant.isChecked());
          await downloadGrant.uncheck();
          assert(await allPermissions.evaluate(el => el.indeterminate));
          await allPermissions.check();
          await allPermissions.uncheck();
          assert.equal(await loc("#keyEditor [name=permission]:checked").count(), 0);
          await page.check("#keyEditor [value=qos]");
          await page.click("#keyEditor [type=submit]");
          const token = await page.inputValue("#issuedToken");
          assert(token.startsWith("gr_"));
          await page.click("#doneKey");
          await page.click("[data-grant]");
          assert(await allPermissions.evaluate(el => el.indeterminate));
          await allPermissions.check();
          await page.click("#keyEditor [type=submit]");
          const keyRow = loc("#keyRows tbody tr").filter({hasText:"test-key"});
          await keyRow.filter({ hasText: "扫描设备" }).waitFor();
          assert.match(await keyRow.innerText(), /下载凭据/);
          await keyRow.locator("[data-grant]").click();
          assert(await allPermissions.isChecked());
          await page.click("#cancelKey");
          await keyRow.waitFor();
          assert.equal(await loc("#keyRows thead th").count(), 7);
          assert(!(await loc(".keyList").innerText()).includes(token));
          await keyRow.locator("[data-rotate]").click();
          await accept.click();
          const rotated = await page.inputValue("#issuedToken");
          assert(rotated.startsWith("gr_") && rotated !== token);
          await page.click("#doneKey");
          await keyRow.waitFor();
          assert.match(await keyRow.innerText(), /下载凭据/);
          await page.fill("#keySearch", "test-key scan");
          assert(await keyRow.isVisible());
          await page.selectOption("#keyState", "expired");
          assert(await loc("#keyEmpty").isVisible());
          await page.selectOption("#keyState", "");
          await page.click("[data-revoke]");
          assert.match(await decision.innerText(), /test-key/);
          await accept.click();
          await keyRow.filter({ hasText: "已撤销" }).waitFor();
          assert.equal(await keyRow.locator("button").count(), 0);
          assert.equal(await page.inputValue("#keySearch"), "test-key scan");
          assert.equal(await loc("#issuedToken").count(), 0);
          const stored = await page.evaluate(() =>
            JSON.stringify([localStorage, sessionStorage]),
          );
          assert(
            !stored.includes(token) &&
              !stored.includes(process.env.SCENARIO_TOKEN),
          );
        }
        await page.click("#dismiss");
      }
      await page.route("**/api/v1/tokens", route => route.fulfill({json:
        Array.from({length:12}, (_, i) => ({
          ID:i+1, Name:"example-"+(i+1), Permissions:["scan"], Created:1,
          LastUsed:0, Expires:2, Revoked:0,
        })),
      }), {times:1});
      await page.click("#settings");
      await page.click("#openAccess");
      await loc("#newKey").waitFor();
      assert.equal(await loc("#keyRows tbody tr").count(), 10);
      await page.click('#keyRows [data-page="1"]');
      assert.equal(await loc("#keyRows tbody tr").count(), 2);
      assert.equal(await loc("#keyRows [data-grant], #keyRows [data-revoke]").count(), 0);
      await page.fill("#keySearch", "#12");
      assert.equal(await loc("#keyRows tbody tr").count(), 1);
      assert.match(await loc("#keyRows tbody").innerText(), /example-12.*已过期/s);
      await page.click("#dismiss");
      await page.click("#toggle");
      for (const lang of ["en", "zh"]) {
        await page.click("#settings");
        await Promise.all([page.waitForEvent("load"), page.click("#language")]);
        await loc("#assets .strip").waitFor();
        if (lang === "en") {
          assert.equal(await page.innerText("h1"), "Dashboard");
          await page.reload();
          await loc("#assets .strip").waitFor();
          assert.equal(await page.innerText("h1"), "Dashboard");
          assert.match(await flow.locator(".sender").innerText(), /Reaction point.*RDMA data.*DSCP 26/s);
          assert.match(await flow.locator(".receiver").innerText(), /Notification point.*CNP feedback.*DSCP 48/s);
          async function checkEnglish() {
            const chinese = await page.evaluate(() =>
              [...document.querySelectorAll("body *:not(script,style)")]
                .flatMap((el) => [
                  ...[...el.childNodes]
                    .filter((n) => n.nodeType === Node.TEXT_NODE)
                    .map((n) => n.textContent),
                  ...["aria-label", "title", "placeholder"].map((k) =>
                    el.getAttribute(k),
                  ),
                ])
                .filter((t) => t && /\p{Script=Han}/u.test(t)),
            );
            assert.deepEqual([...new Set(chinese)], [], page.url());
          }
          await checkEnglish();
          await page.click("#devicesLink");
          for (const [route, name] of [
            ["servers", "node-1"],
            ["switches", "leaf-a0"],
          ]) {
            await page.click('#deviceNav a[href="/' + route + '"]');
            const link = loc("#assets a").filter({ hasText: name }).first();
            await link.waitFor();
            await checkEnglish();
            await link.click();
            await loc(".detailpage .rack").waitFor();
            await checkEnglish();
            if (route === "servers")
              assert.match(await page.innerText(".hardware"), /16 threads/);
            for (const tab of [
              route === "servers" ? "network" : "ports",
              "qos",
              "performance",
            ]) {
              await page.click('.tabs a[href$="tab=' + tab + '"]');
              await loc(
                '.tabs a[aria-current][href$="tab=' + tab + '"]',
              ).waitFor();
              if (tab === "network" || tab === "ports") {
                assert.match(await page.innerText(".detailCard thead"), /LLDP neighbor \/ port/);
                const neighbor = loc(".detailCard .lldpDetails").first();
                assert.equal(await neighbor.innerText(), "Neighbor");
                await neighbor.click();
                assert.equal(await loc(".lldpDialog h2").innerText(), "Neighbor");
                assert.match(await loc(".lldpProof").innerText(), /Local report.*Inventory name.*Peer report/s);
                assert.match(await loc(".lldpRule").innerText(), /MAC addresses are not used/);
                await page.keyboard.press("Escape");
              }
              if (tab === "network") {
                await loc(".addNet").first().click();
                await checkEnglish();
                await loc(".removeNet").first().click();
              }
              if (tab === "qos")
                await loc(".qos [type=submit]:enabled").waitFor();
              if (tab === "performance")
                await loc("#metrics tbody tr").first().waitFor();
              await checkEnglish();
            }
          }
          await page.click('nav a[href="/"]');
          await loc("#assets .strip").waitFor();
          await page.click("#settings");
          assert.equal((await page.innerText("#openAudit")).trim(), "Audit");
          await page.click("#openAudit");
          assert.equal((await page.innerText("#prefTitle")).trim(), "Audit");
          await loc("#auditRows tbody tr").first().waitFor();
          await page.click("#dismiss");
        } else assert.notEqual(await page.innerText("h1"), "Dashboard");
      }
      assert(!(await page.innerText("body")).includes("LLDP"));
      await page.reload();
      await page.click("#settings");
      await loc("#sessionName").filter({ hasText: "admin" }).waitFor();
      assert(
        !(await page.evaluate(() => JSON.stringify(sessionStorage))).includes(
          process.env.SCENARIO_TOKEN,
        ),
      );
      await page.click("#openAudit");
      await loc("#auditRows tbody tr").first().waitFor();
      assert.equal((await page.innerText("#prefTitle")).trim(), "审计");
      assert.equal(await loc("#auditRows tbody tr").count(), 10);
      await page.selectOption("#auditFilters [name=period]", "24");
      await page.selectOption("#auditFilters [name=group]", "token");
      await page.fill("#auditFilters [name=q]", "test-key");
      const search = page.waitForRequest((request) => {
        const url = new URL(request.url());
        return (
          url.pathname === "/api/v1/operations" &&
          url.searchParams.get("q") === "test-key"
        );
      });
      await page.click("#auditFilters [type=submit]");
      const since = Number(
        new URL((await search).url()).searchParams.get("since"),
      );
      assert(Math.abs(Date.now() / 1000 - since - 86400) < 10);
      const issued = loc("#auditRows tbody tr")
        .filter({ hasText: "签发令牌" })
        .filter({ hasText: "test-key" })
        .first();
      await issued.locator("td").first().click();
      await loc("#auditDetail").waitFor();
      const detail = await page.innerText("#auditDetail");
      for (const text of ["审计详情 #", "token.issue", "test-key", "201", "来源 IP", "127.0.0.1", "Web"])
        assert(detail.includes(text));
      assert(!detail.includes(process.env.SCENARIO_TOKEN));
      await page.keyboard.press("Escape");
      await loc("#auditDetail").waitFor({ state: "hidden" });
      assert.equal(await loc("#auditFilters [name=q]").inputValue(), "test-key");
      await issued.locator(".auditAction").press("Enter");
      await page.click("#auditDetail button");
      assert(await issued.isVisible());
      assert(
        !(await page.innerText("#auditRows")).includes(
          process.env.SCENARIO_TOKEN,
        ),
      );
      // Simulate opening a stale zero-command row, then submitting the
      // final command and closing SSH while the detail dialog stays open.
      const op = { ID: 9001, Actor: "ops", At: 100, Action: "console.session", Target: "test", Status: 202 };
      await page.route("**/api/v1/operations?*", route => route.fulfill({json:{Items:[op]}}), {times:1});
      await page.selectOption("#auditFilters [name=group]", "console");
      await page.click("#auditFilters [type=submit]");
      const session = loc('#auditRows [aria-label*="#9001 "]');
      await session.waitFor();
      const cursors = [];
      await page.route("**/api/v1/operations?console=9001&*", route => {
        cursors.push(new URL(route.request().url()).searchParams.get("after"));
        return route.fulfill({json:cursors.length === 1
          ? {Status:202, Target:"test", Items:[{ID:41, At:101, Line:"pwd"}], After:0}
          : {Status:200, Target:"test · 3s", Items:[{ID:45, At:103, Line:"exit"}], After:0}});
      }, {times:2});
      await session.click();
      await loc(".cliAudit pre").filter({hasText:"exit"}).waitFor();
      assert.deepEqual(cursors, ["0", "41"]);
      assert.match(await page.innerText(".cliAudit pre"), /pwd\n.*exit/);
      assert.match(await page.innerText(".cliAudit strong"), /操作命令 · 2/);
      await page.click("#auditDetail button:not([hidden])");
      assert.match(await page.innerText("#auditRows"), /操作命令 · 2/);
      await page.click("#dismiss");
      await page.click("#settings");
      await page.click("#openAccess");
      await loc("#newKey").waitFor();
      await page.click("#dismiss");
      await page.click("#settings");
      await page.click("#openLogin");
      await page.click("#signOut");
      await loc("#loginForm").waitFor();
      assert.equal((await page.request.get("/api/v1/topology")).status(), 401);
      await signIn();
      await loc("#assets .strip").waitFor();
      const navigation = await loc("#navigation").elementHandle();
      assert(await loc("#deviceNav").isHidden());
      await page.click("#devicesLink");
      await loc('#deviceNav a[href="/switches"][aria-current]').waitFor();
      assert.equal(await page.innerText("h1"), "设备管理");
      const deviceNav = await loc("#deviceNav").elementHandle();
      await page.click('#deviceNav a[href="/servers"]');
      await loc('#deviceNav a[href="/servers"][aria-current]').waitFor();
      assert(await loc('main > .top + #deviceNav').isVisible());
      assert(await loc('#navigation > #devicesLink[aria-current]').isVisible());
      assert.equal(await loc('#navigation #deviceNav').count(), 0);
      assert(await deviceNav.evaluate(el =>
        el.getBoundingClientRect().top >= document.querySelector("h1").getBoundingClientRect().bottom));
      assert.equal(await loc("#navigation [aria-current]").count(), 1);
      await page.click("#toggle");
      assert(await loc("#deviceNav a[aria-current] span").isVisible());
      assert(await loc("#deviceNav a[aria-current] svg").isVisible());
      await page.click("#toggle");
      assert(await deviceNav.evaluate(el => el.isConnected));
      await page.goBack();
      await loc('#deviceNav a[href="/switches"][aria-current]').waitFor();
      await page.goForward();
      await loc('#deviceNav a[href="/servers"][aria-current]').waitFor();
      assert(await navigation.evaluate((el) => el.isConnected));
      await page.click('#assets a[href^="/servers?id="]');
      await loc(".hcaGrid").waitFor();
      const livePanel = await loc("#live").elementHandle();
      assert(await loc("#live").isHidden());
      await page.click('a[href$="tab=performance"]');
      await loc(".detailpage #metrics tbody tr").first().waitFor();
      await page.click('a[href$="tab=overview"]');
      await loc(".hcaGrid").waitFor();
      assert(await loc("#live").isHidden());
      await page.click('a[href$="tab=network"]');
      await loc(".network h2 .panelNote")
        .filter({ hasText: "每个 VLAN" })
        .waitFor();
      await page.goBack();
      await loc(".hcaGrid").waitFor();
      await page.goForward();
      await loc(".network h2").waitFor();
      assert(await livePanel.evaluate((el) => el.isConnected));
      await page.click('#deviceNav a[href="/servers"]');
      await page.click("#settings");
      await page.click("#openCredentials");
      await loc("#newCredential").waitFor();
      assert.doesNotMatch(
        await page.innerText("#credentialPanel"),
        /在节点以采集账号执行|known_hosts/,
      );
      await loc(".credentialList summary").click();
      assert.equal(await loc(".hostFingerprints thead th").count(), 5);
      assert(await loc(".hostFingerprints tbody tr").first().isVisible());
      await loc(".credentialList summary").click();
      assert(await loc("#copyInstall").isVisible());
      assert(await loc("#installCommand").isHidden());
      const pub = page.waitForEvent("download");
      await page.click("[download='goroce-controller.pub']");
      let keyText = "";
      for await (const chunk of await (await pub).createReadStream())
        keyText += chunk;
      assert.match(keyText, /^ssh-ed25519 /);
      async function checkPasswordToggle(root) {
        const field = root.locator("input[name=Secret]");
        assert.equal(await field.getAttribute("type"), "password");
        assert.equal(await field.inputValue(), "");
        await field.fill("test-only-password");
        await root.getByRole("button", {name:"显示密码"}).click();
        assert.equal(await field.getAttribute("type"), "text");
        assert.equal(await field.inputValue(), "test-only-password");
        await root.getByRole("button", {name:"隐藏密码"}).press("Enter");
        assert.equal(await field.getAttribute("type"), "password");
        assert.equal(await field.inputValue(), "test-only-password");
      }
      await page.click("#newCredential");
      await page.selectOption("#credentialForm [name=Kind]", "password");
      await page.fill("#credentialForm [name=Profile]", "lab-password");
      await page.fill("#credentialForm [name=User]", "collector");
      await checkPasswordToggle(loc("#credentialForm"));
      await page.click("#credentialForm [type=submit]");
      const passwordRow = loc(".credentialList tbody[data-credential]").filter({hasText:"lab-password"});
      await passwordRow.locator("[data-change]").click();
      await checkPasswordToggle(loc("#credentialForm"));
      await page.click("#credentialForm .actions button[type=button]");
      await passwordRow.waitFor();
      await page.click("#newCredential");
      await page.fill("#credentialForm [name=Profile]", "lab-controller");
      await page.fill("#credentialForm [name=User]", "collector");
      await page.click("#credentialForm [type=submit]");
      await loc("[data-change]").first().waitFor();
      assert.equal(await loc(".credentialList > gr-pages th").count(), 5);
      assert.match(await loc(".credentialList tbody[data-credential]").filter({hasText:"lab-controller"}).innerText(), /collector.*控制器密钥/s);
      const { privateKey } = require("node:crypto").generateKeyPairSync("ed25519");
      const keyFile = {
        name: "id_ed25519",
        mimeType: "application/octet-stream",
        buffer: Buffer.from(privateKey.export({ format: "pem", type: "pkcs8" })),
      };
      const publicKeys = new Set([keyText.trim()]);
      for (const source of ["generate", "upload"]) {
        await page.click("#newCredential");
        await page.selectOption("#credentialForm [name=Kind]", "key");
        await page.fill("#credentialForm [name=Profile]", "lab-" + source);
        await page.fill("#credentialForm [name=User]", "collector");
        await page.selectOption("#credentialForm [name=KeySource]", source);
        if (source === "upload") {
          await page.setInputFiles("#credentialForm [name=KeyFile]", {
            ...keyFile,
            name: "id_ed25519.pub",
            buffer: Buffer.from(keyText),
          });
          await page.click("#credentialForm [type=submit]");
          await loc("#credentialForm [role=alert]").filter({ hasText: "不能上传公钥" }).waitFor();
          await page.setInputFiles("#credentialForm [name=KeyFile]", keyFile);
          assert.equal(await loc("#credentialForm [name=Secret]").count(), 0);
        }
        await page.click("#credentialForm [type=submit]");
        const item = loc("#credentialPanel tbody[data-credential]").filter({ hasText: "lab-" + source });
        const link = item.locator("[data-public] a[download]");
        await link.waitFor();
        await item.locator("[data-show-key]").click();
        assert(await link.isHidden());
        await item.locator("[data-show-key]").click();
        await link.waitFor();
        const download = page.waitForEvent("download");
        await link.click();
        let pub = "";
        for await (const chunk of await (await download).createReadStream())
          pub += chunk;
        assert.match(pub, /^ssh-ed25519 [A-Za-z0-9+/=]+\n$/);
        publicKeys.add(pub.trim());
        await item.locator("[data-change]").click();
        assert.equal(await page.inputValue("#credentialForm [name=KeySource]"), "keep");
        await page.click("#credentialForm [type=submit]");
        await link.waitFor();
      }
      assert.equal(publicKeys.size, 3);
      await page.click("#exportCredentials");
      const backup = loc("#credentialExport");
      const submitBackup = backup.locator("[type=submit]");
      assert(await submitBackup.isDisabled());
      await backup.locator("[name=All]").check();
      const choices = backup.locator("[name=ID]");
      assert(await choices.count() >= 4);
      assert.equal(await backup.locator("[name=ID]:checked").count(), await choices.count());
      await choices.first().uncheck();
      assert(await backup.locator("[name=All]").evaluate(el => el.indeterminate));
      const backupToken = backup.locator("[name=Token]");
      await backupToken.fill(process.env.SCENARIO_TOKEN);
      await backup.locator("[name=Passphrase]").fill("825193");
      await backup.locator("[name=Confirm]").fill("825194");
      await submitBackup.click();
      await backup.locator("[role=alert]").filter({hasText:"两次文件口令不一致"}).waitFor();
      assert.equal(await backupToken.inputValue(), "");
      await backupToken.fill(process.env.SCENARIO_TOKEN);
      await backup.locator("[name=Confirm]").fill("825193");
      const pendingBackup = page.waitForEvent("download");
      await submitBackup.click();
      const savedBackup = await pendingBackup;
      assert.equal(savedBackup.suggestedFilename(), "goroce-credentials.zip");
      const backupChunks = [];
      for await (const chunk of await savedBackup.createReadStream()) backupChunks.push(chunk);
      const archive = Buffer.concat(backupChunks);
      assert.equal(archive.subarray(0,2).toString(), "PK");
      assert(archive.includes("credentials.csv"));
      assert(!archive.includes("test-only-password") && !archive.includes(process.env.SCENARIO_TOKEN));
      await loc("#newCredential").waitFor();
      await page.click("#dismiss");
      const headers = {Authorization: "Bearer " + process.env.SCENARIO_TOKEN};
      const issuedBackup = await page.request.post("/api/v1/tokens", {
        headers, data: {Name:"backup-only", Days:1, Permissions:["credential_export"]},
      });
      assert.equal(issuedBackup.status(), 201);
      const backupKey = await issuedBackup.json();
      const exporter = await browser.newPage({baseURL: base});
      try {
        await exporter.goto("/login");
        await exporter.fill("#token", backupKey.Token);
        await exporter.click("#loginForm [type=submit]");
        await exporter.click("#settings");
        await exporter.click("#openCredentials");
        const form = exporter.locator("#credentialExport");
        await form.locator("[name=All]").check();
        assert.equal(await exporter.locator("#newCredential, [data-change], [data-remove]").count(), 0);
        await form.locator("[name=Token]").fill(backupKey.Token);
        await form.locator("[name=Passphrase]").fill("test-archive");
        await form.locator("[name=Confirm]").fill("test-archive");
        const saved = exporter.waitForEvent("download");
        await form.locator("[type=submit]").click();
        assert.equal((await saved).suggestedFilename(), "goroce-credentials.zip");
        await form.waitFor({state:"hidden"});
      } finally {
        await exporter.close();
        await page.request.delete("/api/v1/tokens/" + backupKey.ID, {headers});
      }
      await page.route("**/api/v1/credentials", async route => {
        const json = await (await route.fetch()).json();
        const example = json.Items.find(c => c.Kind === "key");
        json.Items = [...Array.from({length:10}, (_,i) => ({...example, ID:100+i, Name:"credential-"+i})), example];
        await route.fulfill({json});
      }, {times:1});
      await page.click("#settings");
      await page.click("#openCredentials");
      const groups = loc(".credentialList > gr-pages");
      await groups.locator("[data-show-key]").first().waitFor();
      assert.equal(await groups.locator("tbody:visible").count(), 10);
      await groups.locator('[data-page="1"]').first().click();
      assert.equal(await groups.locator("tbody:visible").count(), 1);
      await groups.locator("tbody:visible [data-show-key]").click();
      const publicLink = groups.locator("[data-public] a[download]");
      await publicLink.waitFor();
      await groups.locator('[data-page="0"]').first().click();
      assert(await publicLink.isHidden());
      await page.click("#dismiss");
      await page.click("#add");
      const method = page.getByRole("combobox", { name: "接入方式" });
      assert.deepEqual(await method.locator("option").allTextContents(), ["主动加入（推荐）", "SSH 直连"]);
      assert.equal(await method.inputValue(), "join");
      assert(await loc("#popup .authFields").isHidden());
      assert.match(await page.innerText("#hint"), /Join 脚本/);
      await page.route("**/api/v1/credentials", route => route.fulfill({json: {Items:[]}}), {times:1});
      await method.selectOption({label:"SSH 直连"});
      await loc("#popup [name=Profile]").waitFor();
      assert.equal(await page.inputValue("#popup [name=Kind]"), "controller");
      assert.equal(await method.inputValue(), "ssh");
      assert(await loc("#testConnection").isVisible());
      assert.match(await page.innerText("#hint"), /无需安装 GoRoCE/);
      await method.selectOption("join");
      assert.equal(await loc("#popup [name=Kind]").count(), 0);
      assert(await loc("#testConnection").isHidden());
      await method.selectOption("ssh");
      assert.equal(await page.inputValue("#popup [name=Kind]"), "saved");
      assert.equal(await loc("#popup [name=Profile]").count(), 0);
      assert.equal(await loc("#popup [name=User]").count(), 0);
      const serverCredential = loc("#popup [name=CredentialID]");
      const savedAccount = serverCredential.locator("option").filter({hasText:"lab-password"});
      await savedAccount.waitFor({state:"attached"});
      const accountID = await savedAccount.getAttribute("value");
      await serverCredential.selectOption(accountID);
      assert.match(await serverCredential.locator("option:checked").innerText(), /lab-password.*collector/);
      assert.equal(await loc("#popup [name=Secret]").count(), 0);
      await page.selectOption("#popup [name=Kind]", "password");
      await checkPasswordToggle(loc("#popup"));
      await page.selectOption("#popup [name=Kind]", "key");
      assert.equal(await loc("#popup [data-toggle-password]").count(), 0);
      await page.fill("#popup [name=Profile]", "inline-key");
      await page.fill("#popup [name=User]", "collector");
      await page.fill("#popup [name=Port]", "2222");
      await page.click("#popup [data-generate]");
      await loc("#popup [data-public] a[download]").waitFor();
      assert.equal(await page.inputValue("#popup [name=Kind]"), "saved");
      assert.equal(await page.inputValue("#popup [name=Port]"), "2222");
      assert.match(await loc("#popup [name=CredentialID] option:checked").textContent(), /inline-key/);
      await page.click("#cancel");
      await page.click("#scripts");
      await page.fill("[name=nodes]", "3 node-3");
      const download = page.waitForEvent("download");
      await page.click("#popup [type=submit]");
      const file = await download;
      assert.equal(file.suggestedFilename(), "node-3.py");
      let raw = "";
      for await (const chunk of await file.createReadStream()) raw += chunk;
      assert(raw.startsWith("#!/usr/bin/env python3"));
      assert(raw.includes(keyText.trim()));
      assert(!raw.includes(process.env.SCENARIO_TOKEN));
      const revoke = loc('[data-cancel-script="node-3"]');
      await revoke.click();
      assert.match(await decision.innerText(), /\[NODE-3\]/);
      await accept.click();
      await revoke.waitFor({state:"detached"});
      await page.click("#close");
      // Create an empty environment in the dropdown and reuse it after reload.
      const selectEnvironment = async id => {
        await page.click("#environment");
        await page.click(`[data-env-id="${id}"]`);
        await page.waitForURL(url => (url.searchParams.get("environment") || "") === id);
      };
      await mockView(view => { view.Environments = []; }, {times: 1});
      await go("/servers");
      await page.setViewportSize({width: 390, height: 844});
      await page.click("#environment");
      assert.equal(await loc("[data-env-id]").count(), 1);
      await page.click("[data-env-add]");
      assert(await loc("#envMenu").evaluate(el => el.getBoundingClientRect().right <= innerWidth));
      await page.fill("#envMenu input", "  ");
      await page.click("#envMenu [type=submit]");
      await loc("#envMenu [role=alert]").waitFor();
      await page.fill("#envMenu input", " Stage ");
      await page.press("#envMenu input", "Enter");
      await page.waitForURL(url => url.searchParams.get("environment") === "label:Stage");
      await page.setViewportSize({width: 1366, height: 900});
      await page.reload();
      await loc('#environment[title="Stage"]').waitFor();
      assert.equal(await loc("#assets [data-select]").count(), 0);
      await page.click("#add");
      assert.equal(await page.inputValue("#popup [name=Environment]"), "Stage");
      await page.click("#cancel");
      await page.click("#environment");
      await page.click("[data-env-add]");
      await page.fill("#envMenu input", "Stage");
      await page.click("#envMenu [type=submit]");
      assert.match(await page.innerText("#envMenu [role=alert]"), /已存在/);
      await page.keyboard.press("Escape");
      await selectEnvironment("");
      // Enroll without SSH, then issue one script or a selection as a ZIP.
      const prepared = [];
      for (const name of ["node-15-3", "node-15-4"]) {
        await page.click("#add");
        assert.equal(await page.inputValue("#popup [name=AccessMethod]"), "join");
        assert(await loc("#testConnection").isHidden());
        const field = loc("#popup [name=Name]");
        assert.equal(await page.innerText("#popup .labelPrefix"), "NODE-");
        assert(await field.evaluate((e) => e.checkValidity()));
        await field.fill("001");
        assert.equal(await page.innerText("#labelHint"), "[NODE-001]");
        await field.fill("bad-id");
        assert.equal(await field.evaluate((e) => e.checkValidity()), false);
        await field.fill(prepared.length ? name : name.slice(5));
        assert.equal(await field.inputValue(), name.slice(5));
        assert.equal(await page.innerText("#labelHint"), "[" + name.toUpperCase() + "]");
        await page.fill("#popup [name=Target]", name);
        await page.click("#popup [type=submit]");
        const row = loc("#assets tr").filter({ hasText: name });
        await row.locator("[data-join]").waitFor();
        assert.match(await row.innerText(), /已录入 · 待加入/);
        prepared.push(await row.locator("[data-join]").getAttribute("data-join"));
      }
      await page.click(`[data-join="${prepared[0]}"]`);
      assert.equal(await page.inputValue("[name=nodes]"), "node-15-3 node-15-3:22");
      const single = page.waitForEvent("download");
      await page.click("#popup [type=submit]");
      assert.equal((await single).suggestedFilename(), "node-15-3.py");
      await page.click("#close");
      for (const id of prepared) await page.check(`[data-select="${id}"]`);
      assert(await loc("#batch").isDisabled());
      await page.click("#scripts");
      const batch = page.waitForEvent("download");
      await page.click("#popup [type=submit]");
      assert.equal((await batch).suggestedFilename(), "goroce-nodes.zip");
      await page.click("#close");
      // Stage devices together before wiring, then return them to automatic grouping.
      await page.click("#tagDevices");
      await loc('.envEditor option[value="Stage"]').waitFor({ state: "attached" });
      await page.fill(".envEditor input", "Stage");
      await page.click(".envEditor [type=submit]");
      await loc(".envEditor").waitFor({state:"detached"});
      await selectEnvironment("label:Stage");
      assert.equal(await loc("#assets [data-select]").count(), 2);
      assert.equal(await loc("#environment").count(), 1);
      await page.click('#deviceNav a[href="/switches"]');
      await loc('#deviceNav a[href="/switches"][aria-current]').waitFor();
      assert.equal(await loc("#assets [data-select]").count(), 0);
      await page.click('nav a[href="/topology"]');
      const isolated = loc('#detail a:has([data-wiring="pending"])');
      await isolated.first().waitFor();
      assert.equal(await loc("#pendingNodes").count(), 0);
      assert.equal(await loc(".brand #environment").getAttribute("value"), "label:Stage");
      assert.equal(await loc("#canvas [data-env-edit],#canvas #environment").count(),0);
      for (const view of ["#flatView", "#coreView", "#flatView"]) {
        await page.click(view);
        assert(await loc("#viewport").isVisible());
        assert.equal(await isolated.count(), 2);
        assert.match(await isolated.first().locator("title").textContent(), /Stage · 待接线 · 服务器 · 未扫描/);
        assert.equal(await loc("#topologyLegend").innerText(), "");
      }
      assert.equal(await loc("#detail .cable").count(),0);
      await page.click("#full");
      await loc("#canvas #environment").waitFor();
      const owner = await loc("#canvas").elementHandle();
      await selectEnvironment("");
      assert.equal(await loc("#detail .cable").count(), 5);
      assert(await loc("#viewport").isVisible());
      assert.equal(await isolated.count(), 2);
      await selectEnvironment("label:Stage");
      assert(await owner.evaluate(el => el.isConnected &&
        (document.fullscreenElement === el || el.classList.contains("expanded"))));
      assert.equal(await loc("#detail .cable").count(), 0);
      await page.click("#full");
      await loc(".brand #environment").waitFor();
      assert.equal(await loc("#environment").getAttribute("value"), "label:Stage");
      await page.click("#environment");
      await page.click('[data-env-edit="label:Stage"]');
      await page.fill("#envMenu input", "");
      await page.click("#envMenu [type=submit]");
      await page.waitForURL(url => !url.searchParams.has("environment"));
      await page.click("#environment");
      assert.equal(await loc('[data-env-id="label:Stage"]').count(), 0);
      await go("/servers");
      // The reporting switch sorts after the peer. A duplicate and a conflict add no wires.
      const huawei = view => {
        const sw = view.Devices.find(d => d.Name === "spine-a0");
        Object.assign(sw, {Hostname:"HUAWEI", Driver:"huawei-s5720s-28p-si-ac", Target:"10.10.100.103:23"});
        return sw;
      };
      await mockView(huawei, {times: 1});
      await page.click('#deviceNav a[href="/switches"]');
      const hostname = loc("#assets tbody td").filter({hasText:/^HUAWEI$/});
      await hostname.waitFor();
      assert.equal(await hostname.locator("+ td").innerText(), "huawei-s5720s-28p-si-ac");
      await mockView(view => {
        view.Fabric = { Hosts: [], Switches: [], Uplinks: [] };
        const sw = huawei(view);
        view.Devices.find(d => d.Name === "leaf-a0").Target = "[2001:db8::7]:22";
        view.Devices.find(d => d.Name === "node-1").Target = "192.0.2.8";
        view.Devices.find(d => d.Name === "node-2").Target = "compute.example.test:22";
        for (const Local of ["GE1", "GE1", "GE2"]) {
          sw.Snapshot.Neighbors.push({Local, Remote:"leaf-a0", Port:"GE3"});
          sw.LLDPPeers[Local] = {Name:"leaf-a0", Reciprocal:false, Conflict:Local === "GE2"};
        }
      }, {times: 1});
      await page.click('nav a[href="/topology"]');
      await page.click("#flatView");
      await isolated.first().waitFor();
      assert.equal(await isolated.count(), 2);
      assert.equal(await loc("#detail .cable.observed").count(), 6);
      const yellow = loc("#detail .cable.observed.oneWay");
      assert.equal(await yellow.count(), 1);
      assert.equal(await yellow.getAttribute("stroke"), "#facc15");
      for (const [label, selector] of [["单向 LLDP", ".oneWay"], ["双向确认", ":not(.oneWay)"]]) {
        const color = await loc(".cable.observed"+selector).first().getAttribute("stroke");
        const samples = loc(".linkLegend").filter({hasText:label}).locator("line");
        assert.equal(await samples.count(), 1);
        assert(await samples.evaluateAll((list,c) => list.every(l => l.getAttribute("stroke") === c),color));
      }
      assert.match(await yellow.locator("..").textContent(), /单向 LLDP.*SPINE-A0.*GE1.*→.*LEAF-A0.*GE3/);
      assert.equal(await loc(".observedMap a[data-kind=switch] text").filter({hasText:"HUAWEI · huawei-s5720s-28p-si-ac"}).count(), 1);
      assert.equal(await loc(".observedMap text").filter({ hasText: /LLDP 实测接线|Observed LLDP links/ }).count(), 0);
      for (const axis of ["x", "y"]) {
        for (const ip of ["10.10.100.103", "2001:db8::7", "192.0.2.8"]) {
          const text = loc(".observedMap a[data-kind] text").filter({hasText:ip});
          assert.equal(await text.textContent(), ip);
          assert(await text.evaluate(t => {
            const r = t.getBBox(), box = t.parentNode.querySelector("rect").getBBox();
            return r.x >= box.x && r.x+r.width <= box.x+box.width && r.y+r.height <= box.y+box.height;
          }));
        }
        const drawing = await loc("#viewport").boundingBox();
        const key = await loc("#topologyLegend").boundingBox();
        assert(key.y >= drawing.y + drawing.height - 1);
        assert.doesNotMatch(await loc("#topologyLegend").innerText(), /未分配轨道|游离节点/);
        assert.equal(await isolated.count(), 2);
        assert.equal(await loc('#detail [data-wiring="unassigned"]').count(), 0);
        assert.doesNotMatch(await loc("#detail").textContent(), /未分配轨道|R–/);
        const boxes = await loc('.observedMap a[data-kind]:not(:has([data-wiring]))').evaluateAll((links, axis) =>
          links.map(link => {
            const rect = link.querySelector("rect").getBBox();
            return {
              name: new URL(link.href.baseVal, location.href).searchParams.get("device"),
              kind: link.dataset.kind,
              start: rect[axis],
              end: rect[axis] + (axis === "x" ? rect.width : rect.height),
            };
          }), axis);
        assert.deepEqual(boxes.map(box => box.name).sort(), ["leaf-a0","leaf-b0","node-1","node-2","spine-a0"]);
        const spine = boxes.find(box => box.name === "spine-a0");
        const leaf = boxes.find(box => box.name === "leaf-a0");
        const servers = boxes.filter(box => box.kind === "server");
        assert.ok(spine.end < leaf.start);
        assert.deepEqual(servers.map(box => box.name).sort(), ["node-1", "node-2"]);
        assert.ok(servers.every(box => box.start > leaf.end));
        assert.equal(await loc(".observedMap a[href*='port='] rect").count(), 12);
        await page.click("#orientation");
      }
      assert.doesNotMatch(await loc("#detail").textContent(), /compute\.example\.test|10\.10\.100\.103:23|\[2001:db8::7\]:22/);
      await page.click("#coreView");
      const tier = role => loc('#detail a[data-role="'+role+'"]').first().evaluate(a => a.getBBox().y);
      assert(await tier("spine") < await tier("leaf"));
      const spine = loc('#detail a[data-role="spine"][href*="device=spine-a0"]');
      assert.match(await spine.locator("title").textContent(), /HUAWEI.*huawei-s5720s-28p-si-ac.*10\.10\.100\.103/);
      assert.equal(await isolated.count(), 2);
      assert.equal(await loc('#detail [data-wiring="unassigned"]').count(), 0);
      assert.doesNotMatch(await loc("#detail").textContent(), /未分配轨道|R–/);
      assert((await spine.locator("text").allTextContents()).includes("10.10.100.103"));
      assert.match(await loc("#planeLegend").textContent(), /default pannel/);
      assert.equal(await loc("#detail .cable.observed").count(), 6);
      await page.click("#flatView");
      await page.fill("#wires input[type=search]", "192.0.2.8");
      const matches = await loc("#wires tbody tr").allInnerTexts();
      assert(matches.length > 0 && matches.every(row => row.includes("192.0.2.8")));
      await loc(".observedMap a[data-kind][href$='device=spine-a0'] rect").click();
      assert.match(await loc("#wires h2").first().innerText(), /SPINE-A0.*10\.10\.100\.103/);
      assert.match(await loc("#portFocus").innerText(), /SPINE-A0.*10\.10\.100\.103/);
      await loc(".observedMap a[href*='port=GE3'] rect").click();
      assert.match(await loc("#portFocus").innerText(), /GE3.*2001:db8::7.*←.*GE1.*10\.10\.100\.103/);
      assert.deepEqual(await loc("#wires tbody td small").allTextContents(), ["10.10.100.103", "2001:db8::7"]);
      assert.match(await loc("#portFocus").innerText(), /单向 LLDP.*GE3.*←.*GE1/);
      assert.equal(await yellow.getAttribute("stroke-opacity"), "1");
      assert.equal(await loc("#wires tbody tr").count(), 1);
      assert.match(await loc("#wires tbody tr").innerText(), /单向 LLDP/);
      await page.click("#reset");
      await page.click("#recompute");
      await loc("#detail .cable.access").first().waitFor({ state: "attached" });
      assert.equal(await isolated.count(), 2);
      assert.match(await isolated.filter({hasText:"NODE-15-3"}).locator("title").textContent(), /待接线 · 服务器 · 未扫描/);
      assert(await loc("#stats").isHidden());
      assert(await loc("#openTasks").isVisible());
      assert(await loc("#reload").isVisible());
      assert.equal(await loc("#detail .cable.observed").count(), 2);
      assert.equal(await loc("#detail .cable").count(), 5);
      await page.selectOption("#plane", "A");
      assert.equal(await isolated.count(), 0);
      await page.click("#coreView");
      assert.equal(await loc("#detail [data-wiring]").count(), 0);
      await page.click("#flatView");
      assert.equal(await loc("#detail .cable.observed").count(),0);
      assert.equal(await loc("#topologyLegend").innerText(),"");
      await page.selectOption("#device", "leaf-b0");
      assert.equal(await page.inputValue("#plane"), "");
      assert.match(await loc("#portFocus a").getAttribute("href"), /^\/switches\?id=/);
      assert.equal(await loc("#wires tbody tr").count(), 2);
      await loc(".observedMap a[href*='port=Eth1%2F1'] rect").first().click();
      assert.equal(await loc("#wires tbody tr").count(), 1);
      const inventory = async () => (await page.request.get("/api/v1/devices")).json();
      const serverID = (await inventory()).find(d => d.Name === "node-1").ID;
      const nicURL = "/servers?id=" + serverID + "&tab=network&port=enp2s0f0";
      assert.equal(await loc("#wires tbody .nicLink").getAttribute("href"), nicURL);
      await loc(`.observedMap a[href="${nicURL}"] rect`).click();
      await loc(".detailCard tr[aria-current=true]").waitFor();
      assert.equal(await loc(".detailCard tr[aria-current=true] .portName").first().innerText(), "enp2s0f0");
      assert.equal(new URL(page.url()).searchParams.get("id"), String(serverID));
      await page.goBack();
      await isolated.filter({hasText:"NODE-15-3"}).locator('[data-wiring="pending"]').click();
      assert.equal(await page.inputValue("#device"), "node-15-3");
      assert.equal(await loc("#portFocus a").getAttribute("href"), "/servers?id=" + prepared[0]);
      await page.click("#portFocus > a");
      await loc(".detailNav [data-join]").waitFor();
      assert.equal(await loc(".detailNav [data-scan]").count(), 0);
      await page.click('.tabs a[href$="tab=planning"]');
      await page.click("#newPlanPort");
      await page.fill("#planPortForm [name=Name]", "enp1s0f0");
      // Even before Join, enrolled peers and their own ports are searchable.
      await page.fill("#planRemote", "LEAF-A0");
      assert.match(await loc('#choicesRemote [data-value="leaf-a0"]').innerText(), /\[LEAF-A0\]/);
      await page.click('#choicesRemote [data-value="leaf-a0"]');
      assert.equal(await page.inputValue("#planRemote"), "leaf-a0");
      await page.click("#planPort");
      await page.click('#choicesPort [data-value="Eth1/1"]');
      assert.equal(await page.inputValue("#planPort"), "Eth1/1");
      await page.fill("#planPortForm [name=Remote]", "planned-leaf");
      assert.equal(await page.inputValue("#planPort"), "");
      assert.equal(await loc("#choicesPort [role=option]:visible").count(), 0);
      await page.fill("#planPortForm [name=Port]", "Eth1/8");
      await page.click("#planPortForm [type=submit]");
      await loc(".nodePlan tbody").filter({ hasText: "待采集" }).waitFor();
      const current = async () => (await inventory()).find(d => d.ID === Number(prepared[0]));
      const pendingNode = await current();
      assert.equal(pendingNode.Snapshot, null);
      assert.equal(pendingNode.Driver, "linux-ssh");
      assert.equal(pendingNode.AccessMethod, "join");
      assert.equal(pendingNode.ConnectionStatus, "pending");
      // Simulate a completed join for the comparison UI. Keep plan writes on the real API.
      const sample = {
        LLDP: "lldpcli", Time: new Date().toISOString(),
        Interfaces: [
          {Name:"enp1s0f0", Bond:"bond1-roce", RDMA:{Device:"mlx5_0"}, PCI:"0000:01:00.0"},
          {Name:"idle0", State:"down"}, {Name:"active0", State:"up", PCI:"0000:01:00.1"},
        ],
        Networks: [
          {Interface:"idle0", VLAN:0, MTU:1500, Up:false, Addresses:[]},
          {Interface:"bond1-roce", VLAN:0, MTU:5500, Addresses:["fe80::13/64"]},
          {Interface:"bond1-roce", VLAN:852, VLANDevice:"storage", Alias:"RoCE <A>", ConnectedRoutes:[{Destination:"9.9.9.0/24",Source:"9.9.9.13"}], MTU:5500, Up:true, Addresses:["9.9.9.13/24","fd00::13/64"]},
        ],
        Neighbors: [],
      };
      const mockJoin = devices => {
        const row = devices.find(d => d.ID === Number(prepared[0]));
        if (row) Object.assign(row, {Driver:"linux-ssh",AccessMethod:"join",ConnectionStatus:"connected",Hostname:"node-3.domain.tld",Snapshot:sample});
      };
      await mockView(view => mockJoin(view.Devices));
      await page.route("**/api/v1/devices", async route => {
        const json = await (await route.fetch()).json();
        mockJoin(json);
        await route.fulfill({json});
      });
      await page.reload();
      await loc(".nodePlan tbody").filter({ hasText: "未发现邻居" }).waitFor();
      assert.match(await loc(".detailNav [data-join]").innerText(), /下载升级脚本/);
      // Joined devices use the enrolled identity; never forward stale manual fields.
      await page.click(".detailNav [data-terminal]");
      const terminal = loc("dialog.deviceTerminal[open]");
      const authMode = terminal.locator("[name=auth]");
      assert.equal(await authMode.inputValue(), "controller");
      assert.equal(await terminal.locator("[data-manual]:visible").count(), 0);
      await authMode.selectOption("manual");
      await terminal.locator("[name=user]").fill("temporary");
      await terminal.locator("[name=password]").fill("test-only");
      await authMode.selectOption("controller");
      assert.equal(await terminal.locator("[name=password]").inputValue(), "");
      let frame;
      await page.routeWebSocket(`**/console/devices/${prepared[0]}`, ws => {
        ws.onMessage(message => {
          frame = JSON.parse(message);
          ws.close({code:4000, reason:"pty"});
        });
      });
      await terminal.locator("button[type=submit]").click();
      await terminal.locator("[role=status]").filter({hasText:"控制器密钥认证成功"}).waitFor();
      assert.equal(frame.UseControllerKey, true);
      assert.equal(frame.Protocol, "ssh");
      assert(!("User" in frame || "Password" in frame || "CredentialID" in frame));
      await terminal.locator("[data-close]").click();
      await page.click(".detailNav [data-join]");
      await loc("form").filter({hasText: "SSH 主机密钥指纹"}).waitFor();
      await page.click("#close");
      assert.match(await page.innerText("#pageDesc"), /node-3\.domain\.tld/);
      // Managed nodes outside the simulated fabric use the diagnostic clock.
      const diagURL = `**/api/v1/devices/${prepared[0]}/diagnostics`;
      const revision = (await current()).Revision;
      let tick = 0, overview = false;
      await page.route(diagURL, async route => {
        const i = tick++;
        const ports = [{...sample.Interfaces[0], State:"up", Counters:{
          rx_bytes: String(9007199254740993n + BigInt(i)*312500n),
          tx_bytes: i ? "1" : "100", np_cnp_sent: String(5*i), rp_cnp_handled: null,
          rx_prio3_bytes: String(i*31250), tx_prio3_bytes: "0",
        }}];
        if (overview) {
          ports.push({...sample.Interfaces[2], Counters:{
            rx_bytes:String(625000*i), tx_bytes:String(312500*i),
          }});
          if (i % 2) ports.reverse();
        }
        await route.fulfill({json: {
          Time: new Date(1700000000000 + i*2500).toISOString(), Revision: revision,
          Interfaces: ports,
        }});
      });
      await page.click('a[href$="tab=performance"]');
      const rates = loc(".diagPlot");
      await loc("#diagStatus").filter({hasText:"已建立基线"}).waitFor();
      assert.equal(await rates.locator(".series0 b").first().innerText(), "—");
      await rates.locator(".diagTrend").waitFor();
      assert.equal(await rates.locator(".series0 b").first().innerText(), "1 Mbit/s");
      assert.equal(await rates.locator(".trendY span").first().innerText(), "1 Mbit/s");
      assert.equal(await rates.locator(".trendY span").last().innerText(), "0");
      assert.match(await rates.locator(".trendX").innerText(), /\d\d:\d\d:\d\d/);
      assert.equal(await rates.locator(".series1 b").first().innerText(), "—");
      assert.match(await rates.innerText(), /CNP.*RP 处理.*—.*NP 发送.*2 \/s/s);
      assert.match(await rates.innerText(), /100 kbit\/s/);
      await loc(".diagPort summary").click();
      const counter = loc(".counterRows tbody tr").filter({hasText:"rx_bytes"});
      assert.equal(await counter.locator("td").nth(2).innerText(), "312,500");
      await counter.locator(".diagTrend").waitFor();
      // One physical HCA, only one RDMA marker, and an unrelated idle port.
      overview = true;
      tick = 0;
      await page.click('a[href$="tab=overview"]');
      const hca = loc(".hcaSlot");
      const total = hca.locator(".hcaTotal");
      await total.filter({hasText:"3 Mbit/s"}).waitFor();
      assert.equal(await hca.locator(".cardPort").count(), 2);
      assert.equal(await hca.locator(".diagTrend").count(), 2);
      assert.equal(await total.locator(".series1 b").innerText(), "—");
      const rx = name => hca.locator(`[data-hca-port="${name}"] + .hcaTraffic .series0 b`);
      assert.equal(await rx("enp1s0f0").innerText(), "1 Mbit/s");
      assert.equal(await rx("active0").innerText(), "2 Mbit/s");
      await total.locator(".series1 b").filter({hasText:"1 Mbit/s"}).waitFor();
      // With a common scale, the faster port's line is higher in the SVG.
      const heights = await hca.locator("path.series0").evaluateAll(nodes => nodes.map(n => n.getBBox().y));
      assert(heights[0] > heights[1]);
      assert.match(await hca.locator(".diagTrend title").last().textContent(), /2 Mbit\/s.*1 Mbit\/s/);
      // Simulate a new device, a saved policy, then a deliberately cleared one.
      const policyURL = `**/api/v1/network?id=${prepared[0]}&name=node-15-3`;
      const policy = {Revision: 0, Links: []};
      await page.route(policyURL, route => {
        assert.equal(route.request().method(), "GET");
        return route.fulfill({json: policy});
      });
      await page.click('a[href$="tab=network"]');
      await loc(".detailCard tbody tr").first().waitFor();
      await page.unroute(diagURL);
      assert.match(await page.innerText(".detailCard tbody"), /bond1-roce.*VLAN 852.*9\.9\.9\.13\/24.*fd00::13\/64/s);
      assert.match(await page.innerText(".scanCounts"), /1 个 VLAN.*3 个地址/);
      const group = loc('.netRows [data-nic="bond1-roce"]');
      await group.locator(".netLine").waitFor();
      assert.equal(await group.locator("[name=VLANDevice]").inputValue(), "storage");
      assert.match(await group.locator(".netLine .netCurrent").innerText(), /storage.*RoCE <A>/);
      assert.match(await group.innerText(), /父接口 bond1-roce/);
      assert.equal(await group.locator(".netRoutes code").innerText(), "9.9.9.0/24 dev storage proto kernel scope link src 9.9.9.13");
      assert.match(await page.innerText(".netActual"), /storage.*RoCE <A>/);
      assert.match(await page.innerText(".detailCard tbody"), /storage.*RoCE <A>/);
      assert(await loc(".detailCard .unusedNICs tbody tr").isHidden());
      assert.match(await page.innerText(".detailCard .unusedNICs summary"), /1/);
      await page.fill("#interfaceSearch", "IDLE0");
      assert(await loc(".detailCard .unusedNICs tbody tr").isVisible());
      await page.fill("#interfaceSearch", "852 9.9.9.13");
      assert.match(await loc(".detailCard tbody tr:visible").first().innerText(), /bond1-roce/);
      await page.fill("#interfaceSearch", "");
      assert(await loc(".detailCard .unusedNICs tbody tr").isHidden());
      assert(await loc(".netActual .unusedNICs tbody tr").isHidden());
      const folded = loc(".netRows .unusedNICs");
      assert.match(await folded.locator("summary").innerText(), /2.*UP 1/);
      assert(await folded.locator('[data-nic="idle0"]').isHidden());
      await folded.locator("summary").click();
      assert.equal(await folded.locator("fieldset:visible").count(), 2);
      assert.match(await page.innerText(".netCounts"), /扫描预填.*1 个 VLAN.*2 个地址/);
      assert.equal(await group.locator("[name=VLAN]").inputValue(), "852");
      assert.equal(await group.locator("[name=MTU]").inputValue(), "5500");
      assert.equal(await group.locator("[name=Up]").inputValue(), "up");
      assert.equal(await group.locator("[name=Addresses]").inputValue(), "9.9.9.13/24, fd00::13/64");
      assert.equal(await loc("form.network").getAttribute("data-dirty"), null);
      assert.doesNotMatch(await page.innerText(".netActual"), /匹配/);
      await group.locator("[name=VLAN]").fill("853");
      assert.equal(await group.locator("[name=VLANDevice]").inputValue(), "");
      assert.equal(await group.locator("[name=VLANDevice]").getAttribute("placeholder"), "bond1-roce.853");
      assert(await group.locator(".netLine .netCurrent").isHidden());
      assert.equal(await group.locator(".netRoutes").textContent(), "");
      await folded.locator('[data-nic="idle0"] .addNet').click();
      assert(await loc('.netRows > [data-nic="idle0"] .netLine').isVisible());
      policy.Revision = 1;
      policy.Links = [{Interface:"bond1-roce", VLAN:852, Up:false, MTU:9000, Addresses:["10.0.0.1/24"]}];
      await page.click(".network .reread");
      await loc(".netSave [role=status]").filter({hasText:"版本 1"}).waitFor();
      assert.equal(await group.locator("[name=Addresses]").inputValue(), "10.0.0.1/24");
      assert.equal(await group.locator("[name=Up]").inputValue(), "down");
      assert.match(await group.innerText(), /VLAN 852.*9\.9\.9\.13\/24/);
      assert.match(await page.innerText(".netActual"), /有差异/);
      policy.Revision = 2;
      policy.Links = [];
      await page.click(".network .reread");
      await loc(".netSave [role=status]").filter({hasText:"版本 2"}).waitFor();
      assert.equal(await group.locator(".netLine").count(), 0);
      assert.match(await group.innerText(), /VLAN 852/);
      const idlePort = new URL(page.url());
      idlePort.searchParams.set("port", "idle0");
      await go(idlePort.pathname + idlePort.search);
      await loc('.detailCard .unusedNICs tr[aria-current="true"]').waitFor();
      sample.Interfaces.length = 1;
      await page.unroute(policyURL);
      await page.click('a[href$="tab=planning"]');
      await loc(".nodePlan tbody").waitFor();
      sample.Neighbors.push({Local:"enp1s0f0",Remote:"real-leaf",Port:"Eth1/5"});
      sample.Interfaces.push({Name:"enp2s0f0", RDMA:{Device:"mlx5_1"}});
      sample.Neighbors.push({Local:"enp2s0f0",Remote:"other-leaf",Port:"Eth1/7"});
      await page.reload();
      await loc(".nodePlan tbody").filter({ hasText: "接线不符" }).waitFor();
      await page.click("#newPlanPort");
      await page.click("#planName");
      assert.equal(await loc("#choicesName [role=option]").count(), 1);
      await page.fill("#planName", "MLX5_1");
      await page.press("#planName", "ArrowDown");
      await page.press("#planName", "Enter");
      assert.equal(await page.inputValue("#planName"), "enp2s0f0");
      await page.click("#copyObserved");
      assert.equal(await page.inputValue("#planRDMA"), "mlx5_1");
      assert.equal(await page.inputValue("#planRemote"), "other-leaf");
      await page.click("#close");
      await page.click('[data-plan-port="0"]');
      await page.click("#planName");
      await page.press("#planName", "Escape");
      assert(await loc("#choicesName").isHidden());
      await page.click("#planRemote");
      await page.click('#choicesRemote [data-value="real-leaf"]');
      await page.click("#planPort");
      assert.equal(await loc("#choicesPort [role=option]").count(), 1);
      await page.click('#choicesPort [data-value="Eth1/5"]');
      assert.equal(await page.inputValue("#planPort"), "Eth1/5");
      await page.click("#copyObserved");
      assert.equal(await page.inputValue("#planPortForm [name=Remote]"), "real-leaf");
      assert.equal(await page.inputValue("#planPortForm [name=Port]"), "Eth1/5");
      assert.equal((await current()).Plan.Connections[0].Remote, "planned-leaf");
      await page.click("#planPortForm [type=submit]");
      await loc("#confirmPlan").waitFor();
      assert.match(await page.innerText(".confirmPlan"), /\[PLANNED-LEAF\]/);
      assert.match(await page.innerText(".confirmPlan"), /\[REAL-LEAF\]/);
      await page.click("#backToPlan");
      assert.equal((await current()).Plan.Connections[0].Remote, "planned-leaf");
      await page.click("#planPortForm [type=submit]");
      await page.click("#confirmPlan");
      await loc(".nodePlan tbody").filter({ hasText: "一致" }).waitFor();
      assert.equal((await current()).Plan.Interfaces[0].RDMA, "mlx5_0");
      assert.equal((await current()).Plan.Connections[0].Remote, "real-leaf");
      await page.unroute("**/api/v1/devices");
      await page.unroute(viewURL);
      // Dismiss from the detail page, then confirm from the inventory menu.
      const remove = loc(`[data-delete="${prepared[0]}"]`);
      await remove.click();
      assert.match(await decision.innerText(), /\[NODE-15-3\].*采集快照.*SSH/s);
      assert(await decision.locator("[data-cancel]:focus").isVisible());
      await page.keyboard.press("Escape");
      await decision.waitFor({ state: "hidden" });
      assert.equal((await current()).Plan.Connections[0].Remote, "real-leaf");
      await go("/servers");
      const more = loc(`[data-more="${prepared[0]}"]`);
      await more.click();
      await remove.click();
      await decision.locator("[data-cancel]").click();
      assert(await current());
      await more.click();
      await remove.click();
      await accept.click();
      await more.waitFor({ state: "detached" });
      assert.equal(await current(), undefined);
      await go("/servers?id=" + prepared[1]);
      await page.click(".detailNav [data-edit]");
      assert.equal(await page.inputValue("#deviceNumber"), "15-4");
      assert.equal(await page.innerText("#labelHint"), "[NODE-15-4]");
      await page.click("#cancel");
      await page.click(".detailNav [data-delete]");
      assert.match(await decision.innerText(), /\[NODE-15-4\]/);
      await accept.click();
      await page.waitForURL("/servers");
      assert(!(await inventory()).some(d => d.ID === Number(prepared[1])));
      // The missing spine leaves the B-plane interfaces unverified.
      await go("/topology");
      await page.click(".discoveryIssues summary");
      const review = loc(".discoveryIssues input[type=search]");
      await review.fill("NODE-1 enp2s0f0");
      assert.equal(await loc(".discoveryIssues tbody tr").count(), 1);
      assert.match(await page.innerText(".discoveryIssues tbody"), /缺少可确认/);
      assert.match(
        await loc(".discoveryIssues tbody a").first().getAttribute("href"),
        /port=enp2s0f0/,
      );
      await page.click("#neighborReports summary");
      await page.fill("#neighborReports input[type=search]", "leaf-b0 未匹配");
      assert((await loc("#neighborReports tbody tr").count()) > 0);
      assert.equal(await review.inputValue(), "NODE-1 enp2s0f0");
      await review.fill("no-such-device");
      assert.equal(await loc(".discoveryIssues tbody tr").count(), 0);
      assert.match(await page.innerText(".discoveryIssues [role=status]"), /没有匹配/);
      await review.fill("");
      assert((await loc(".discoveryIssues tbody tr").count()) > 1);
      await add("/switches", "spine-b0", "fakenos");
      await page.click("#add");
      const driverChoices = await loc("#popup [name=Driver] option").allTextContents();
      assert(!driverChoices.some(label => /[\u4e00-\u9fff]/.test(label)));
      await page.selectOption("#popup [name=Driver]", "networkos-e550-24t16x");
      assert.match(await page.innerText("#popup #hint"), /E550 24T16X.*只读.*40/);
      await page.selectOption("#popup [name=Driver]", "h3c-comware7");
      assert.match(await page.innerText("#popup #hint"), /S6520.*S7503.*S5560X.*MSR36-40.*WX2510H/);
      assert.deepEqual(await loc("#popup [name=Kind] option").evaluateAll(opts => opts.map(o => o.value)), ["local", "saved"]);
      await page.selectOption("#popup [name=Kind]", "saved");
      assert.equal(await loc("#popup [name=Port]").inputValue(), "22");
      assert.equal(await loc("#popup [name=Secret]").count(), 0);
      await page.selectOption("#popup [name=Driver]", "huawei-s5720s-28p-si-ac");
      const switchProtocol = loc("#popup [name=AccessMethod]");
      assert.equal(await switchProtocol.inputValue(), "ssh");
      assert.deepEqual(await switchProtocol.locator("option").allTextContents(), ["SSH", "Telnet"]);
      await switchProtocol.selectOption("telnet");
      assert.equal(await loc("#popup [name=Port]").inputValue(), "23");
      assert.equal(await loc("#popup [name=Kind]").inputValue(), "saved");
      assert.equal(await loc("#popup [name=Kind] option").count(), 1);
      assert.equal(await loc("#popup [name=Secret]").count(), 0);
      const sharedOption = loc("#popup [name=CredentialID] option").filter({hasText: "lab-password"});
      await sharedOption.waitFor({state:"attached"});
      const sharedID = await sharedOption.getAttribute("value");
      assert(sharedID);
      assert.equal(await loc("#popup [name=CredentialID] option").filter({hasText:"inline-key"}).count(), 0);
      assert.match(await loc("#popup .authHint").innerText(), /SSH.*明文/);
      await page.selectOption("#popup [name=CredentialID]", sharedID);
      await page.selectOption("#popup [name=Driver]", "maipu-nss5820-54xqfp");
      assert.equal(await switchProtocol.inputValue(), "telnet");
      await page.fill("#popup [name=Target]", "leaf-test");
      await page.fill("#popup [name=Port]", "2323");
      await page.route("**/api/v1/devices/test", async route => {
        const input = route.request().postDataJSON();
        assert.equal(input.AccessMethod, "telnet");
        assert.equal(input.Driver, "maipu-nss5820-54xqfp");
        assert.equal(input.Target, "leaf-test:2323");
        assert.equal(input.CredentialID, Number(sharedID));
        await route.fulfill({json: {Interfaces: 12, DriverMatch: "matched"}});
      }, {times:1});
      await page.click("#testConnection");
      await loc('#popup .driverMatch[data-match="matched"]').waitFor();
      await switchProtocol.selectOption("ssh");
      assert.equal(await loc("#popup .driverMatch").count(), 0);
      assert.equal(await loc("#popup [name=Kind]").inputValue(), "local");
      assert.deepEqual(await loc("#popup [name=Kind] option").evaluateAll(opts => opts.map(o => o.value)), ["local", "saved"]);
      await page.selectOption("#popup [name=Kind]", "saved");
      assert.equal(await loc("#popup [name=Port]").inputValue(), "22");
      assert.equal(await loc("#popup [name=Secret]").count(), 0);
      await sharedOption.waitFor({state:"attached"});
      assert.equal(await sharedOption.getAttribute("value"), sharedID);
      await page.selectOption("#popup [name=CredentialID]", sharedID);
      assert.match(await page.innerText("#popup #hint"), /NSS5820-54XQFP/);
      await page.selectOption("#popup [name=Driver]", "nvidia-msn2010-cb2f");
      assert.match(await page.innerText("#popup #hint"), /MSN2010-CB2F/);
      await page.selectOption("#popup [name=Driver]", "cisco-93180yc-fx3");
      assert.match(await page.innerText("#popup #hint"), /93180YC-FX3/);
      await page.selectOption("#popup [name=Kind]", "saved");
      await loc("#popup [name=CredentialID] option")
        .filter({ hasText: "inline-key" })
        .waitFor({ state: "attached" });
      const savedSwitchKey = await loc("#popup [name=CredentialID] option").filter({ hasText: "inline-key" }).getAttribute("value");
      await page.selectOption("#popup [name=CredentialID]", savedSwitchKey);
      assert.equal(await loc("#popup [name=KeyFile]").count(), 0);
      await page.fill("#popup [name=Name]", "switch-test");
      assert.equal(await loc("#popup [name=Name]").evaluate((e) => e.checkValidity()), false);
      await page.fill("#popup [name=Name]", "core-15-3");
      assert.equal(await page.inputValue("#popup select.labelPrefix"), "core");
      assert.equal(await page.inputValue("#popup [name=Name]"), "15-3");
      assert.equal(await page.innerText("#labelHint"), "[CORE-15-3]");
      await page.fill("#popup [name=Target]", "switch-test");
      await page.route("**/api/v1/devices/test", async (route) => {
        const { Credential, CredentialID, Name, Driver, AccessMethod } = route.request().postDataJSON();
        assert.equal(AccessMethod, "ssh");
        assert.equal(Driver, "cisco-93180yc-fx3");
        assert.equal(Name, "core-15-3");
        assert.equal(Credential, undefined);
        assert.equal(CredentialID, Number(savedSwitchKey));
        await route.fulfill({ json: { Interfaces: 12, ProductModel:"N9K-C93180YC-FX3", ProductVersion:"10.3(4a)", Hostname:"switch-test", DriverMatch:"matched" } });
      }, { times: 1 });
      const sshReview = { Target: "switch-test:22", Algorithm: "ssh-ed25519",
        Fingerprint: "SHA256:" + "a".repeat(43), Changed: false, Challenge: "sshReview-once" };
      const rejectSSH = (key) => page.route("**/api/v1/devices/test", route =>
        route.fulfill({ status: 502, headers: { "X-GoRoCE-Host-Key": JSON.stringify(key) },
          body: "SSH host key verification failed" }), { times: 1 });
      let approved;
      await page.route("**/api/v1/credentials/trust-host", route => {
        approved = route.request().postDataJSON();
        return route.fulfill({ status: 204 });
      }, { times: 1 });
      await rejectSSH({ ...sshReview, Changed: true, Challenge: undefined });
      await page.click("#testConnection");
      await loc("#popup .failure").filter({ hasText: "主机密钥已变化" }).waitFor();
      assert.match(errors.pop(), /devices\/test 502$/);
      assert(await decision.isHidden());
      await rejectSSH(sshReview);
      await page.click("#testConnection");
      await decision.waitFor();
      assert.match(errors.pop(), /devices\/test 502$/);
      assert((await decision.innerText()).includes(sshReview.Fingerprint));
      assert.equal(approved, undefined);
      await accept.click();
      await loc("#popup [role=status]").filter({ hasText: "连接成功" }).waitFor();
      assert.deepEqual(approved, { Target: sshReview.Target, Fingerprint: sshReview.Fingerprint, Challenge: sshReview.Challenge });
      assert.equal(await loc("#popup .switchSetupCard").count(), 2);
      const connection = loc("#popup .connectionResult");
      assert.match(await connection.innerText(), /驱动匹配/);
      assert.match(await connection.innerText(), /N9K-C93180YC-FX3/);
      assert.match(await connection.innerText(), /10\.3\(4a\)/);
      await page.fill("#popup [name=Target]", "another-switch");
      assert.equal(await connection.textContent(), "");
      await page.route("**/api/v1/devices/test", route => route.fulfill({ status:502, json:{
        DriverMatch:"mismatch", ProductModel:"N9K-C9336C-FX2", ProductVersion:"10.2(2)", ExpectedModel:"Cisco Nexus 93180YC-FX3", Error:"Unsupported model",
      }}), {times:1});
      await page.click("#testConnection");
      await connection.locator('[data-match="mismatch"]').waitFor();
      assert.match(errors.pop(), /devices\/test 502$/);
      assert.match(await connection.innerText(), /驱动不匹配/);
      assert.match(await connection.innerText(), /N9K-C9336C-FX2/);
      assert.match(await connection.innerText(), /10\.2\(2\)/);
      assert.match(await connection.innerText(), /Cisco Nexus 93180YC-FX3/);
      const setupSize = page.viewportSize();
      await page.setViewportSize({ width:390, height:844 });
      assert(await loc("#popup #body").evaluate(el => el.scrollWidth <= el.clientWidth));
      await connection.scrollIntoViewIfNeeded();
      await page.setViewportSize(setupSize);
      await page.selectOption("#popup [name=Driver]", "h3c-comware7");
      assert.equal(await connection.textContent(), "");
      await page.click("#cancel");
    }
    if (scenario === "eight") {
      await go("/");
      await page.selectOption("#usagePlane", "B");
      assert.equal(await loc(".switchUsage a").count(), 5);
      assert.equal(await loc(".switchUsage .A").count(), 0);
      const row = loc(".switchUsage a").first();
      const target = new URL(await row.getAttribute("href"), base).searchParams.get("device");
      await row.click();
      await loc("#detail svg").first().waitFor();
      assert.equal(await page.inputValue("#device"), target);
    }
    await go("/topology?view=3d");
    await loc('#detail svg[data-layout="3d"]').waitFor();
    await page.click("#flatView");
    assert.equal(await loc('#detail [data-wiring="pending"]').count(), 0);
    assert.equal(
      await loc("#neighborReports").evaluate((el) => el.open),
      false,
    );
    assert.match(await page.innerText("#wires"), /物理链路/);
    await page.click("#neighborReports summary");
    await loc("#neighborReports table").waitFor();
    const rawSearch = loc("#neighborReports input[type=search]");
    const rawCount = await loc("#neighborReports tbody tr").count();
    if (scenario === "eight")
      await page.click('#neighborReports [data-page="1"]');
    await rawSearch.fill("NODE-1 leaf-a0 enp1s0f0 已匹配");
    assert.equal(await loc("#neighborReports tbody tr").count(), 2);
    assert.match(await page.innerText("#neighborReports tbody"), /Eth1\/1/);
    await rawSearch.fill("missing-peer");
    assert.equal(await loc("#neighborReports tbody tr").count(), 0);
    await rawSearch.fill("");
    assert.equal(await loc("#neighborReports tbody tr").count(), rawCount);
    await page.click("#neighborReports summary");
    const diagram = await loc("#detail svg").first().boundingBox();
    assert(diagram.y + diagram.height <= page.viewportSize().height);
    assert(diagram.y + diagram.height <= (await loc("#live").boundingBox()).y);
    // A down sibling does not make a dual-port card free. Missing state
    // must never be counted as available capacity.
    assert.deepEqual(
      await page.evaluate(() => {
        const nic = (Name, PCI, State) => ({
          Name,
          PCI,
          State,
          RDMA: { Device: Name },
        });
        const { total, used, free, unknown } = capacity.observed(
          {
            Interfaces: [
              nic("a", "0000:01:00.0", "4: ACTIVE"),
              nic("b", "0000:01:00.1", "down"),
              nic("c", "0000:02:00.0", "2: DOWN"),
              nic("d", "0000:03:00.0", "unknown"),
              { Name: "mgmt0", State: "up" },
            ],
          },
          true,
        );
        return [total, used, free, unknown];
      }),
      [3, 1, 1, 1],
    );
    assert.equal(await loc("#plane option").count(), 3);
    assert.equal(await loc("#rail option").count(), cards + 1);
    // Plane-local Leaf/Spine networks have no shared Core.
    await page.click("#coreView");
    const spatial = loc('#detail svg[data-layout="3d"]');
    assert.equal(await spatial.locator('[data-role="node"]').count(), 2);
    assert.equal(await spatial.locator('[data-role="core"]').count(), 0);
    assert.equal(await spatial.locator(".cable.uplink").count(), cards);
    await page.selectOption("#rail", "0");
    assert.equal(await spatial.locator('[data-role="leaf"]').count(), 1);
    assert.equal(await spatial.locator('[data-role="node"]').count(), 2);
    await page.click("#flatView");
    assert.equal(await page.inputValue("#rail"), "0");
    await page.selectOption("#rail", "");
    // Both servers use the same Leaves, even in the smallest fabric.
    const hostBoxes = loc('#detail svg a[href^="/topology?device=node-"] rect');
    assert.equal(await hostBoxes.count(), 1);
    const checkRailNICs = async (r) => {
      const expected = Array.from({ length: ports }, (_, f) => `enp${r + 1}s0f${f}`);
      assert.equal(await hostBoxes.count(), 2);
      for (const node of ["node-1", "node-2"]) {
        const nics = loc(`#detail svg g:has(> a[href$="device=${node}"]) > a.nicLink`);
        assert.deepEqual(await nics.locator("text").allTextContents(), expected);
        for (const [index, name] of expected.entries()) {
          const nic = nics.nth(index);
          assert.equal(await nic.getAttribute("aria-label"), `[${node.toUpperCase()}] · ${name}`);
          assert.equal(new URL(await nic.getAttribute("href"), page.url()).searchParams.get("port"), name);
        }
      }
    };
    await page.selectOption("#rail", "0");
    await checkRailNICs(0);
    await page.selectOption("#rail", "");
    assert.equal(await hostBoxes.count(), 1, "clearing the rail restores the overview");
    await page.click("#grouping");
    assert.equal(await hostBoxes.count(), 2);
    assert.equal(await loc('#detail svg a[href$="device=node-2"] rect').count(), 1);
    const cableLayout = () => loc("#detail .cable").evaluateAll(paths =>
      paths.map(path => [path.querySelector("title").textContent, path.getAttribute("d")]).sort());
    const checkLayerZoom = async () => {
      const positions = () => loc("#detail svg[data-layout]").evaluate(svg => {
        const vertical = svg.dataset.layout === "vertical";
        return ["spine-a0", "leaf-a0", "node-1", "node-2", "leaf-b0", "spine-b0"].map(name => {
          const r = svg.querySelector(`a[href$="device=${name}"] rect`).getBoundingClientRect();
          const x = r.x + r.width/2, y = r.y + r.height/2;
          return {layer: vertical ? x : y, along: vertical ? y : x, width:r.width};
        });
      });
      const before = await positions();
      await page.click("#minus");
      const after = await positions();
      assert(after.every((p,i) => Math.abs(p.layer - before[i].layer) < 1 && p.width < before[i].width));
      assert(after[3].along - after[2].along < before[3].along - before[2].along);
      await page.click("#fit");
      const fitted = await positions();
      assert(fitted.every((p,i) => Math.abs(p.layer - before[i].layer) < 1), "fit preserves layer centers");
      await page.click("#orientation");
      await page.click("#orientation");
    };
    await checkLayerZoom();
    const expandedLayout = await cableLayout();
    for (const device of ["node-1", "leaf-a0", "spine-a0"]) {
      // The center of a server can be a clickable NIC name.
      await loc(`#detail a[href$="device=${device}"] rect`).click({position:{x:12,y:12}});
      assert.equal(await page.inputValue("#device"), device);
      assert.equal(await hostBoxes.count(), 2);
      assert.deepEqual(await cableLayout(), expandedLayout);
    }
    const ends = expandedLayout.flatMap(([, path]) =>
      [path.split(" ")[0].slice(1), path.split(" ").at(-1)]);
    assert.equal(new Set(ends).size, ends.length, "each cable has distinct endpoints");
    await page.selectOption("#device", "");
    assert.equal(await loc(".cable.access").count(), 2 * cards * ports);
    assert.equal(await loc(".cable.uplink").count(), cards);
    assert.equal(
      await loc(".cable").evaluateAll((a) =>
        a.every(
          (c) => c.getTotalLength() > 0 && !/NaN/.test(c.getAttribute("d")),
        ),
      ),
      true,
    );
    assert.match(await page.innerText("#planeLegend"), /平面 A/);
    assert.match(await page.innerText("#planeLegend"), /平面 B/);
    assert.equal(
      await loc("#detail svg").first().getAttribute("data-layout"),
      "vertical",
    );
    const iconPath = (selector) =>
      loc(selector + " svg path")
        .first()
        .getAttribute("d");
    const topologyIcon = await iconPath('#navigation a[href="/topology"]');
    const discoveryIcon = await iconPath("#neighborReports summary");
    assert(topologyIcon && discoveryIcon);
    assert.notEqual(topologyIcon, discoveryIcon);
    assert.equal(await iconPath("h1"), topologyIcon);
    assert.equal(await iconPath("#reset"), topologyIcon);
    assert.deepEqual(await loc("#canvas .roleKey span").allTextContents(), [
      "H = node", "L = Leaf", "S = Spine",
    ]);
    for (const [name, code] of [["node-1", "H"], ["leaf-a0", "L"], ["spine-a0", "S"]]) {
      assert.equal(await loc(`#device option[value="${name}"]`).textContent(), `${code} · [${name.toUpperCase()}]`);
    }
    await page.click("#orientation");
    await checkLayerZoom();
    const layers = await loc("#detail svg text").allTextContents();
    for (const label of ["H · 服务器", "L · Leaf", "S · Spine"])
      assert(layers.some((text) => text.startsWith(label)));
    const layout = await loc("#detail svg")
      .first()
      .evaluate((svg) => {
        const y = (name) =>
          svg.querySelector('a[href$="device=' + name + '"] rect').getBBox().y;
        return ["spine-a0", "leaf-a0", "node-1", "leaf-b0", "spine-b0"].map(y);
      });
    assert(
      layout.every((y, i) => !i || y > layout[i - 1]),
      "planes above and below the server row",
    );
    if (scenario === "lacp")
      assert.match(await page.innerText("#wires"), /bond0 · LACP · 活动/);
    if (scenario === "standby") {
      assert.match(await page.innerText("#wires"), /bond0 · 主备 · 备用/);
      assert.match(await page.innerText("#routes"), /主备 · 备用/);
    }
    await page.selectOption("#plane", "B");
    assert.equal(await loc("#planeLegend span").count(), 1);
    assert.match(await page.innerText("#planeLegend"), /平面 B/);
    assert.equal(await hostBoxes.count(), 2);
    assert.equal(await loc(".cable.access").count(), cards * ports);
    for (let r = 0; r < cards; r++) {
      await page.selectOption("#rail", String(r));
      await checkRailNICs(r);
      assert.equal(await page.inputValue("#plane"), r % 2 ? "B" : "A");
      assert.equal(await loc(".cable.access").count(), 2 * ports);
      assert.equal(await loc(".cable.uplink").count(), 1);
    }
    await page.click("#grouping");
    assert.equal(await hostBoxes.count(), 1);
    assert.equal(await page.inputValue("#rail"), String(cards - 1));
    await page.click("#reset");
    await page.selectOption("#device", "node-1");
    assert.equal(
      await loc('.cable.access[stroke-opacity="1"]').count(),
      cards * ports,
    );
    if (scenario === "eight") {
      await page.click("#orientation");
      const vertical = await loc("#detail svg").evaluate((svg) => {
        const x = (name) =>
          svg.querySelector('a[href$="device=' + name + '"] rect').getBBox().x;
        return (
          svg.dataset.layout === "vertical" &&
          x("leaf-a0") < x("node-1") &&
          x("node-1") < x("leaf-b0") &&
          Math.abs(
            svg.getBoundingClientRect().width -
              document.querySelector("#viewport").clientWidth,
          ) < 2
        );
      });
      assert(vertical, "vertical topology fills the viewport width");
      const originalSize = page.viewportSize();
      await page.setViewportSize({ width: 1920, height: 1080 });
      await page.waitForFunction(
        () => document.querySelector("#zoom").textContent === "100%",
      );
      await page.click("#plus");
      assert.equal(await page.innerText("#zoom"), "120%");
      await page.click("#fit");
      assert(parseInt(await page.innerText("#zoom"), 10) <= 100);
      await page.setViewportSize(originalSize);
      const diagram = await page.innerText("#detail");
      const cables = await loc(".cable.access title").allTextContents();
      for (let r = 0; r < 8; r++) {
        const nic = "enp" + (r + 1) + "s0f0";
        const leaf = "leaf-" + (r % 2 ? "b" : "a") + Math.floor(r / 2);
        assert(diagram.includes("R" + r + " · [" + leaf.toUpperCase() + "]"));
        assert(
          cables.some(
            (t) =>
              t.startsWith("[" + leaf.toUpperCase() + "] · ") &&
              t.includes(nic) &&
              t.endsWith("R" + r),
          ),
        );
      }
    }
    if (scenario === "dual" || scenario === "eight") {
      const name = scenario === "dual" ? "enp1s0f0" : "enp8s0f0";
      const nic = loc(`#detail a.nicLink[aria-label="[NODE-1] · ${name}"]`);
      assert.equal(await nic.count(), 1);
      await nic.locator("text").last().click();
      await loc(".tabs a[aria-current][href$='tab=network']").waitFor();
      assert.match(await page.innerText("h1"), /NODE-1/);
      assert.equal(await loc(".detailCard tr[aria-current=true] .portName").first().innerText(), name);
    }
    await page.click('nav a[href="/performance"]');
    await loc(
      '#navigation a[href="/performance"][aria-current=page]',
    ).waitFor();
    await page.click("#history>summary");
    await loc("#log tbody").waitFor();
    await checkTitleIcons();
    if (scenario === "dual") {
      await page.route(/\/api\/v1\/events\?type=qos/, route => route.fulfill({
        json: ["无损配置告警解除", "无损配置不一致"].map(Status => ({
          Status, Time: new Date().toISOString(), Name: "leaf-a0", Port: "Eth1/2", IsSwitch: true,
          QoSDifferences: [{Field:"Kmax", Observed:"3000", Target:"4000"}],
        })),
      }));
      await page.click("#qosOnly");
      await loc("#log tbody tr").filter({hasText:"无损配置不一致"}).waitFor();
      assert.match(await page.innerText("#log"), /无损配置告警解除.*此前差异.*无损配置不一致.*Kmax 回读 3000 KiB，目标 4000 KiB/s);
    }
    await page.click("#congestionOnly");
    await loc("#log .congestionTime").first().waitFor();
    assert.equal(await loc("#log tbody tr").count(), 2);
    assert.equal(await loc("#log time.congestionTime").count(), 2);
    assert.equal(await loc("#log .incidentState.recovered").count(), 2);
    assert.equal(await loc("#log .incidentState.active").count(), 0);
    await page.fill("#eventSearch", "持续拥塞");
    assert.equal(await loc("#log tbody tr").count(), 0);
    await page.fill("#eventSearch", "已恢复");
    assert.equal(await loc("#log tbody tr").count(), 2);
    await page.fill("#eventSearch", "");
    assert.equal(await loc("#log [data-impact]").count(), 2);
    await page.click("#congestionOnly");
    await loc("#log tbody tr").filter({hasText:"PFC 告警"}).first().waitFor();
    await page.click("#pfcOnly");
    if (scenario === "dual") {
      // Read a just-triggered event first, then let the dialog refresh from
      // the completed archive even though the live port is already clear.
      await page.route("**/api/v1/events/*", async route => {
        const json = await (await route.fetch()).json();
        json.Time = new Date().toISOString();
        json.PFCDetail.Buckets = json.PFCDetail.Buckets.slice(0, 3);
        await route.fulfill({json});
      }, {times:1});
    }
    await loc("#log [data-pfc]").first().click();
    const pfc = loc("#live dialog.snapshot");
    await pfc.locator(".pfcCycles").waitFor();
    assert.match(await pfc.innerText(), /PFC 告警详情/);
    assert.match(await pfc.innerText(), /本端方向 · 方向未知/);
    assert.match(await loc("#log").innerText(), /PFC 告警 · 方向未知/);
    assert.equal(await pfc.locator(".pfcCycles tbody tr").count(), 5);
    const trigger = await pfc.locator(".pfcCycles tbody tr").nth(2).locator("td").allTextContents();
    assert.deepEqual(trigger.slice(0, 5), ["前 1 · 触发", "1 s", "8.00 Mbps", "16.00 Mbps", "1"]);
    if (scenario === "dual") {
      assert.equal(await pfc.locator(".pfcCycles tbody tr").filter({hasText:"采样中"}).count(), 2);
      await pfc.locator(".pfcCycles tbody tr").last().filter({hasText:"16.00 Mbps"}).waitFor();
    }
    assert.equal(await pfc.locator(".impactScope").count(), 0);
    await pfc.locator(".snapshotClose").click();
    await page.click("#pfcOnly");
    await loc("#log [data-impact]").first().waitFor();
    await page.fill("#eventSearch", "leaf-b0 Eth1/16 拥塞");
    assert.equal(await loc("#log [data-impact]").count(), 1);
    assert.match(await page.innerText("#log"), /个候选入口/);
    await page.fill("#eventSearch", "[NODE-1] 拥塞");
    await loc("#log [data-impact]").click();
    const impact = loc("#live dialog");
    await impact.locator(".portDetails > summary").waitFor();
    assert.equal(await impact.locator(".portTraffic:visible").count(), 0);
    assert.equal(await impact.locator(".alertTrend .bucket:visible").count(), 5);
    await impact.locator(".portDetails > summary").click();
    await impact.locator(".portTraffic").waitFor();
    assert.equal(await impact.locator(".portTraffic tbody tr").count(), cards * ports);
    assert.match(await impact.innerText(), /服务器网卡独立收发/);
    assert.equal(await impact.locator(".ingressOption").count(), 0);
    await impact.locator(".impactScope > summary").click();
    assert.match(await impact.innerText(), /\[NODE-1\] ↔ \[NODE-2\]/);
    assert.equal(await impact.locator(".bucket").count(), 5);
    assert.equal(await impact.locator(".bucket.afterAlert").count(), 2);
    assert.match(await impact.locator(".alertTrend summary").innerText(), /触发前 3 个周期.*触发后 2 个周期/);
    const rates = impact.locator(".alertRates");
    assert.match(await impact.locator(".alertReason").innerText(), /100 Gbps/);
    assert.equal(await rates.locator(".rx").innerText(), "0.01 Gbps");
    assert.equal(await rates.locator(".tx").innerText(), "0.02 Gbps");
    assert.match(await rates.innerText(), /0.02%/);
    assert.match(await impact.locator("#impactTitle").innerText(), /\[NODE-1\]/);
    assert.match(await impact.locator(".alertReason").innerText(), /首个有效周期新增 ECN 标记即告警/);
    await impact.locator(".alertTrend > summary").click();
    assert(await impact.locator(".alertTrend .buckets").isHidden());
    await impact.locator(".alertTrend > summary").click();
    assert.equal(await impact.locator(".buckets:visible").count(), 1);
    const totals = await impact.locator(".windowTitle:has(.rx)").innerText();
    assert.match(totals, /接收总量 \(RX\) 5\.00 MB/);
    assert.match(totals, /发送总量 \(TX\) 10\.00 MB/);
    assert.match(totals, /按实际周期计算均速/);
    assert.match(totals, /触发前 TX 峰值/);
    if (scenario === "dual") {
      assert.deepEqual(await impact.locator(".pathHost small").allTextContents(), [
        "enp1s0f0", "enp1s0f0",
      ]);
      assert.equal(await impact.locator(".nicOrigin").count(), 0);
    } else {
      assert.equal(await impact.locator(".simPaths").count(), 0);
    }
    assert.match(
      await impact.innerText(),
      new RegExp((ports === 2 && scenario !== "standby" ? 2 : 1) + " 条候选路径 · 1 对主机 · 2 台服务器"),
    );
    assert.match(
      await impact.innerText(),
      ports === 2 && scenario !== "standby" ? /2 \/ 4/ : scenario === "eight" ? /1 \/ 4/ : /1 \/ 1/,
    );
    await impact.locator(".snapshotClose").click();
    assert.match(await page.innerText("#log"), /拥塞已恢复/);
    assert.doesNotMatch(await page.innerText("#log"), /PFC 告警/);
    await page.fill("#eventSearch", "");
    let log = await page.innerText("#log");
    const nextEvents = loc('#log .pager [aria-label="下一页"]:enabled');
    while (await nextEvents.isVisible()) {
      assert.equal(await loc("#log tbody tr").count(), 10);
      await nextEvents.click();
      log += "\n" + await page.innerText("#log");
    }
    for (const status of [
      "拥塞已恢复",
      "接线不符",
      "队列漂移",
      "PFC 告警",
      "无损队列丢弃",
      "未知",
      "正常",
    ])
      assert(log.includes(status), status);
    if (scenario === "dual") {
      await page.fill("#eventSearch", "[NODE-1] 拥塞");
      await loc("#log [data-impact]").click();
      assert.equal(await impact.locator(".simPaths[open]").count(), 0);
      await impact.locator("#impactTitle .topologyPort").click();
      await loc("#portFocus").waitFor();
      assert.equal(await loc("#rankFocus").count(), 0);
      assert.equal(await loc("#wires tbody tr").count(), 1);
      await go("/performance");
      await page.click("#history>summary");
      await page.fill("#eventSearch", "[NODE-1] 拥塞");
      await loc("#log [data-impact]").click();
      await impact.locator(".simPaths summary").click();
      await impact.locator(".txPath").click();
      await loc("#rankFocus").waitFor();
      await page.selectOption("#rankFocus", "0");
      assert.equal(await page.inputValue("#rankFocus"), "0");
      assert.equal(await loc("#detail .congestedLink").count(), 1);
      assert.equal(await loc("#detail .contributorLink").count(), 1);
      assert.equal(await loc("#wires tbody tr").count(), 2);
      await page.click("#portFocus > a");
      await impact.locator(".simPaths summary").click();
      await impact.locator(".txPath").click();
      await loc("#rankFocus").waitFor();
      assert.equal(await page.inputValue("#rankFocus"), "1");
      await page.selectOption("#rankFocus", "0");
      assert.equal(await loc("#detail .contributorLink").count(), 1);
      await go("/performance");
      await page.click("#history>summary");
      await loc("#log tbody").waitFor();
    }
    await page.fill("#eventSearch", "leaf-b0 Eth1/16 拥塞");
    await loc("#log [data-impact]").click();
    await impact.locator(".portDetails > summary").waitFor();
    assert.deepEqual(await impact.locator("details[open]").evaluateAll(items => items.map(el => el.className)), ["alertTrend", "portDetails"]);
    const switchPorts = impact.locator(".flowEvidence > .portDetails");
    assert(await switchPorts.locator(".portTraffic").isVisible());
    await switchPorts.locator("summary").click();
    assert(await switchPorts.locator(".portTraffic").isHidden());
    await switchPorts.locator("summary").click();
    assert.match(
      await impact.locator(".alertRates ~ .alertTrend + .flowEvidence > .windowTitle").innerText(),
      /可能的上游路径/,
    );
    assert.equal(await impact.locator(".portTraffic tbody tr").count(), 2 * ports + 1);
    const options = impact.locator(".ingressOption:visible");
    assert.equal(await options.count(), ports === 2 && scenario !== "standby" ? 3 : 2);
    assert.match(await options.first().innerText(), /可能性 1.*\[NODE-1\] · enp.*Eth.*入口平均 RX/s);
    assert.equal(await options.first().locator(".pathOutput").isVisible(), false);
    assert.match(await options.first().locator(".traceSupport").innerText(), /证据不足/);
    assert.match(await impact.locator(".snapshotMeta").innerText(), /拥塞已恢复.*确认恢复/s);
    assert.match(await impact.innerText(), /编号不代表概率/);
    assert.equal(await options.first().locator("small:visible").count(), 0);
    await options.first().locator(".traceSupport").click();
    assert.match(await options.first().innerText(), /可能性 1.*\[NODE-1\] · enp.*\[LEAF-B0\] · Eth.*⇢\s*Eth1\/16/s);
    assert.equal(await options.first().locator(".flowPath .inputTag").innerText(), "候选入口");
    assert.match(await options.first().innerText(), /其他活跃出口/);
    if (scenario === "dual") {
      // No native fullscreen in a restricted embed. Escape should only restore the dialog.
      await impact.locator(".snapshotView").evaluate(v => { v.requestFullscreen = undefined; });
      await impact.locator(".snapshotFull").click();
      await loc("dialog.snapshot.expanded").waitFor();
      await page.keyboard.press("Escape");
      await loc("dialog.snapshot:not(.expanded)").waitFor();
      assert.equal(await options.first().locator(".evidence[open]").count(), 1);
    }
    if (ports === 2 && scenario !== "standby") {
      await impact.locator(".moreInputs > summary").click();
      assert.equal(await options.count(), 4);
    }
    await impact.locator(".snapshotMeta .topologyPort").click();
    await loc("#portFocus").waitFor();
    assert.equal(await page.inputValue("#device"), "spine-b0");
    assert.equal(await page.innerText("#portFocus"), "[SPINE-B0] · Eth1/1 ↔ [LEAF-B0] · Eth1/16");
    assert.equal(await loc('#detail .cable[stroke-opacity="1"]').count(), 1);
    assert.equal(await loc("#wires tbody tr").count(), 1);
    await page.click("#reset");
    assert(await loc("#portFocus").isHidden());
    assert.equal(await page.inputValue("#device"), "");
    await go("/servers");
    const server = loc("#assets tbody tr")
      .filter({ hasText: "node-1" })
      .first();
    await server.waitFor();
    await server.locator("[data-select]").check();
    await page.fill("#deviceSearch", "NODE-2 enp1s0f0");
    assert.equal(await loc("#assets tbody tr:visible").count(), 1);
    assert(await loc("#batch").isDisabled());
    await page.fill("#deviceSearch", "absent-no-peer");
    assert.match(await page.innerText("#searchSummary"), /没有匹配/);
    await page.fill("#deviceSearch", "node-1");
    assert.equal(await loc("#assets tbody tr:visible").count(), 1);
    await page.fill("#deviceSearch", "");
    assert.match(await server.innerText(), /16 线程.*64 GiB.*256 GiB/s);
    const inventoryCells = (row, titles) => row.evaluate((tr, titles) => {
      const headers = Array.from(tr.closest("table").tHead.rows[0].cells, th => th.innerText);
      return titles.map(title => tr.cells[headers.indexOf(title)].innerText);
    }, titles);
    assert.deepEqual(
      (await inventoryCells(server, ["HCA 总数", "已使用", "空闲"])).map(Number),
      [cards, cards, 0],
    );
    await server.locator("a").first().click();
    await loc(".hcaGrid").waitFor();
    await checkTitleIcons();
    assert.equal(await loc(".hcaSlot.used").count(), cards);
    assert.equal(await loc(".cardPort").count(), cards * ports);
    assert.equal(await loc(".hardware .capacityBar").count(), 3);
    await page.click(".mounts summary");
    assert.match(await page.innerText(".mounts"), /128 GiB/);
    assert.equal(await loc('.tabs a[href$="tab=diag"]').count(), 0);
    assert.equal((await loc('.tabs a[href$="tab=performance"]').innerText()).trim(), "实时性能");
    if (scenario === "eight") {
      const routePattern = "**/api/v1/devices/*/diagnostics";
      const samples = [];
      await page.route(routePattern, async (route) => {
        const result = await (await route.fetch()).json();
        const tick = samples.length;
        samples.push(Date.now());
        result.Time = new Date(1700000000000 + 2000 * tick).toISOString();
        result.Interfaces[0].Counters = {
          rx_bytes: String(9007199254740992n + BigInt(tick)),
          tx_bytes: String(1024 * tick),
          rx_errors: tick ? "0" : "3",
          tx_errors: null,
        };
        result.Interfaces.push({ Name: "mgmt0", State: tick < 2 ? "down" : "up", Counters: {} });
        if (tick % 2) result.Interfaces.reverse();
        await route.fulfill({ json: result });
      });
      await page.click('.tabs a[href$="tab=performance"]');
      await loc("#metrics tbody tr").first().waitFor();
      assert.equal(samples.length, 0);
      await page.click("#interfaceCounters > summary");
      const nic = loc(".diagPort").filter({ hasText: "enp1s0f0" });
      await loc("#diagStatus").filter({ hasText: "已建立基线" }).waitFor();
      assert.equal(await loc(".diagPort").count(), cards * ports + 1);
      const down = loc(".diagDown");
      const mgmt = loc(".diagPort").filter({ hasText: "mgmt0" });
      assert.equal(await loc(".diagPort:visible").count(), cards * ports);
      assert.match(await down.innerText(), /Down.*1/);
      await down.locator(":scope > summary").click();
      assert.match(await mgmt.innerText(), /down.*未上报/s);
      assert.match(await nic.innerText(), /LEAF-A0.*Eth1\/1/s);
      await nic.locator("summary").click();
      const delta = (key) => nic.locator("tbody tr").filter({ hasText: key }).locator("td").nth(2);
      assert.equal(await delta("rx_bytes").innerText(), "—");
      await nic.locator(".diagPlot .diagTrend").waitFor();
      assert(await mgmt.isVisible());
      await down.locator(":scope > summary").click();
      assert.equal(await delta("rx_bytes").innerText(), "1");
      assert.equal(await delta("tx_bytes").innerText(), "1,024");
      assert.equal(await delta("rx_errors").innerText(), "—");
      assert.equal(await delta("tx_errors").innerText(), "—");
      await nic.locator('.diagPlot path[d*="L"]').first().waitFor({ state: "attached" });
      assert(await down.isHidden());
      assert(await mgmt.isVisible());
      assert.equal(await delta("rx_errors").innerText(), "0");
      assert(Math.abs(samples[2] - samples[1] - 2000) < 650);
      await page.click('.tabs a[href$="tab=network"]');
      await loc(".detailCard tbody tr").first().waitFor();
      await page.waitForTimeout(2150);
      assert.equal(samples.length, 3);
      await page.unroute(routePattern);
      await go(page.url().replace("tab=network", "tab=diag"));
      await loc('.tabs a[aria-current][href$="tab=performance"]').waitFor();
      await loc("#interfaceCounters[open] .diagPort").first().waitFor();
      await page.click('.tabs a[href$="tab=overview"]');
      await loc(".hcaGrid").waitFor();
    }
    assert.equal(await loc('.tabs a[href$="tab=lldp"]').count(), 0);
    await loc(".cardPort .peerLink")
      .filter({ hasText: "leaf-a0" })
      .first()
      .waitFor();
    const lldp = loc("dialog.lldpDialog");
    const cableButton = loc('.cardPort[data-hca-port="enp1s0f0"] .lldpDetails');
    assert.equal(await cableButton.innerText(), "邻接");
    assert.equal(await cableButton.getAttribute("aria-label"), "enp1s0f0 · 查看邻接信息");
    await cableButton.click();
    assert.equal(await lldp.locator("h2").innerText(), "邻接");
    assert.match(await lldp.innerText(), /enp1s0f0.*LEAF-A0.*Eth1\/1.*双向确认/s);
    assert.match(await lldp.locator(".lldpProof").innerText(),
      /本端上报.*leaf-a0.*Eth1\/1.*设备名称匹配.*对端上报.*node-1.*enp1s0f0/s);
    assert.match(await lldp.locator(".lldpRule").innerText(), /接口 MAC 不参与匹配/);
    await page.keyboard.press("Escape");
    if (scenario === "standby") {
      await loc('.cardPort[data-hca-port="enp1s0f1"] .lldpDetails').click();
      assert.match(await lldp.innerText(), /enp1s0f1.*LEAF-A0.*Eth1\/2.*仅对端上报/s);
      assert.match(await lldp.locator(".lldpProof").innerText(), /本端上报.*无对应记录.*对端上报.*enp1s0f1/s);
      await page.keyboard.press("Escape");
    }
    await page.click('a[href$="tab=network"]');
    const peers = loc(".detailCard .peerLink");
    assert.equal(
      await peers.count(),
      scenario === "standby" ? cards : cards * ports,
    );
    assert.match(await page.innerText(".detailCard thead"), /接线发现/);
    const legacy = new URL(page.url());
    legacy.searchParams.set("tab", "lldp");
    legacy.searchParams.set("port", "enp1s0f0");
    await go(legacy.pathname + legacy.search);
    const selectedNeighbor = loc('.detailCard tr[aria-current="true"]');
    await selectedNeighbor.waitFor();
    assert.match(
      await selectedNeighbor.innerText(),
      /enp1s0f0.*\[LEAF-A0\].*Eth1\/1/s,
    );
    await selectedNeighbor.locator(".lldpDetails").click();
    assert.match(await lldp.innerText(), /系统名称.*leaf-a0.*端口 ID.*Eth1\/1/s);
    await lldp.locator(".peerLink").click();
    await loc("h1").filter({ hasText: "[LEAF-A0]" }).waitFor();
    assert.equal(await loc('.tabs a[href$="tab=lldp"]').count(), 0);
    assert.match(await page.innerText(".detailCard thead"), /接线发现/);
    assert.equal(new URL(page.url()).searchParams.get("tab"), "ports");
    const oldSwitch = new URL(page.url());
    oldSwitch.searchParams.set("tab", "lldp");
    await go(oldSwitch.pathname + oldSwitch.search);
    await loc('.tabs a[aria-current][href$="tab=ports"]').waitFor();
    await selectedNeighbor.waitFor();
    await selectedNeighbor.locator(".lldpDetails").click();
    assert.match(await lldp.innerText(), /Eth1\/1.*NODE-1.*enp1s0f0.*双向确认/s);
    await lldp.locator("button").click();
    assert.match(
      await selectedNeighbor.innerText(),
      /Eth1\/1.*\[NODE-1\].*enp1s0f0/,
    );
    if (scenario === "lacp") {
      const checks = loc("[data-pick-port]");
      await checks.nth(0).check();
      await checks.nth(1).check();
      await page.click("[data-configure=lldp]");
      const editor = loc("#portEditor");
      await editor.locator("[name=LLDP]").selectOption("on");
      assert.equal(await editor.locator("[name=LACP],[name=Mode]").count(), 0);
      await editor.locator("[type=submit]").click();
      await editor.waitFor({state:"hidden"});
      await page.click("[data-configure=lacp]");
      await editor.locator("[name=LACP]").selectOption("active");
      await editor.locator("[name=Group]").fill("10");
      assert.equal(await editor.locator("[name=LLDP],[name=Mode]").count(), 0);
      await editor.locator("[type=submit]").click();
      await editor.waitFor({state:"hidden"});
      await page.click("[data-configure=vlan]");
      assert.equal(await editor.locator("[name=LLDP],[name=LACP]").count(), 0);
      await editor.locator("[name=Mode]").selectOption("trunk");
      await editor.locator("[name=VLANs]").fill("130-132,120");
      await editor.locator("[type=submit]").click();
      await editor.waitFor({ state: "hidden" });
      await loc(".detailCard tbody tr").first().locator(".portTarget").first().waitFor();
      await go(oldSwitch.pathname + oldSwitch.search);
      await loc("[data-port-more]:enabled").first().waitFor();
      for (const i of [0, 1]) {
        const row = loc(".detailCard tbody tr").nth(i);
        assert.match(await row.innerText(), /开启.*Active · Po10.*Trunk · 120,130-132/s);
      }
      assert.equal(await loc(".detailCard tbody tr").nth(2).locator(".portTarget").count(), 0);
      await selectedNeighbor.locator("[data-port-more]").click();
      await selectedNeighbor.locator("[data-edit-port=lacp]").click();
      await editor.locator("[data-use-target]").click();
      await editor.locator("[data-remove]").click();
      await decision.waitFor();
      await page.keyboard.press("Escape");
      await decision.waitFor({ state: "hidden" });
      assert(await editor.isVisible());
      assert.equal(await editor.locator("[name=Group]").inputValue(), "10");
      await editor.locator("[data-cancel]").click();
    }
    await selectedNeighbor.locator(".peerLink").click();
    await loc("h1").filter({ hasText: "[NODE-1]" }).waitFor();
    assert.match(await selectedNeighbor.innerText(), /enp1s0f0/);
    await page.click('a[href$="tab=performance"]');
    await loc("#metrics tbody tr").first().waitFor();
    assert.equal(await loc("#metrics tbody tr").count(), Math.min(10, cards * ports));
    await configureQoS(true);
    await page.click('a[href$="tab=network"]');
    await loc("form.network [type=submit]:enabled").waitFor();
    await checkTitleIcons();
    assert.equal(await loc('.tabs a[href$="tab=ports"]').count(), 0);
    assert.match(await page.innerText(".detailpage .detailCard"), /enp1s0f0/);
    const parents = scenario === "pair" ? cards * ports : cards;
    assert.equal(await loc(".netRows fieldset").count(), parents);
    assert.equal(
      await loc(".netRows fieldset").first().getAttribute("data-nic"),
      ports === 2 && scenario !== "pair" ? "bond0" : "enp1s0f0",
    );
    assert.equal(await loc(".netLine").count(), parents);
    assert.deepEqual(await loc(".netLine [name=VLAN]").evaluateAll(ns => ns.map(n => n.value)), Array(parents).fill("120"));
    await page.fill(".netLine [name=VLAN]", "4095");
    assert.equal(
      await loc("form.network").evaluate((f) => f.checkValidity()),
      false,
    );
    await page.fill(".netLine [name=VLAN]", "120");
    await page.fill(".netLine [name=MTU]", "9000");
    await page.selectOption(".netLine [name=Up]", "up");
    await page.fill(".netLine [name=Addresses]", "10.22.0.1/24, fd10::1/64");
    const firstParent = loc(".netRows fieldset").first();
    const parentName = await firstParent.getAttribute("data-nic");
    await firstParent.locator(".addNet").click();
    const extra = firstParent.locator(".netLine").last();
    const dev = extra.locator("[name=VLANDevice]");
    assert(await dev.isDisabled());
    await extra.locator("[name=VLAN]").fill("852");
    assert.equal(await dev.getAttribute("placeholder"), parentName + ".852");
    await dev.fill("ipsan-0");
    await extra.locator("[name=VLAN]").fill("853");
    assert.equal(await dev.inputValue(), "ipsan-0");
    await page.click("form.network [type=submit]");
    await loc("form.network [role=status]")
      .getByText("已保存", { exact: false })
      .waitFor();
    await page.reload({ waitUntil: "domcontentloaded" });
    await loc("form.network [type=submit]:enabled").waitFor();
    assert.equal(await page.inputValue(".netLine [name=VLAN]"), "120");
    assert.equal(await page.inputValue(".netLine [name=VLANDevice]"), parentName + ".120");
    assert.equal(await dev.inputValue(), "ipsan-0");
    assert.equal(
      await page.inputValue(".netLine [name=Addresses]"),
      "10.22.0.1/24, fd10::1/64",
    );
    while (await loc(".removeNet").count())
      await loc(".removeNet").first().click();
    assert.equal(await loc(".netLine").count(), 0);
    const createBond = loc("[data-create-bond]");
    if (ports === 1) {
      assert(await createBond.isDisabled());
      assert.match(await loc(".bondRule").innerText(), /未发现双口网卡/);
    } else if (scenario === "pair") {
      await createBond.click();
      const editor = loc("#bondEditor");
      const pairs = editor.locator("[name=Pair]");
      assert.equal(await pairs.count(), 2);
      assert.equal(await editor.evaluate((f) => f.checkValidity()), false);
      await editor.locator("[name=Mode]").selectOption("active-backup");
      assert.match(await editor.locator(".bondNote").innerText(), /无需配置对端聚合/);
      const primary = editor.locator("[name=Primary]");
      for (const i of [1, 0]) {
        await pairs.nth(i).check();
        assert.equal(await editor.locator("[name=Pair]:checked").count(), 1);
        assert.deepEqual(await primary.locator("option").allTextContents(),
          ["自动选择", `enp${i+1}s0f0`, `enp${i+1}s0f1`]);
      }
      await primary.selectOption("enp1s0f1");
      await editor.locator("[name=MIIMon]").fill("250");
      await editor.locator("[type=submit]").click();
      assert.equal(await loc(".netRows fieldset").count(), 3);
      await createBond.click();
      assert.equal(await pairs.count(), 1);
      assert(await pairs.first().isChecked());
      assert.match(await editor.locator(".bondMembers").innerText(), /enp2s0f0.*enp2s0f1/s);
      await editor.locator("[type=submit]").click();
      assert(await createBond.isDisabled());
      for (const name of ["bond0", "bond1"]) {
        const group = loc(`[data-nic="${name}"]`);
        await group.locator(".addNet").click();
        await group.locator("[name=VLAN]").fill("120");
      }
      await page.fill('[data-nic="bond0"] [name=Addresses]', "10.22.0.1/24");
      await page.click("form.network [type=submit]");
      await loc("form.network [role=status]").filter({hasText:"已保存"}).waitFor();
      await page.reload({waitUntil:"domcontentloaded"});
      const first = loc(".bondItem").filter({hasText:"bond0"});
      await first.locator(".bondLinks a").first().waitFor();
      assert.equal(await first.locator(".bondLinks a").count(), 2);
      assert.equal(await first.locator(".bondLinks .failure").count(), 0);
      await first.locator("[data-edit-bond]").click();
      assert.equal(await pairs.count(), 1);
      assert.equal(await primary.inputValue(), "enp1s0f1");
      assert.equal(await editor.locator("[name=MIIMon]").inputValue(), "250");
      await editor.locator("[name=Mode]").selectOption("802.3ad");
      await editor.locator("[name=Hash]").selectOption("layer2+3");
      await editor.locator("[type=submit]").click();
      assert.match(await first.innerText(), /layer2\+3/);
      await first.locator(".bondLinks .failure").filter({hasText: "缺少对端配置"}).waitFor();
      assert.equal(await page.inputValue('[data-nic="bond0"] [name=Addresses]'), "10.22.0.1/24");
      await first.locator("[data-remove-bond]").click();
      await accept.click();
      await loc('[data-nic="enp1s0f1"]').waitFor();
      assert.equal(await loc(".netRows fieldset").count(), 3);
      assert.equal(await loc(".netLine").count(), 1);
      assert(await createBond.isEnabled());
    } else {
      assert(await createBond.isDisabled());
      assert.match(await loc(".bondRule").innerText(), /没有空闲/);
      assert.equal(await loc("[data-edit-bond]:enabled").count(), cards);
    }
    await go("/switches");
    const leaf = loc("#assets tbody tr").filter({ hasText: "leaf-a0" }).first();
    await leaf.waitFor();
    await page.fill("#deviceSearch", "[spine-a0]");
    assert.equal(
      await loc("#assets tbody tr:visible")
        .first()
        .locator("a")
        .first()
        .innerText(),
      "[SPINE-A0]",
    );
    await page.fill("#deviceSearch", "LEAF-A0 node-1");
    assert.equal(await loc("#assets tbody tr:visible").count(), 1);
    await page.fill("#deviceSearch", "");
    const used = 2 * ports + 1;
    const [driver, ...counts] = await inventoryCells(leaf, ["驱动", "端口总数", "已使用", "空闲"]);
    assert.equal(driver, "fakenos");
    assert.deepEqual(
      counts.map(Number),
      [16, used, 16 - used],
    );
    await leaf.locator("a").first().click();
    await loc(".portGrid").waitFor();
    await checkTitleIcons();
    assert.equal(await loc(".socket.used").count(), used);
    assert.equal(await loc(".socket.free").count(), 16 - used);
    const portRows = () => loc(".socket").evaluateAll(ports => {
      const rows = new Map();
      for (const port of ports) {
        const top = port.getBoundingClientRect().top;
        if (!rows.has(top)) rows.set(top, []);
        rows.get(top).push(port.textContent);
      }
      return [...rows.values()];
    });
    if (scenario === "dual") {
      for (const count of [1, 15]) {
        await mockView(view => {
          const sw = view.Devices.find(d => d.Name === "leaf-a0");
          sw.Snapshot.Interfaces.length = count;
        }, { times: 1 });
        await page.reload();
        await loc(".portGrid").waitFor();
        assert.deepEqual(await portRows(), [Array.from({ length: count }, (_, i) => String(i + 1))]);
        assert.equal(await loc(".portGrid").evaluate(grid => getComputedStyle(grid).gridTemplateRows.split(" ").length), 1);
        if (count > 1) assert.equal(await loc('.portLayout [aria-pressed="true"]').getAttribute("data-rows"), "1");
      }
      await page.reload();
      await loc(".portGrid").waitFor();
    }
    assert.deepEqual(await portRows(), [
      ["1","3","5","7","9","11","13","15"],
      ["2","4","6","8","10","12","14","16"],
    ]);
    await loc(".socket").first().click();
    await page.click('.portLayout [data-rows="4"]');
    assert.deepEqual(await portRows(), [
      ["1","5","9","13"], ["2","6","10","14"],
      ["3","7","11","15"], ["4","8","12","16"],
    ]);
    assert.equal(await loc(".socket.selected").getAttribute("data-socket"), "Eth1/1");
    assert.match(await page.innerText(".portHint"), /\[NODE-1\].*enp1s0f0/);
    await loc(".portHint .lldpDetails").click();
    assert.match(await lldp.innerText(), /Eth1\/1.*NODE-1.*enp1s0f0/s);
    await page.keyboard.press("Escape");
    await page.setViewportSize({ width: 390, height: 830 });
    assert.equal((await portRows()).length, 4);
    await page.click('.portLayout [data-rows="1"]');
    assert.deepEqual(await portRows(), [Array.from({length:16}, (_, i) => String(i + 1))]);
    assert(await loc(".portGrid").evaluate(grid => grid.scrollWidth > grid.clientWidth));
    assert.equal(await loc(".socket.selected").getAttribute("data-socket"), "Eth1/1");
    await page.reload();
    await loc('.portLayout [data-rows="1"][aria-pressed="true"]').waitFor();
    assert.equal((await portRows()).length, 1);
    await page.click('.portLayout [data-rows="2"]');
    assert.equal((await portRows()).length, 2);
    assert(
      await page.evaluate(
        () =>
          document.querySelector(".rack").getBoundingClientRect().right <=
          innerWidth,
      ),
    );
    await configureQoS(false);
    if (scenario === "dual") {
      // An Onyx read must take precedence over the saved simulation target.
      const devices = await (await page.request.get("/api/v1/devices")).json();
      const sw = devices.find((d) => d.Name === "leaf-a0");
      sw.Driver = "onyx-ssh";
      sw.CredentialID = 1;
      sw.Snapshot.Interfaces.at(-1).MAC = "02:11:22:33:44:ff";
      sw.Snapshot.Interfaces.at(-1).Description = "rack 7 <storage>";
      sw.QoSAlerts = {"Eth1/2": [{Field:"Kmax", Observed:"3000", Target:"4000"}]};
      await mockView(view => { view.Devices = devices; });
      const checkProtocol = async (protocol) => {
        await go(`/switches?id=${sw.ID}`);
        const field = loc('.detailCard dt:text-is("管理方式") + dd');
        assert.equal(await field.innerText(), protocol);
        assert((await page.innerText("#pageDesc")).includes(`${protocol} · ${sw.Target}`));
      };
      await checkProtocol("SSH");
      const lldpURL = `**/api/v1/devices/${sw.ID}/ports/lldp/`;
      let lldpBefore = { Global: true, Ports: { "Eth1/1": {LLDP:"rx"} } };
      let lldpCommits = 0;
      await page.route(lldpURL + "read", route => route.fulfill({ json: lldpBefore }));
      await page.route(lldpURL + "apply", route => {
        const req = route.request().postDataJSON();
        assert.deepEqual(req.Ports, ["Eth1/1"]);
        assert.equal(req.DeviceRevision, sw.Revision);
        if (req.Confirm) {
          assert.equal(req.Digest, "b".repeat(64));
          if (++lldpCommits === 1) return route.fulfill({status:502,
            body:"交换机拒绝执行「lldp」，请核对登录账号的角色和命令授权。已停止下发，请重新回读\nYou may not be authorized to perform this operation, please check it."});
          return route.fulfill({json:{Global:true, Ports:{"Eth1/1":{LLDP:"on"}}}});
        }
        return route.fulfill({json:{...lldpBefore, Commands:[...(lldpBefore.Global ? [] : ["lldp"]),"interface ethernet 1/1","lldp transmit","exit"], Digest:"b".repeat(64)}});
      });
      await go(`/switches?id=${sw.ID}&tab=ports`);
      const search = loc("#interfaceSearch");
      await search.fill("rack 7");
      assert.equal(await loc(".interfaceDescription:visible").first().innerText(), "rack 7 <storage>");
      await search.fill("0211-2233-44FF");
      assert((await page.innerText("#pageDesc")).includes(`SSH · ${sw.Target}`));
      const matched = loc(".detailCard tbody tr:visible");
      assert.equal(await matched.count(), 1);
      assert.equal(await matched.locator(".portName").first().textContent(), sw.Snapshot.Interfaces.at(-1).Name);
      await page.click("[data-page-pick]");
      assert.equal(await loc("[data-pick-port]:checked").count(), 1);
      await search.fill("no-such-port");
      assert.equal(await matched.count(), 0);
      assert.equal(await loc("[data-pick-port]:checked").count(), 0);
      await search.fill("");
      assert.equal(await matched.count(), Math.min(10, sw.Snapshot.Interfaces.length));
      const lldpCell = loc("[data-port-value]").first();
      await loc("[data-pick-port]").first().check();
      await page.click("[data-configure=lldp]");
      await loc("#portEditor .portReading").filter({hasText:"仅接收"}).waitFor();
      assert(await loc("[data-apply-lldp]").isDisabled());
      await page.selectOption("#portEditor [name=LLDP]", "on");
      await page.click("[data-apply-lldp]");
      const lldpReview = loc("dialog.switchCommandDialog");
      await lldpReview.waitFor();
      assert.match(await lldpReview.innerText(), /interface ethernet 1\/1.*lldp transmit/s);
      await lldpReview.locator("[data-cancel]").click();
      assert.equal(lldpCommits, 0);
      lldpBefore = { Global:false, Ports:null };
      await page.click("[data-configure=lldp]");
      await loc("#portEditor .portReading").filter({hasText:"全局 LLDP 未开启"}).waitFor();
      assert.equal(await loc("#portEditor [name=LLDP]").inputValue(), "");
      assert(await loc("[data-apply-lldp]").isDisabled());
      await loc("[data-use-target]").click();
      await page.click("[data-apply-lldp]");
      await lldpReview.waitFor();
      assert.match(await lldpReview.innerText(), /全局 LLDP.*关闭 → 开启.*其他端口/s);
      assert.equal(lldpCommits, 0);
      await lldpReview.locator("[data-accept]").click();
      const denial = lldpReview.locator("[role=alert]");
      await denial.waitFor();
      assert.match(await denial.innerText(), /「lldp」.*命令授权.*You may not be authorized/s);
      assert.match(await lldpReview.locator("pre").innerText(), /interface ethernet 1\/1/);
      assert.match(errors.pop(), /ports\/lldp\/apply 502$/);
      assert(await lldpReview.locator("[data-accept]").isHidden());
      await lldpReview.locator("[data-cancel]").click();
      await page.click("[data-configure=lldp]");
      await loc("#portEditor .portReading").filter({hasText:"全局 LLDP 未开启"}).waitFor();
      await loc("[data-use-target]").click();
      await page.click("[data-apply-lldp]");
      await lldpReview.locator("[data-accept]").click();
      await lldpReview.filter({hasText:"已回读确认"}).waitFor();
      assert.equal(lldpCommits, 2);
      assert(await lldpCell.locator(".portMatch").isVisible());
      await lldpReview.locator("[data-cancel]").click();
      const vlanURL = `**/api/v1/devices/${sw.ID}/ports/vlan/`;
      const vlanBefore = { Ports:{"Eth1/1":{Mode:"access", VLANs:"1"}} };
      await page.route(vlanURL+"read", route => {
        const { Ports } = route.request().postDataJSON();
        return route.fulfill({json: Ports.length === 1 ? vlanBefore :
          {Ports:{[Ports[0]]:{Mode:"access",VLANs:"5"}, [Ports[1]]:{Mode:"access",VLANs:"7"}}}});
      });
      const vlanTask = { ID:31, State:"queued", Created:100, Actor:"admin", Action:"config.vlanApply", Target:sw.Name+" #1 / Eth1/1" };
      const doneTask = {...vlanTask, State:"succeeded", Finished:101, Result:{DeviceRevision:sw.Revision,Ports:{"Eth1/1":{Mode:"trunk",VLANs:"20-21"}}}};
      await page.route("**/api/v1/tasks/31", route => route.fulfill({json:doneTask}));
      await page.route("**/api/v1/tasks", route => route.fulfill({json:{Items:[doneTask,
        {...vlanTask,ID:30,State:"check_failed",Finished:101,Error:"Eth1/2 VLAN 不一致 <test>"}
      ]}}));
      await page.route(vlanURL+"apply", route => route.fulfill({json:route.request().postDataJSON().Confirm ?
        vlanTask :
        {...vlanBefore, Commands:["switchport mode trunk","switchport trunk allowed-vlan 20-21"],Digest:"d".repeat(64)}}));
      await loc("[data-port-more]:enabled").first().click();
      await loc("[data-edit-port=vlan]:visible").click();
      await loc(".portReading").filter({hasText:"Access"}).waitFor();
      assert.equal(await loc("#portEditor [name=Mode]").inputValue(), "access");
      assert.equal(await loc("#portEditor [name=VLANs]").inputValue(), "1");
      await page.selectOption("#portEditor [name=Mode]", "trunk");
      await page.fill("#portEditor [name=VLANs]", "20-21");
      await page.fill("#portEditor [name=Delta]", "22-24");
      await page.click("#portEditor [data-include]");
      assert.equal(await page.inputValue("#portEditor [name=VLANs]"), "20-24");
      await page.fill("#portEditor [name=Delta]", "22-24");
      await page.click("#portEditor [data-exclude]");
      assert.equal(await page.inputValue("#portEditor [name=VLANs]"), "20-21");
      await page.click("[data-apply-vlan]");
      await lldpReview.filter({hasText:"allowed-vlan"}).waitFor();
      await lldpReview.locator("[data-accept]").click();
      await lldpReview.filter({hasText:"任务中心 #31"}).waitFor();
      await lldpReview.locator("[data-cancel]").click();
      await page.click("#openTasks");
      await loc("#taskPanel").filter({hasText:"对账通过"}).waitFor();
      assert.match(await loc("#taskPanel").innerText(), /对账失败.*Eth1.2 VLAN 不一致 <test>/s);
      await page.click("#dismiss");
      await loc("[data-port-value]").nth(2).locator(".portMatch").waitFor();
      assert(await lldpCell.locator(".portMatch").isVisible());
      await loc("[data-pick-port]").nth(1).check();
      await page.click("[data-configure=vlan]");
      await loc("#portEditor .portReading").filter({hasText:"端口配置不一致"}).waitFor();
      assert.equal(await loc("#portEditor [name=Mode]").inputValue(), "");
      assert.match(await loc("#portEditor .portSaved").innerText(), /20-21/);
      await loc("#portEditor [data-cancel]").click();
      let reads = 0, release;
      const waiting = new Promise(resolve => { release = resolve; });
      await page.route(`**/api/v1/devices/${sw.ID}/ports/lacp/read`, async route => {
        const req = route.request().postDataJSON();
        assert.equal(req.DeviceRevision, sw.Revision);
        assert.deepEqual(req.Ports, ["Eth1/1"]);
        if (++reads === 1) {
          await waiting;
          return route.fulfill({status:502,body:"unavailable"});
        }
        return route.fulfill({json:{Global:false,Ports:{"Eth1/1":{LACP:"passive",Group:14}}}});
      });
      await loc("[data-port-more]:enabled").first().click();
      await loc("[data-edit-port=lacp]:visible").click();
      const portEditor = loc("#portEditor");
      assert(await portEditor.locator("[name=LACP]").isDisabled());
      assert(await portEditor.locator("[type=submit]").first().isDisabled());
      release();
      await portEditor.locator("[data-retry]").waitFor();
      assert.match(errors.pop(), /ports\/lacp\/read 502$/);
      assert(await portEditor.locator("[type=submit]").first().isDisabled());
      await portEditor.locator("[data-retry]").click();
      await portEditor.locator(".portReading").filter({hasText:"Passive · Po14"}).waitFor();
      assert.equal(await portEditor.locator("[name=LACP]").inputValue(), "passive");
      assert.equal(await portEditor.locator("[name=Group]").inputValue(), "14");
      assert(await portEditor.locator("[data-apply-lacp]").isEnabled());
      const enableGlobal = portEditor.locator("[name=EnableLACP]");
      assert(await enableGlobal.isVisible());
      assert(!(await enableGlobal.isChecked()));
      await enableGlobal.check();
      await portEditor.locator("[data-reset-port]").click();
      assert.equal(await portEditor.locator("[name=LACP]").inputValue(), "off");
      assert(await portEditor.locator("[name=Group]").isDisabled());
      assert(await enableGlobal.isDisabled());
      assert(!(await enableGlobal.isChecked()));
      await portEditor.locator("[data-cancel]").click();
      assert(await lldpCell.locator(".portMatch").isVisible());
      assert.match(await loc("[data-port-value]").nth(2).innerText(), /Access.*5.*Trunk.*20-21/s);
      const Ports = Object.fromEntries(sw.Snapshot.Interfaces.map((p) =>
        [p.Name, { Marking: false, PFC: false }]));
      Ports["Eth1/2"] = { Marking: true, MinKiB: 3000, MaxKiB: 3000, PFC: true };
      const Onyx = { "Eth1/2": { Trust: "L3", TrafficClass: 3, Minimum: "3000 KB", Maximum: "3000 KB" } };
      await page.route(/\/api\/v1\/devices\/\d+\/qos(?:\?refresh=1)?$/, (route) =>
        route.fulfill({ json: { Revision: sw.Revision, Time: sw.Snapshot.Time, Ports, Onyx } }));
      await go(`/switches?id=${sw.ID}&tab=qos`);
      await loc(".nodeSource").filter({ hasText: "交换机实时回读" }).waitFor();
      assert.match(await page.innerText(".nodeCurrent"), /ECN 1 . 16.*PFC 1 . 16/);
      await page.click(".qosAlert summary");
      assert.match(await page.innerText(".qosAlert"), /无损配置不一致.*1 个端口.*Eth1\/2.*Kmax 回读 3000 KiB，目标 4000 KiB/s);
      for (const key of ["enabled", "pfcEnabled"]) {
        assert.equal(await page.inputValue(`[name=${key}]:checked`), "Eth1/2");
        assert.equal(await loc(`[name=${key}]:checked`).count(), 1);
      }
      assert.equal(await page.inputValue("[name=MinKiB]"), "3000");
      assert.equal(await page.inputValue("[name=MaxKiB]"), "3000");
      const help = loc(".ecnHelp summary");
      assert(await loc(".kmaxLimit").isHidden());
      assert(await loc(".probabilityNote").isHidden());
      assert.equal(await loc(".localProbability").innerText(), "仅本地");
      await help.click();
      assert.match(await loc(".kmaxLimit").innerText(), /Kmax.*交换机支持上限未知/);
      assert.equal(await page.inputValue("[name=Probability]"), "");
      assert.match(await loc(".probabilityNote").innerText(), /Onyx 不支持下发标记概率/);
      await help.click();
      assert(await loc(".kmaxLimit").isHidden());
      assert.match(await loc(".qos .saved").innerText(), /\nECN 开启 · 64–256 KiB · 10%（仅本地）\nPFC 开启/);
      const rdmaCard = loc(".qos fieldset:has([name=RDMAPriority])");
      assert.equal(await rdmaCard.locator("[name=Marking]").count(), 1);
      assert.equal(await rdmaCard.locator("[name=enabled]").count(), 16);
      assert.equal(await rdmaCard.locator("[name=PFC]").count(), 0);
      const originalViewport = page.viewportSize();
      for (const width of [390, 1366]) {
        await page.setViewportSize({width, height: 830});
        const gaps = await rdmaCard.evaluate(card => {
          const row = card.querySelector("[data-pick]").closest(".row");
          const title = row.previousElementSibling.getBoundingClientRect();
          const buttons = row.getBoundingClientRect();
          const grid = row.nextElementSibling.getBoundingClientRect();
          return [buttons.top - title.bottom, grid.top - buttons.bottom];
        });
        assert(gaps.every(gap => gap >= 12), `Port selection gaps at ${width}px: ${gaps}`);
      }
      await page.setViewportSize(originalViewport);
      assert.match(await page.innerText(".qosObserved"), /TC 3.*3000 KB/);
      await page.click(".qosCommands summary");
      const preview = loc(".qosCommands > pre");
      await page.selectOption(".qosCommands [data-port]", "Eth1/2");
      assert.match(await preview.innerText(), /interface ethernet 1\/2\s+traffic-class 3 congestion-control ecn minimum-absolute 3000 maximum-absolute 3000/);
      await page.selectOption(".qosCommands [data-source]", "check");
      assert.match(await preview.innerText(), /show interfaces ethernet 1\/2 congestion-control/);
      const commandWindow = loc("dialog.switchCommandDialog[open]");
      const transcript = commandWindow.locator("pre");
      const dialogHeight = () => commandWindow.evaluate(d => d.getBoundingClientRect().height);
      async function checkCommandLayout() {
        const check = () => transcript.evaluate(pre => {
          const modal = pre.closest("dialog");
          return {
            noWrap: getComputedStyle(pre).whiteSpace === "pre",
            fits: modal.scrollWidth <= modal.clientWidth + 1 && modal.getBoundingClientRect().right <= innerWidth,
            wide: modal.clientWidth > 1000,
            scroll: pre.scrollWidth > pre.clientWidth,
          };
        });
        assert.deepEqual(await check(), {noWrap:true, fits:true, wide:false, scroll:true});
        await page.setViewportSize({width:1366,height:900});
        const desktop = await check();
        assert(desktop.noWrap && desktop.fits && desktop.wide);
        await page.setViewportSize({width:390,height:830});
      }
      let checkRequest, extraOutput = "";
      await page.route("**/devices/*/qos/check", route => {
        checkRequest = route.request().postDataJSON();
        return route.fulfill({json:[
          {Command:"show interfaces ethernet 1/2 congestion-control", Output:"<b>TC-3</b>" + extraOutput},
          {Command:"show dcb priority-flow-control", Output:"% Permission denied", Failed:true},
        ]});
      });
      await page.click(".qosCommands [data-check]");
      await loc(".checkOutput .failure").waitFor();
      assert.deepEqual(checkRequest, {Revision:sw.Revision, Port:"Eth1/2"});
      assert.match(await loc(".checkOutput").innerText(), /<b>TC-3<\/b>.*Permission denied/s);
      const shortHeight = await dialogHeight();
      await checkCommandLayout();
      await page.keyboard.press("Escape");
      await commandWindow.waitFor({state:"detached"});
      extraOutput = "\nTC-3".repeat(160);
      await page.click(".qosCommands [data-check]");
      assert(await dialogHeight() > shortHeight);
      assert(await commandWindow.evaluate(d => d.getBoundingClientRect().height <= innerHeight * 0.92 + 1));
      assert(await transcript.evaluate(pre => pre.scrollHeight > pre.clientHeight));
      await commandWindow.locator("[data-cancel]").click();
      await page.click(".useSaved");
      assert(await loc(".checkOutput").isHidden());
      assert(await loc(".qosCommands [data-check]").isHidden());
      assert.equal(await page.inputValue(".qosCommands [data-source]"), "target");
      assert.equal(await page.inputValue("[name=MinKiB]"), "64");
      assert.equal(await page.inputValue("[name=pfcEnabled]:checked"), "Eth1/1");
      Onyx["Eth1/2"].KmaxLimitKiB = 12111;
      await page.click(".qos .refresh");
      await loc(".nodeSource").filter({ hasText: "交换机实时回读" }).waitFor();
      assert.equal(await page.inputValue("[name=MinKiB]"), "3000");
      assert.equal(await page.inputValue("[name=MaxKiB]"), "3000");
      await help.click();
      assert.match(await loc(".kmaxLimit").innerText(), /12111 KiB.*Eth1\/2 TC 3/);
      const applyPort = loc(".applySwitch");
      assert(await applyPort.isDisabled());
      await page.click(".useSaved");
      await page.selectOption(".qos [name=PFCPriority]", "3");
      await page.click(".qos [type=submit]");
      await loc(".applySwitch:enabled").waitFor();
      const submissions = [];
      await page.route("**/devices/*/qos/apply", route => {
        submissions.push(route.request().postDataJSON());
        return route.fulfill({ json: { Commands: ["interface ethernet 1/2","traffic-class 3 congestion-control ecn minimum-absolute 64 maximum-absolute 256","exit"], Digest:"a".repeat(64) } });
      });
      await applyPort.click();
      await transcript.filter({hasText:"maximum-absolute 256"}).waitFor();
      await checkCommandLayout();
      await decision.locator("[data-cancel]").click();
      assert.equal(submissions.length, 1);
      await applyPort.click();
      await decision.filter({hasText:"maximum-absolute 256"}).waitFor();
      const previewHeight = await dialogHeight();
      await accept.click();
      await loc(".qos [role=status]").filter({hasText:"已回读核验端口变更"}).waitFor();
      assert.match(await commandWindow.innerText(), /已回读核验端口变更/);
      assert.equal(await dialogHeight(), previewHeight);
      await commandWindow.locator("[data-cancel]").click();
      assert.deepEqual(submissions[2],{ ...submissions[1], Digest:"a".repeat(64), Confirm:true });
      sw.Driver = "nxos-ssh";
      sw.Snapshot.ProductModel = "Nexus9000 C93180YC-FX3 chassis";
      sw.Snapshot.ProductVersion = "10.3(4a)";
      Ports["Eth1/1"] = { PFC: true };
      Ports["Eth1/2"] = { Marking: true, MinKiB: 64, MaxKiB: 256, PFC: true, Probability: 7 };
      const NXOS = { "Eth1/1": { PFCAdmin: "On", PFCOper: "On" }, "Eth1/2": { Policy: "EDGE", Class: "c-out-8q-q3", PFCAdmin: "On", PFCOper: "On",
        Minimum: "64 kbytes", Maximum: "256 kbytes", Weight: 0 } };
      await page.route(/\/api\/v1\/devices\/\d+\/qos(?:\?refresh=1)?$/, (route) =>
        route.fulfill({ json: { Revision: sw.Revision, Time: sw.Snapshot.Time, Ports, NXOS } }));
      await page.reload({ waitUntil: "domcontentloaded" });
      await loc(".nodeSource").filter({ hasText: "交换机实时回读" }).waitFor();
      assert.equal(await page.inputValue("[name=Probability]"), "7");
      assert.equal(await loc(".probabilityNote").count(), 0);
      await help.click();
      assert.match(await loc(".kmaxLimit").innerText(), /交换机支持上限未知.*51200 KiB/);
      await page.click(".qosCommands summary");
      await preview.filter({ hasText: "interface ethernet 1/1" }).waitFor();
      assert.doesNotMatch(await preview.innerText(), /undefined|NaN/);
      await page.selectOption(".qosCommands [data-port]", "Eth1/2");
      assert.match(await preview.innerText(), /policy-map type queuing EDGE.*drop-probability 7 weight 0 ecn.*priority-flow-control mode on/s);
      await page.fill("[name=Probability]", "20");
      assert.match(await preview.innerText(), /drop-probability 20 weight 0 ecn/);
      assert.equal(await page.inputValue(".qosCommands [data-source]"), "target");
      assert(await loc(".qosCommands").evaluate(el => el.scrollWidth <= el.clientWidth + 1));
      sw.Driver = "sonic-ssh";
      sw.Snapshot.MMUBytes = 33554432;
      await page.reload({waitUntil:"domcontentloaded"});
      await help.click();
      await loc(".kmaxLimit").filter({hasText:"32768 KiB"}).waitFor();
      assert.equal(await loc(".probabilityNote").count(), 0);
      assert.match(await loc(".kmaxLimit").innerText(), /上限未知.*MMU/);
      sw.Driver = "maipu-nss5820-54xqfp";
      sw.Snapshot.ProductModel = "NSS5820-54XQFP(V1)";
      sw.Snapshot.ProductVersion = "9.7.1.11(integrity)";
      sw.Snapshot.LLDP = "disabled";
      sw.Snapshot.Interfaces = [{ Name: "te0/1", State: "up", Speed: "10G", QoS: { Marking: false } }];
      await page.route(/\/api\/v1\/devices\/\d+\/qos(?:\?refresh=1)?$/, (route) =>
        route.fulfill({ json: { Revision: sw.Revision, Time: sw.Snapshot.Time, Ports: { "te0/1": { Marking: false } } } }));
      await page.reload({waitUntil: "domcontentloaded"});
      await loc(".nodeSource").filter({hasText: "交换机实时回读"}).waitFor();
      assert.equal(await loc(".applySwitch").count(), 0);
      assert.match(await loc(".qosObserved").innerText(), /ECN 关闭.*PFC 未知/);
      await page.click(".qosCommands summary");
      assert.equal(await loc(".qosCommands [data-source] option").count(), 1);
      await page.selectOption(".qosCommands [data-port]", "te0/1");
      assert.equal(await preview.innerText(), "show priority-flow-control interface tengigabitethernet 0/1\nshow ecn");
      sw.Snapshot.Interfaces = [
        {Name:"te0/20",State:"down",Switch:{Mode:"access",VLANs:"1"}},
        {Name:"te0/48",State:"up",Switch:{Mode:"trunk",VLANs:"1,99,888,1000-1020",PVID:888}},
      ];
      await go(`/switches?id=${sw.ID}&tab=ports`);
      const trunkCell = loc("[data-port-value]").filter({hasText:"PVID 888"});
      await trunkCell.waitFor();
      assert.equal(await trunkCell.innerText(), "Trunk · 1,99,888,1000-1020\nPVID 888");
      assert.equal(await trunkCell.evaluate(cell => Math.round(cell.offsetHeight / parseFloat(getComputedStyle(cell).lineHeight))), 2);
      await loc("[data-port-value]").filter({hasText:"Access · 1"}).waitFor();
      assert.equal(await loc("[data-edit-port]:visible,[data-port-shortcut]:visible").count(), 0);
      await loc("[data-port-more]").last().click();
      await loc("[data-pin-port=vlan]:visible").click();
      assert.deepEqual(await loc("[data-port-shortcut]:visible").allTextContents(), ["VLAN","VLAN"]);
      await page.reload({waitUntil:"domcontentloaded"});
      await loc("[data-port-shortcut]").last().waitFor();
      await page.route(vlanURL+"read", route => {
        assert.deepEqual(route.request().postDataJSON().Ports,["te0/48"]);
        return route.fulfill({json:{Ports:{"te0/48":{Mode:"trunk",VLANs:"1,501"}}}});
      },{times:1});
      await loc("[data-port-shortcut]").last().click();
      await loc("#portEditor .portReading").filter({hasText:"1,501"}).waitFor();
      await loc("#portEditor [data-cancel]").click();
      await loc("[data-port-more]").first().click();
      await loc("[data-pin-port=vlan][aria-pressed=true]:visible").click();
      assert.equal(await loc("[data-port-shortcut]:visible").count(),0);
      sw.Driver = "networkos-e550-24t16x";
      sw.Snapshot.ProductModel = "E550 24T16X";
      sw.Snapshot.Interfaces = [{Name:"eth-0-1", State:"up", Speed:"1000M"}];
      lldpBefore = {Global:false, Ports:{}};
      await go(`/switches?id=${sw.ID}&tab=ports`);
      await loc("[data-port-more]:enabled").first().click();
      await loc("[data-edit-port=lldp]:visible").click();
      await loc("#portEditor .portReading").filter({hasText:"全局 LLDP 未开启"}).waitFor();
      assert.equal(await loc("#portEditor [type=submit]").count(), 0);
      sw.Driver = "h3c-comware7";
      for (const model of ["MSR36-40", "WX2510H"]) {
        sw.Snapshot.ProductModel = model;
        const name = model === "MSR36-40" ? "GigabitEthernet0/0" : "GigabitEthernet1/0/1";
        sw.Snapshot.Interfaces = [{Name:name, State:"up", Speed:"1000M"}];
        lldpBefore = {Global:true, Ports:{[name]:{LLDP:"on"}}};
        await go(`/switches?id=${sw.ID}&tab=ports`);
        await loc("[data-port-more]:enabled").first().click();
        await loc("[data-edit-port=lldp]:visible").click();
        await loc("#portEditor .portReading").filter({hasText:name + " 开启"}).waitFor();
        assert.equal(await loc("#portEditor [type=submit]").count(), 0);
        assert.equal(await loc("[data-edit-port=vlan]").count(), model === "MSR36-40" ? 0 : 1);
      }
      // The saved protocol overrides the legacy model default, even on a custom port.
      sw.Driver = "huawei-s5720s-28p-si-ac";
      sw.Target = "192.0.2.10:2323";
      sw.Snapshot = null;
      sw.AccessMethod = "ssh";
      await checkProtocol("SSH");
      sw.AccessMethod = "telnet";
      await checkProtocol("Telnet");
    }
    assert.deepEqual(errors, []);
    console.log(
      scenario,
      "passed, rails",
      cards,
      "physical cables",
      2 * cards * ports + cards,
    );
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
