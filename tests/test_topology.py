"""End-to-end tests for the parameterized planner and its real inventory reader."""
import csv
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
TOOL = ROOT / "examples" / "ai-topologies.py"


class TopologyTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.work = tempfile.TemporaryDirectory()
        cls.binary = Path(cls.work.name) / "goroce"
        subprocess.run(["go", "build", "-o", cls.binary, "./cmd/goroce"], cwd=ROOT, check=True)

    @classmethod
    def tearDownClass(cls):
        cls.work.cleanup()

    def plan(self, model, *options, error=None):
        dest = Path(tempfile.mkdtemp(dir=self.work.name)) / self._testMethodName
        proc = subprocess.run([sys.executable, TOOL, "--model", model, "--json",
                               "--goroce", self.binary, "--out", dest, *options],
                              text=True, capture_output=True)
        if error:
            self.assertEqual(proc.returncode, 2, proc)
            self.assertIn(error, json.loads(proc.stderr)["error"])
            self.assertFalse(dest.exists())
            return
        self.assertEqual(proc.returncode, 0, proc.stderr)
        report = json.loads(proc.stdout)
        if "--check-only" in options:
            self.assertFalse(dest.exists())
        else:
            self.assertEqual(report, json.loads((dest/"summary.json").read_text()))
        return dest, report

    def test_reference(self):
        dest, report = self.plan("dual-pod-ha", "--hcas", "4096", "--leaf", "64x100G",
                                 "--spine", "64x100G+4x400G", "--core", "64x400G")
        self.assertEqual((dest/"plan.yaml").read_bytes(), (ROOT/"examples/dual-pod-ha.yaml").read_bytes())
        self.assertEqual(report["core_egress_gbps"]["total_after_core_loss"], 89600)
        self.assertEqual(report["bgp_sessions"], 14336)
        for name, count in [("cabling", 17152), ("bgp", 14336), ("failover", 4096), ("switches", 400)]:
            with (dest/(name+".csv")).open() as f:
                self.assertEqual(len(list(csv.DictReader(f))), count)

    def test_goroce(self):
        dest, report = self.plan("GoRoCE", "--nodes", "256")
        self.assertEqual(report["model"], "GoRoCE")
        self.assertEqual((report["planes"], report["planes_per_pod"]), (4, 2))
        self.assertEqual(report["pod_planes"], ["POD1-A", "POD1-B", "POD2-A", "POD2-B"])
        self.assertEqual(report["host_prefixes"], 2048)
        self.assertEqual(report["host_route_origins"], 4096)
        self.assertEqual((dest/"plan.yaml").read_bytes(), (ROOT/"examples/goroce.yaml").read_bytes())
        with (dest/"bgp.csv").open() as f:
            peers = list(csv.DictReader(f))
        access = [r for r in peers if r["local"].startswith("leaf-")]
        self.assertEqual(len(access), 4096)
        self.assertTrue(all(not r["vlan"] and r["prefix"] == "31" for r in access))
        self.assertEqual(len({r["local_ip"] for r in access}), 4096)
        with (dest/"failover.csv").open() as f:
            bindings = list(csv.DictReader(f))
        self.assertEqual(len({row["service_prefix"] for row in bindings}), 2048)
        self.assertTrue(all(row["a_proxy_mac"] != row["b_proxy_mac"] for row in bindings))

    def test_inter_pod(self):
        for model, cores, peers, sessions in [("core-core",16,256,10240),("core-spine",8,0,8192)]:
            dest, report = self.plan("goroce", "--nodes", "256", "--inter-pod", model)
            name = "goroce" if peers else "goroce-core-spine"
            self.assertEqual((dest/"plan.yaml").read_bytes(), (ROOT/f"examples/{name}.yaml").read_bytes())
            self.assertEqual(report["switches"]["core"], cores)
            self.assertEqual(report["bgp_sessions"], sessions)
            self.assertEqual(report["links"]["core-core"], peers)
            self.assertEqual(report["core_egress_gbps"]["both_planes"], 102400)
            with (dest/"switches.csv").open() as f:
                switches = {r["name"]:r for r in csv.DictReader(f)}
            with (dest/"cabling.csv").open() as f:
                cross = [r for r in csv.DictReader(f) if r["kind"] != "access" and
                         switches[r["local"]]["pod"] != switches[r["remote"]]["pod"]]
            self.assertEqual(len(cross), 256)
            self.assertEqual({r["kind"] for r in cross}, {"core-core" if peers else "spine-core"})
            self.assertEqual({int(r["free"]) for r in switches.values() if r["role"] == "spine"}, {32})
            self.assertTrue(all("65–68" in r["port_spec"] for r in switches.values() if r["role"] == "spine"))

    def test_goroce_expansion(self):
        for model, cores, sessions in [("core-core", 64, 40960), ("core-spine", 32, 32768)]:
            with self.subTest(model=model):
                dest, report = self.plan("goroce", "--hcas", "8192", "--inter-pod", model)
                self.assertEqual(report["switches"], {"leaf":512, "spine":128, "core":cores})
                self.assertEqual(report["bgp_sessions"], sessions)
                self.assertEqual(report["core_egress_gbps"]["both_planes"], 409600)
                self.assertEqual(report["inter_pod"]["links"], 1024)
                specs = report["port_specs"]
                self.assertEqual(sum(r["count"] for r in specs), 640+cores)
                self.assertTrue(all(r["free"] == 0 for r in specs))
                self.assertEqual({r["role"]:r["ports"] for r in specs}, {"leaf":64,"spine":144,"core":64})
                with (dest/"switches.csv").open() as f:
                    sw = {r["name"]:r for r in csv.DictReader(f)}
                self.assertIn("129–144", sw["spine-a201"]["port_spec"])
                self.assertIn("16×400G", sw["spine-a201"]["port_spec"])
                self.assertIn("跨区同侧 Core" if cores == 64 else "跨区 Z2 Spine",
                              sw["core-a01"]["port_spec"])

    def test_partial_group(self):
        dest, report = self.plan("HPN", "--nodes", "33", "--hcas", "132", "--hcas-per-node", "4",
                                 "--leaf", "32x100G+8x400G", "--spine", "16x400G")
        self.assertEqual(report["switches"], {"leaf":16, "spine":16, "core":0})
        with (dest/"switches.csv").open() as f:
            leaves = [r for r in csv.DictReader(f) if r["role"] == "leaf"]
        self.assertEqual(sum(r["free"] == "31" for r in leaves), 8)
        self.assertEqual(report["max_leaf_oversubscription"], 1)

    def test_rail_only(self):
        dest, report = self.plan("rail-only", "--nodes", "64", "--leaf", "64x100G")
        self.assertEqual(report["links"], {"access":512, "leaf-spine":0, "spine-core":0})
        self.assertFalse((dest/"bgp.csv").exists())
        self.assertFalse((dest/"failover.csv").exists())

    def test_check_only(self):
        _, report = self.plan("roft", "--nodes", "17", "--leaf", "32x100G", "--leaf-uplinks", "8",
                              "--spine", "8x100G", "--check-only")
        self.assertEqual(report["switches"]["spine"], 8)
        self.assertGreater(report["max_leaf_oversubscription"], 1)

    def test_invalid(self):
        for model, inputs, text in [
            ("hpn", "--hcas 129", "正整数倍"),
            ("hpn", "--nodes 12 --hcas 128", "数量冲突"),
            ("dual-pod-ha", "--nodes 11", "对称分组"),
            ("goroce", "--hcas 8208", "最多 8192"),
            ("dual-pod-ha", "--nodes 514 --hcas-per-node 16 --inter-pod core-spine", "最多 8192"),
            ("goroce", "--hcas 8192 --spine 64x100G+4x400G", "需 128，现有 64，缺 64"),
            ("dual-pod-ha", "--nodes 512 --spine 64x100G", "缺 4"),
            ("dual-pod-ha", "--nodes 512 --core 32x400G", "缺 32"),
            ("dual-pod-ha", "--nodes 512 --spine 64x100G+1x400G", "至少需要 2"),
            ("hpn", "--nodes 32 --spine 64x400G", "不匹配"),
            ("roft", "--nodes 32 --leaf 64x100G --leaf-uplinks 64", "至少需要 1"),
            ("rail-only", "--nodes 65", "缺 1"),
            ("rail-only", "--nodes 32 --spine 64x100G", "不能指定"),
        ]:
            with self.subTest(inputs=inputs):
                self.plan(model, *inputs.split(), error=text)


if __name__ == "__main__":
    unittest.main()
