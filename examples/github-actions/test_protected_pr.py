"""Exercise the workflow with real Git objects and CLI, and fixture GitHub review responses."""

import contextlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import protected_pr


class ProtectedPRTest(unittest.TestCase):
    def test_gate_requires_current_authorized_review(self):
        binary = os.environ["KET_TEST_BIN"]
        with tempfile.TemporaryDirectory() as temp:
            self.check_workflow(binary, Path(temp))

    def check_workflow(self, binary, root):
        source, origin, checked = (root / name for name in ("source", "origin.git", "protected-base"))
        source.mkdir()
        git = protected_pr.git
        git(source, "init", "-q")
        git(source, "config", "user.email", "test@ket.invalid")
        git(source, "config", "user.name", "KET fixture")
        subprocess.run([binary, "--root", str(source), "setup", "--yes"], check=True, capture_output=True)
        config_file = source / ".ket" / "ket.json"
        config = json.loads(config_file.read_text())
        config["policy"]["ci"] = {"declaration_required_paths": [{"repository": "main", "glob": "api/**"}]}
        config_file.write_text(json.dumps(config), encoding="utf-8")
        git(source, "add", "-A")
        git(source, "commit", "-qm", "protected rules")
        base = git(source, "rev-parse", "HEAD").decode().strip()
        git(root, "clone", "-q", "--bare", str(source), str(origin))
        git(root, "clone", "-q", str(origin), str(checked))

        pr = {"number": 7, "state": "open", "user": {"login": "author"}, "base": {"sha": base}, "head": {}}
        event_path, summary_path = root / "event.json", root / "summary.md"
        reviews = []
        permissions = {"reviewer": "read"}
        pull_endpoint = "repos/test/ket/pulls/7"

        def api(endpoint, paginate=False):
            if endpoint == pull_endpoint:
                return pr
            if endpoint == f"{pull_endpoint}/reviews?per_page=100" and paginate:
                return [reviews]
            if endpoint == "repos/test/ket/collaborators/reviewer/permission":
                return {"permission": permissions["reviewer"]}
            self.fail(f"unexpected API path {endpoint}")

        def publish_head(message):
            git(source, "add", "-A")
            git(source, "commit", "-qm", message)
            head = git(source, "rev-parse", "HEAD").decode().strip()
            pr["head"]["sha"] = head
            git(source, "push", "-q", str(origin), f"+{head}:refs/pull/7/head")
            event_path.write_text(json.dumps({"pull_request": pr}), encoding="utf-8")
            return head

        def workflow(expected):
            summary_path.write_text("", encoding="utf-8")
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(protected_pr.main(binary, checked), expected)
            return summary_path.read_text(encoding="utf-8")

        env = {
            "GH_TOKEN": "fixture", "GITHUB_REPOSITORY": "test/ket", "GITHUB_SERVER_URL": "https://github.com",
            "GITHUB_EVENT_PATH": str(event_path), "GITHUB_STEP_SUMMARY": str(summary_path), "KET_REPOSITORY_ID": "main",
        }
        with patch.dict(os.environ, env), patch.object(protected_pr, "api", api):
            points = source / "api" / "points.go"
            points.parent.mkdir()
            points.write_text("package points\n", encoding="utf-8")
            del config["policy"]["ci"]
            config_file.write_text(json.dumps(config), encoding="utf-8")
            publish_head("change critical path")
            self.assertIn("KET_CHANGE_DECLARATION_REQUIRED", workflow(1))

            draft_path = source / ".github/ket/changes/7.json"
            draft_path.parent.mkdir(parents=True)
            draft_path.write_text(json.dumps({
                "change_kind": "breaking_contract", "impact_assessment": "confirmed",
                "knowledge_action": "no_update_needed",
                "emergency_exception": {
                    "reason": "restore service", "approval_ref": "PR-7", "followup_issue": "ISSUE-8",
                    "owner": "team-a", "target": {"type": "milestone", "value": "next"},
                },
            }), encoding="utf-8")
            head = publish_head("declare exception")
            pending = workflow(1)
            self.assertIn("KET_EMERGENCY_REVIEW_REQUIRED", pending)
            self.assertRegex(pending, r"ket-[0-9a-f]{64}")
            marker = re.search(r"KET-REVIEW [0-9a-f]{64}", pending)[0]
            reviews.append({
                "user": {"type": "User", "login": "reviewer"}, "state": "APPROVED", "commit_id": head,
                "body": marker,
            })
            workflow(1)
            permissions["reviewer"] = "write"
            workflow(0)
            reviews[0]["state"] = "DISMISSED"
            workflow(1)
            reviews[0]["state"] = "APPROVED"

            points.write_text("package points\n\n// updated\n", encoding="utf-8")
            publish_head("update PR after review")
            self.assertNotIn(marker, workflow(1))
            with self.assertRaisesRegex(ValueError, "comparison changed"):
                pr["base"]["sha"] = "a" * 40
                protected_pr.main(binary, checked)

    def test_migration_pr_from_root_base_to_dot_ket_head(self):
        binary = os.environ["KET_TEST_BIN"]
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source, origin, checked = (root / name for name in ("source", "origin.git", "protected-base"))
            source.mkdir()
            git = protected_pr.git
            git(source, "init", "-q")
            git(source, "config", "user.email", "test@ket.invalid")
            git(source, "config", "user.name", "KET fixture")

            # Old base commit uses root ket.json + knowledge/* layout.
            (source / "ket.json").write_text(json.dumps({
                "schema_version": 2,
                "project": {"id": "migrate-pr"},
                "knowledge": {
                    "task_directory": "knowledge/iterations",
                    "references_directory": "knowledge/references",
                    "decisions_directory": "knowledge/decisions",
                    "questions_directory": "knowledge/questions",
                    "contracts_directory": "knowledge/contracts/data",
                    "archive_directory": "knowledge/archive",
                    "entrypoints": ["SKILL.md", "knowledge/SKILL.md", "development/SKILL.md", "review/SKILL.md"],
                },
                "repositories": [{"id": "main", "role": "service", "location": "self"}],
                "impact_rules": [],
                "policy": {"require_git_isolation": False, "legacy_paths": ["knowledge/archive/**"]},
            }), encoding="utf-8")
            for rel in ("SKILL.md", "knowledge/SKILL.md", "development/SKILL.md", "review/SKILL.md"):
                path = source / rel
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text("# skill\n", encoding="utf-8")
            git(source, "add", "-A")
            git(source, "commit", "-qm", "old root layout base")
            base = git(source, "rev-parse", "HEAD").decode().strip()
            git(root, "clone", "-q", "--bare", str(source), str(origin))
            git(root, "clone", "-q", str(origin), str(checked))

            # PR head removes root layout and migrates cleanly into .ket/.
            import shutil
            for old in ("ket.json", "SKILL.md", "knowledge", "development", "review"):
                p = source / old
                if p.is_dir():
                    shutil.rmtree(p)
                elif p.exists():
                    p.unlink()
            subprocess.run([binary, "--root", str(source), "setup", "--yes", "--project-id", "migrate-pr"], check=True, capture_output=True)
            git(source, "add", "-A")
            git(source, "commit", "-qm", "migrate to .ket layout")
            head = git(source, "rev-parse", "HEAD").decode().strip()
            git(source, "push", "-q", str(origin), f"+{head}:refs/pull/8/head")

            pr = {"number": 8, "state": "open", "user": {"login": "author"}, "base": {"sha": base}, "head": {"sha": head}}
            event_path, summary_path = root / "event.json", root / "summary.md"
            event_path.write_text(json.dumps({"pull_request": pr}), encoding="utf-8")
            summary_path.write_text("", encoding="utf-8")

            reviews = []

            def api(endpoint, paginate=False):
                if endpoint == "repos/test/ket/pulls/8":
                    return pr
                if endpoint == "repos/test/ket/pulls/8/reviews?per_page=100" and paginate:
                    return [reviews]
                if endpoint == "repos/test/ket/collaborators/reviewer/permission":
                    return {"permission": "write"}
                self.fail(f"unexpected API path {endpoint}")

            env = {
                "GH_TOKEN": "fixture", "GITHUB_REPOSITORY": "test/ket", "GITHUB_SERVER_URL": "https://github.com",
                "GITHUB_EVENT_PATH": str(event_path), "GITHUB_STEP_SUMMARY": str(summary_path), "KET_REPOSITORY_ID": "main",
            }
            with patch.dict(os.environ, env), patch.object(protected_pr, "api", api):
                # Validate runs cleanly across old root base -> new .ket head (no exit 2 / KET_GIT_REV_UNAVAILABLE)
                # and emits a review marker for the unmapped migration files until an authorized reviewer approves.
                with contextlib.redirect_stdout(io.StringIO()):
                    self.assertEqual(protected_pr.main(binary, checked), 1)
                pending = summary_path.read_text(encoding="utf-8")
                self.assertNotIn("KET_GIT_REV_UNAVAILABLE", pending)
                self.assertNotIn("KET_CONFIG_INVALID", pending)
                marker_match = re.search(r"KET-REVIEW [0-9a-f]{64}", pending)
                self.assertIsNotNone(marker_match, pending)

                reviews.append({
                    "user": {"type": "User", "login": "reviewer"}, "state": "APPROVED", "commit_id": head,
                    "body": marker_match[0],
                })
                summary_path.write_text("", encoding="utf-8")
                with contextlib.redirect_stdout(io.StringIO()):
                    self.assertEqual(protected_pr.main(binary, checked), 0)


if __name__ == "__main__":
    unittest.main()
