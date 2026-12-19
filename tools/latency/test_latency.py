import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import latency


def sample(room):
    run = dict(images=1800, input_samples=1799, input_upper_p99_ns=49_000_000,
               period_p99_ns=24_000_000, period_stddev_ns=3_000_000, period_max_ns=27_000_000,
               scene_samples=4, internal_width=1920, internal_height=1080, span_ns=30_000_000_000)
    return dict(room=room, preset="Default", vsync=True, warmup_seconds=10, sample_seconds=30,
                width=1920, height=1080, gpu="test GPU", driver="test driver", backend="vulkan",
                device_type="discrete-gpu", surface_losses=0,
                runs=[dict(run) for _ in range(3)], median=run,
                ticks_per_image=[{"0": 50, "1": 1700, "2": 50} for _ in range(3)])


class Latency(unittest.TestCase):
    def test_validation(self):
        data = sample("1")
        _, result = latency.summarize(data, "1", True)
        self.assertEqual(result["ticks_per_image"], {"0": 150, "1": 5100, "2": 150})
        for invalid in (dict(room="2"), dict(runs=data["runs"][:2]), dict(vsync=False),
                        dict(surface_losses=1), dict(device_type="cpu"), dict(preset="Low"),
                        dict(ticks_per_image=[{"0": 12}] * 3)):
            with self.assertRaises(ValueError):
                latency.summarize(data | invalid, "1", True)
        for k, value in (("span_ns", 1), ("input_samples", 0), ("period_max_ns", 1),
                         ("internal_height", 800), ("images", 4), ("period_p99_ns", True)):
            bad = sample("1")
            bad["runs"][2][k] = value
            with self.assertRaises(ValueError):
                latency.summarize(bad, "1", True)

    @patch.object(latency.platform, "system", return_value="Linux")
    @patch.object(latency.platform, "machine", return_value="x86_64")
    @patch.dict(os.environ, {"DISPLAY": ":0", "WAYLAND_DISPLAY": "wayland-0",
                             "XDG_SESSION_TYPE": "wayland"}, clear=True)
    def test_workflow(self, *_):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            files = {}
            for name in (latency.ROUTE, latency.GAME, "latency.py", "README.md"):
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(name)
                files[name] = latency.digest(path)
            (root / "manifest.json").write_text(json.dumps({"sha256": files}))

            def fake(cmd, env, **kwargs):
                self.assertEqual(cmd[1:-1], ["-platform", os.environ["XDG_SESSION_TYPE"],
                                            "-preset", "Default", "-bench"])
                self.assertFalse("DISPLAY" in env and "WAYLAND_DISPLAY" in env)
                return subprocess.CompletedProcess(cmd, 0, json.dumps(sample(cmd[-1])).encode())

            w, x = root / "w", root / "x"
            with patch.object(latency, "ROOT", root), patch.object(latency.subprocess, "run", fake), \
                 patch.object(latency, "physical_outputs", return_value=["card0-DP-1"]), \
                 patch("builtins.print"):
                with self.assertRaises(ValueError):
                    latency.session("x11", True)
                with patch.object(latency, "physical_outputs", return_value=[]), self.assertRaises(ValueError):
                    latency.session("wayland", True)
                latency.collect(w, "wayland", True)
                with self.assertRaises(FileExistsError):
                    latency.collect(w, "wayland", True)
                os.environ["XDG_SESSION_TYPE"] = "x11"
                with self.assertRaises(ValueError):
                    latency.session("x11", True)
                del os.environ["WAYLAND_DISPLAY"]
                latency.collect(x, "x11", True)
                self.assertEqual(len(latency.compare(w, x)), 2)
                latency.collect(root / "diag", "x11", False)
                with self.assertRaisesRegex(ValueError, "diagnostic"):
                    latency.compare(w, root / "diag")
                bad = sample("3")
                bad["median"]["input_upper_p99_ns"] = 1
                (x / "3.json").write_text(json.dumps(bad))
                with self.assertRaisesRegex(ValueError, "median"):
                    latency.compare(w, x)
                (root / latency.GAME).write_text("changed")
                with self.assertRaisesRegex(ValueError, "changed file"):
                    latency.verify()
