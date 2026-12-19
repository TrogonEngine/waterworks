"""Pack and measure Waterworks rooms 1–3 on Linux amd64."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
from statistics import median
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent
GAME = "waterworks-dev"
ROUTE = "testdata/scenarios/refgame/slice.json"
ROOMS = ("1", "2", "3")
PLATFORMS = ("wayland", "x11")
TIMINGS = ("input_upper_p99_ns", "period_p99_ns", "period_stddev_ns", "period_max_ns")


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def build(archive):
    source = ROOT.parents[1]
    env = dict(os.environ, GOOS="linux", GOARCH="amd64", CGO_ENABLED="0", GOFLAGS="")
    with tempfile.TemporaryDirectory(dir=archive.parent) as scratch:
        exe = Path(scratch).resolve() / GAME
        subprocess.run(["go", "build", "-buildvcs=false", "-trimpath", "-mod=readonly",
                        "-tags=dev", "-o", exe, "./cmd/game"], cwd=source, env=env, check=True)
        files = {GAME: exe, ROUTE: source / ROUTE, "latency.py": ROOT / "latency.py",
                 "README.md": source / "docs/input-latency.md"}
        manifest = {"sha256": {k: digest(v) for k, v in files.items()},
                    "go": subprocess.check_output(["go", "version"], cwd=source, text=True).strip()}
        candidate = exe.parent / "bundle.zip"
        with zipfile.ZipFile(candidate, "x") as z:
            for name, path in files.items():
                info = zipfile.ZipInfo(name)
                info.create_system = 3
                info.external_attr = (0o100755 if name == GAME else 0o100644) << 16
                z.writestr(info, path.read_bytes(), compress_type=zipfile.ZIP_DEFLATED)
            z.writestr(zipfile.ZipInfo("manifest.json"), json.dumps(manifest, sort_keys=True))
        os.link(candidate, archive)
    print(digest(archive), archive)


def verify():
    manifest = json.loads((ROOT / "manifest.json").read_bytes())
    files = manifest["sha256"]
    require(set(files) == {GAME, ROUTE, "latency.py", "README.md"}, "invalid manifest")
    for name, expected in files.items():
        require(digest(ROOT / name) == expected, f"changed file {name}")
    return digest(ROOT / "manifest.json")


def physical_outputs():
    for path in Path("/sys/class/drm").glob("card*-*/status"):
        if re.fullmatch(r"card[0-9]+-(?:HDMI-A|DP|eDP|DVI-[AID]|VGA|LVDS|DSI)-[0-9-]+", path.parent.name):
            if path.read_text().strip() == "connected" and path.with_name("enabled").read_text().strip() == "enabled":
                yield path.parent.name


def session(display, physical):
    require(platform.system() == "Linux" and platform.machine() == "x86_64", "requires Linux amd64")
    key = "DISPLAY" if display == "x11" else "WAYLAND_DISPLAY"
    require(os.getenv(key), f"missing {key}")
    kind = os.getenv("XDG_SESSION_TYPE", "unknown")
    outputs = []
    if physical:
        require(kind == display, f"need a native {display} login session")
        if display == "x11":
            require(not os.getenv("WAYLAND_DISPLAY") and re.fullmatch(r":[0-9]+(?:\.[0-9]+)?", os.environ[key]),
                    "remote X11 or XWayland cannot qualify")
        outputs = sorted(physical_outputs())
        require(outputs, "no enabled physical DRM connector found")
    return {"platform": display, "session": kind, "enabled_outputs": outputs,
            "display": "operator-confirmed physical" if physical else "diagnostic"}


def summarize(record, room, physical):
    require(record["room"] == room and record["vsync"] is True and record["preset"] == "Default",
            f"unexpected room or settings for room {room}")
    require(record["sample_seconds"] == 30 and record["warmup_seconds"] == 10, "wrong duration")
    require(record["backend"] == "vulkan" and record["surface_losses"] == 0, "backend or surface loss")
    if physical:
        require(record["device_type"] in ("integrated-gpu", "discrete-gpu"), "hardware GPU required")
    for k in ("gpu", "driver", "device_type"):
        require(isinstance(record[k], str) and record[k].strip(), f"missing {k}")
    for k in ("width", "height"):
        require(type(record[k]) is int and record[k] > 0, f"invalid {k}")
    runs, histograms = record["runs"], record["ticks_per_image"]
    require(len(runs) == len(histograms) == 3, "need three runs and histograms")
    totals = {}
    for run, hist in zip(runs, histograms):
        for k in (*TIMINGS, "span_ns", "images", "input_samples", "scene_samples", "internal_width", "internal_height"):
            require(type(run[k]) is int and run[k] >= (0 if k == "period_stddev_ns" else 1), f"invalid {k}")
        require(run["span_ns"] >= 30_000_000_000 and run["period_max_ns"] >= run["period_p99_ns"],
                "incomplete run or invalid interval")
        for k, v in hist.items():
            require(re.fullmatch("0|[1-9][0-9]*", k) and type(v) is int and v >= 0, "invalid tick count")
            totals[k] = totals.get(k, 0) + v
        require(sum(hist.values()) == run["images"], "image count mismatch")
    medians = {k: median([sample[k] for sample in runs]) for k in TIMINGS}
    require(all(record["median"][k] == value for k, value in medians.items()), "inconsistent medians")
    config = {k: record[k] for k in ("gpu", "driver", "device_type", "backend", "preset", "width", "height")}
    for k in ("scene_samples", "internal_width", "internal_height"):
        require(len({run[k] for run in runs}) == 1, f"{k} changed")
        config[k] = runs[0][k]
    return config, {"room": room, "median_ns": medians, "ticks_per_image": totals}


def collect(output, display, physical):
    bundle = verify()
    meta = session(display, physical)
    output.mkdir(parents=True, exist_ok=False)
    # Retain the session socket and authentication, isolate game settings and saves.
    with tempfile.TemporaryDirectory() as tmp:
        env = dict(os.environ, GOD3_GFX_BACKEND="vulkan")
        for key in ("XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"):
            env[key] = str(Path(tmp) / key)
        env.pop("DISPLAY" if display == "wayland" else "WAYLAND_DISPLAY", None)
        for room in ROOMS:
            print(f"{display} room {room} (about two minutes)", flush=True)
            cmd = [ROOT / GAME, "-platform", display, "-preset", "Default", "-bench", room]
            with (output / f"{room}.log").open("xb") as log:
                result = subprocess.run(cmd, cwd=ROOT, env=env, stderr=log, stdout=subprocess.PIPE,
                                        timeout=360, check=True)
            (output / f"{room}.json").write_bytes(result.stdout)
            summarize(json.loads(result.stdout), room, physical)
    require(session(display, physical) == meta, "display configuration changed")
    info = {"bundle": bundle, **meta}
    report = validate_rooms(output, info)
    (output / "summary.json").write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report, indent=2))


def validate_rooms(path, info):
    rooms = []
    config = None
    for room in ROOMS:
        raw = path / f"{room}.json"
        record = json.loads(raw.read_bytes())
        current, summary = summarize(record, room, info["display"] == "operator-confirmed physical")
        summary["sha256"] = digest(raw)
        require(config is None or config == current, "adapter or rendering settings changed between rooms")
        config = current
        rooms.append(summary)
    return {**info, "config": config, "rooms": rooms}


def compare(wayland, x11):
    bundle = verify()
    results = []
    for path, display in zip((wayland, x11), PLATFORMS):
        report = json.loads((path / "summary.json").read_bytes())
        require(report["bundle"] == bundle and report["platform"] == report["session"] == display,
                f"wrong bundle or {display} session")
        require(report["display"] == "operator-confirmed physical" and report["enabled_outputs"],
                "a diagnostic run cannot qualify as physical")
        info = {key: report[key] for key in ("bundle", "platform", "session", "display", "enabled_outputs")}
        require(validate_rooms(path, info) == report, "raw samples disagree with summary")
        results.append(report)
    require(results[0]["config"] == results[1]["config"], "different GPU, driver, resolution or preset")
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("build").add_argument("archive", type=Path)
    commands.add_parser("verify")
    capture = commands.add_parser("collect")
    capture.add_argument("platform", choices=PLATFORMS)
    capture.add_argument("output", type=Path)
    capture.add_argument("--physical", action="store_true", help="I confirm this session displays on a physical monitor")
    pair = commands.add_parser("compare")
    pair.add_argument("wayland", type=Path)
    pair.add_argument("x11", type=Path)
    args = parser.parse_args()
    if args.command == "build":
        build(args.archive)
    elif args.command == "verify":
        print(verify())
    elif args.command == "collect":
        collect(args.output, args.platform, args.physical)
    else:
        print(json.dumps(compare(args.wayland, args.x11), indent=2))


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as err:
        raise SystemExit(f"latency: {err}")
