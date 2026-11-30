#!/usr/bin/env python3
"""Measure a built KET CLI on a disposable single-repository fixture."""

import argparse
import json
import math
import os
from pathlib import Path
import platform
import shlex
import shutil
import statistics
import subprocess
import tempfile
import time


def measure(command, root, env):
    start = time.perf_counter()
    with tempfile.TemporaryFile() as errors:
        child = subprocess.Popen(
            command, cwd=root, env=env, stdout=subprocess.DEVNULL, stderr=errors,
        )
        _, status, usage = os.wait4(child.pid, 0)
        child.returncode = os.waitstatus_to_exitcode(status)
        elapsed_ms = (time.perf_counter() - start) * 1000
        if child.returncode:
            errors.seek(0)
            raise RuntimeError(f"{command} exited {child.returncode}: {errors.read().decode()}")
    rss_mib = usage.ru_maxrss / (2**20 if platform.system() == "Darwin" else 2**10)
    return elapsed_ms, rss_mib


def fixture(root, ket, git, env):
    def run(*args):
        subprocess.run(args, cwd=root, env=env, check=True, stdout=subprocess.DEVNULL)

    run(git, "init", "-q", "-b", "main")
    run(ket, "setup", "--yes", "--project-id", "benchmark", "--json")
    location = root / "knowledge/references/benchmark"
    location.mkdir(parents=True)
    (location / "index.md").write_text("# Benchmark\n\n[Guideline](doc-0000.md)\n")
    for i in range(1000):
        (location / f"doc-{i:04}.md").write_text(
            f"# Guideline {i}\n\nThis is fixture content for the managed knowledge validation benchmark.\n"
        )
    config = root / "ket.json"
    settings = json.loads(config.read_text())
    settings["policy"]["public_ref"] = "refs/heads/main"
    config.write_text(json.dumps(settings))
    run(git, "add", "-A")
    run(git, "-c", "user.name=Benchmark", "-c", "user.email=bench@invalid", "commit", "-qm", "fixture")
    run(ket, "task", "init", "benchmark", "--json")
    task = root / "knowledge/iterations/benchmark/iteration.json"
    record = json.loads(task.read_text())
    record["related_capabilities"] = ["benchmark"]
    task.write_text(json.dumps(record))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ket", type=Path, help="path to a built KET executable")
    parser.add_argument("--samples", type=int, default=12)
    args = parser.parse_args()
    if args.samples < 1:
        parser.error("--samples must be positive")
    ket = args.ket.resolve(strict=True)
    git = shutil.which("git")
    if not git:
        parser.error("Git was not found on PATH")
    env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_") and key != "KET_ROOT"}
    env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull)
    commands = {
        "help": ["--help"],
        "doctor": ["doctor", "--json"],
        "context": ["context", "--task", "benchmark", "--format", "markdown"],
        "validate_worktree": ["validate", "--json"],
        "task_init": ["task", "init", "timed-task", "--json"],
    }
    version = subprocess.check_output([git, "--version"], env=env, text=True).strip()
    print(f"{platform.platform()} | {version} | {args.samples} timed samples")
    with tempfile.TemporaryDirectory(prefix="ket-benchmark-") as temp:
        temp = Path(temp).resolve()
        root = temp / "repository"
        root.mkdir()
        fixture(root, ket, git, env)
        log = temp / "git-calls"
        wrapper = temp / "git"
        wrapper.write_text(
            f"#!/bin/sh\nprintf '.\\n' >> {shlex.quote(str(log))}\nexec {shlex.quote(git)} \"$@\"\n"
        )
        wrapper.chmod(0o700)
        instrumented = env | {"PATH": f"{temp}{os.pathsep}{env['PATH']}"}
        timed_task = root / "knowledge/iterations/timed-task"
        for name, flags in commands.items():
            command = [ket, *flags]
            first, _ = measure(command, root, env)
            if name == "task_init":
                shutil.rmtree(timed_task)
            times, memory = [], []
            for _ in range(args.samples):
                elapsed, rss = measure(command, root, env)
                times.append(elapsed)
                memory.append(rss)
                if name == "task_init":
                    shutil.rmtree(timed_task)
            log.write_text("")
            measure(command, root, instrumented)
            count = len(log.read_text().splitlines())
            percentile = sorted(times)[math.ceil(len(times) * .95) - 1]
            print(f"{name:18} first {first:7.1f} ms  p50 {statistics.median(times):7.1f} ms  "
                  f"p95 {percentile:7.1f} ms  RSS {max(memory):5.2f} MiB  Git processes {count}")


if __name__ == "__main__":
    main()
