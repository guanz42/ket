#!/usr/bin/env python3
"""Measure `ket scan --json` on a disposable fixed-commit ~50,000-file repository fixture."""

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


def measure(command, root, env, capture_stdout=False):
    start = time.perf_counter()
    with tempfile.TemporaryFile() as errors:
        stdout_file = tempfile.TemporaryFile() if capture_stdout else None
        try:
            child = subprocess.Popen(
                command,
                cwd=root,
                env=env,
                stdout=stdout_file if capture_stdout else subprocess.DEVNULL,
                stderr=errors,
            )
            _, status, usage = os.wait4(child.pid, 0)
            child.returncode = os.waitstatus_to_exitcode(status)
            elapsed_ms = (time.perf_counter() - start) * 1000
            if child.returncode:
                errors.seek(0)
                raise RuntimeError(f"{command} exited {child.returncode}: {errors.read().decode()}")
            payload = None
            if capture_stdout:
                stdout_file.seek(0)
                payload = json.loads(stdout_file.read().decode())
        finally:
            if stdout_file is not None:
                stdout_file.close()
    rss_mib = usage.ru_maxrss / (2**20 if platform.system() == "Darwin" else 2**10)
    return elapsed_ms, rss_mib, payload


def build_code_repo(code_root, git, env, num_files):
    subprocess.run([git, "init", "-q", "-b", "main"], cwd=code_root, env=env, check=True)
    proc = subprocess.Popen(
        [git, "fast-import", "--quiet"],
        cwd=code_root,
        env=env,
        stdin=subprocess.PIPE,
    )
    assert proc.stdin is not None
    w = proc.stdin

    def write_inline(rel_path, text):
        data = text.encode("utf-8")
        w.write(f"M 100644 inline {rel_path}\ndata {len(data)}\n".encode("utf-8"))
        w.write(data)
        w.write(b"\n")

    w.write(b"commit refs/heads/main\n")
    w.write(b"committer Benchmark <bench@invalid> 1700000000 +0000\n")
    w.write(b"data 12\nscan fixture\n")

    write_inline(
        "db/migrations/001_init.sql",
        "CREATE TABLE points_ledger (id BIGINT PRIMARY KEY, user_id BIGINT NOT NULL, delta INT NOT NULL);\n",
    )
    write_inline(
        "internal/points/store.go",
        'package points\n\nconst writeQ = "INSERT INTO points_ledger (user_id, delta) VALUES ($1, $2)"\n'
        'const readQ = "SELECT SUM(delta) FROM points_ledger WHERE user_id = $1"\n',
    )
    write_inline(
        "internal/points/model.go",
        'package points\n\ntype PointsLedger struct{}\nfunc (PointsLedger) TableName() string { return "points_ledger" }\n',
    )

    extra = max(0, num_files - 3)
    for i in range(extra):
        mod = i // 200
        rel = f"pkg/mod-{mod:03d}/file-{i:05d}.go"
        body = (
            f"package mod{mod:03d}\n\n"
            f"// File {i} is synthetic source code for the KET v2 static scan benchmark.\n"
            f"func Compute{i}(x int) int {{\n"
            f"\treturn x + {i % 97}\n"
            f"}}\n"
        )
        write_inline(rel, body)

    w.write(b"done\n")
    w.close()
    if proc.wait() != 0:
        raise RuntimeError("git fast-import failed")

    return subprocess.check_output([git, "rev-parse", "HEAD"], cwd=code_root, env=env, text=True).strip()


def build_knowledge_repo(root, ket, git, env, max_files, max_file_bytes, max_total_bytes):
    def run(*args):
        subprocess.run(args, cwd=root, env=env, check=True, stdout=subprocess.DEVNULL)

    run(git, "init", "-q", "-b", "main")
    run(ket, "setup", "--yes", "--project-id", "scan-benchmark", "--json")

    config_path = root / "ket.json"
    cfg = json.loads(config_path.read_text())
    cfg["capabilities"] = [{"id": "points", "owners": ["@bench"]}]
    cfg["repositories"] = [
        {"id": "code", "role": "service", "location": "external", "delivery": True},
    ]
    limits = {}
    if max_files is not None:
        limits["max_files"] = max_files
    if max_file_bytes is not None:
        limits["max_file_bytes"] = max_file_bytes
    if max_total_bytes is not None:
        limits["max_total_bytes"] = max_total_bytes
    scan_cfg = {
        "table_sources": [{"repository": "code", "globs": ["db/migrations/**"]}],
        "ignore_globs": ["vendor/**"],
    }
    if limits:
        scan_cfg["limits"] = limits
    cfg["scan"] = scan_cfg
    config_path.write_text(json.dumps(cfg, indent=2) + "\n")

    contracts_dir = root / "knowledge/contracts/data"
    contracts_dir.mkdir(parents=True, exist_ok=True)
    meta = {
        "schema_version": 1,
        "contract_id": "points_ledger",
        "document": "points_ledger.md",
        "kind": "data_table",
        "status": "recorded",
        "provenance": "written",
        "tables": [{"name": "points_ledger", "description": "Benchmark table"}],
        "owner_repository": "code",
        "owners": ["@bench"],
        "declared_writers": [{"repository_id": "code", "paths": ["internal/points/**"]}],
        "declared_readers": [{"repository_id": "code"}],
        "capabilities": ["points"],
        "change_rules": "Additive columns only.",
    }
    (contracts_dir / "points_ledger.meta.json").write_text(json.dumps(meta, indent=2) + "\n")
    (contracts_dir / "points_ledger.md").write_text("# Points Ledger\n\nBenchmark data contract.\n")

    run(git, "add", "-A")
    run(git, "-c", "user.name=Benchmark", "-c", "user.email=bench@invalid", "commit", "-qm", "knowledge fixture")
    return subprocess.check_output([git, "rev-parse", "HEAD"], cwd=root, env=env, text=True).strip()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ket", type=Path, help="path to a built KET executable")
    parser.add_argument("--files", type=int, default=50000, help="number of files in the fixed code repo fixture")
    parser.add_argument("--samples", type=int, default=3, help="number of timed benchmark samples")
    parser.add_argument("--max-files", type=int, default=None, help="override scan.limits.max_files")
    parser.add_argument("--max-file-bytes", type=int, default=None, help="override scan.limits.max_file_bytes")
    parser.add_argument("--max-total-bytes", type=int, default=None, help="override scan.limits.max_total_bytes")
    args = parser.parse_args()
    if args.files < 3:
        parser.error("--files must be at least 3")
    if args.samples < 1:
        parser.error("--samples must be positive")

    ket = args.ket.resolve(strict=True)
    git = shutil.which("git")
    if not git:
        parser.error("Git was not found on PATH")

    env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_") and key != "KET_ROOT"}
    env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull)
    version = subprocess.check_output([git, "--version"], env=env, text=True).strip()

    with tempfile.TemporaryDirectory(prefix="ket-scan-benchmark-") as temp:
        temp = Path(temp).resolve()
        knowledge_root = temp / "knowledge"
        code_root = temp / "code"
        knowledge_root.mkdir()
        code_root.mkdir()

        setup_start = time.perf_counter()
        code_sha = build_code_repo(code_root, git, env, args.files)
        knowledge_sha = build_knowledge_repo(
            knowledge_root, ket, git, env, args.max_files, args.max_file_bytes, args.max_total_bytes
        )
        setup_ms = (time.perf_counter() - setup_start) * 1000

        command = [
            str(ket),
            "scan",
            "--knowledge-rev",
            knowledge_sha,
            "--repo-path",
            f"code={code_root}",
            "--rev",
            f"code={code_sha}",
            "--json",
        ]

        first_ms, first_rss, payload = measure(command, knowledge_root, env, capture_stdout=True)
        times, memory = [], [first_rss]
        for _ in range(args.samples):
            elapsed, rss, _ = measure(command, knowledge_root, env)
            times.append(elapsed)
            memory.append(rss)

        log = temp / "git-calls"
        wrapper = temp / "git"
        wrapper.write_text(
            f"#!/bin/sh\nprintf '.\\n' >> {shlex.quote(str(log))}\nexec {shlex.quote(git)} \"$@\"\n"
        )
        wrapper.chmod(0o700)
        instrumented = env | {"PATH": f"{temp}{os.pathsep}{env['PATH']}"}
        log.write_text("")
        measure(command, knowledge_root, instrumented)
        git_calls = len(log.read_text().splitlines())

        result = payload["result"]
        limits = result["limits"]
        repo_info = result["repositories"][0]
        omitted = result["omitted"]
        p95 = sorted(times)[math.ceil(len(times) * 0.95) - 1]

        print(f"Hardware:   {platform.platform()} | {platform.machine()} | {os.cpu_count()} CPUs")
        print(f"Git:        {version}")
        print(f"Commits:    knowledge={knowledge_sha} code={code_sha}")
        print(f"Fixture:    {args.files} files (built in {setup_ms:.1f} ms) | {args.samples} timed samples")
        print(
            f"Limits:     max_files={limits['max_files']} "
            f"max_file_bytes={limits['max_file_bytes']} "
            f"max_total_bytes={limits['max_total_bytes']}"
        )
        print(
            f"Scan:       first {first_ms:7.1f} ms  p50 {statistics.median(times):7.1f} ms  "
            f"p95 {p95:7.1f} ms  RSS {max(memory):5.2f} MiB  Git processes {git_calls}"
        )
        print(
            f"Scanned:    files={repo_info['files_scanned']} bytes={repo_info['bytes_scanned']} "
            f"complete={repo_info['complete']} coverage={result['coverage']}"
        )
        print(f"Omitted:    {json.dumps(omitted)}")


if __name__ == "__main__":
    main()
