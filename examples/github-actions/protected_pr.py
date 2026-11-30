"""Validate pinned PR evidence and require an authorized GitHub review when indicated."""

import base64
import hashlib
import html
import json
import os
from pathlib import Path
import re
import subprocess
import sys


MACHINE_FIELDS = {
    "schema_version", "repository_id", "base_revision", "head_revision", "governance_revision", "pr_ref",
}


def api(endpoint, paginate=False):
    options = ["--paginate", "--slurp"] if paginate else []
    return json.loads(subprocess.check_output(["gh", "api", *options, endpoint]))


def git(root, *args, env=None):
    return subprocess.check_output(
        ["git", "-C", str(root), "-c", "core.hooksPath=/dev/null", *args], env=env,
    )


def unique_object(pairs):
    result = {}
    for name, value in pairs:
        if name in result:
            raise ValueError("Duplicate field in the human declaration")
        result[name] = value
    return result


def declaration(root, base, head, number):
    path = f".github/ket/changes/{number}.json"
    old = git(root, "ls-tree", "-z", base, "--", path)
    new = git(root, "ls-tree", "-z", head, "--", path)
    if not new or old == new:
        return None
    entry = re.fullmatch(rb"100(?:644|755) blob ([0-9a-f]{40})\t[^\0]+\0", new)
    if not entry:
        raise ValueError("The human declaration must be a regular JSON file")
    oid = entry[1].decode("ascii")
    if int(git(root, "cat-file", "-s", oid)) > 32768:
        raise ValueError("The human declaration exceeds 32 KiB")
    try:
        data = json.loads(git(root, "cat-file", "blob", oid).decode("utf-8"), object_pairs_hook=unique_object)
    except (UnicodeError, ValueError) as exc:
        raise ValueError("The human declaration must contain strict UTF-8 JSON") from exc
    if not isinstance(data, dict) or not MACHINE_FIELDS.isdisjoint(data):
        raise ValueError("The human declaration must be an object containing only reviewable fields")
    return data


def require_current_pr(endpoint, base, head):
    pr = api(endpoint)
    if pr["state"] != "open" or (pr["base"]["sha"], pr["head"]["sha"]) != (base, head):
        raise ValueError("The PR comparison changed. Run the check for its current base and head.")
    return pr


def has_review(reviews, *, head, author, marker, can_approve):
    latest = {}
    for review in reviews:
        user = review.get("user") or {}
        if user.get("type") != "User" or review["state"] not in {"APPROVED", "CHANGES_REQUESTED", "DISMISSED"}:
            continue
        latest[user["login"]] = review
    for login, review in latest.items():
        if login == author or review["state"] != "APPROVED" or review["commit_id"] != head:
            continue
        if marker in (review.get("body") or "").splitlines() and can_approve(login):
            return True
    return False


def review_marker(evidence, human, items):
    data = {"evidence": evidence, "human": human, "items": sorted(item["id"] for item in items)}
    encoded = json.dumps(data, sort_keys=True, separators=(",", ":"), ensure_ascii=True, allow_nan=False)
    return "KET-REVIEW " + hashlib.sha256(encoded.encode("ascii")).hexdigest()


def summary(report, items, pr_url, marker):
    with Path(os.environ["GITHUB_STEP_SUMMARY"]).open("a", encoding="utf-8") as out:
        out.write(f"## KET protected validation\n\n[Pull request]({pr_url})\n\n")
        out.write(f"CLI result: `{report['status']}`.\n\n")
        diagnostics = [
            f"{d['severity']} {d['code']} {d.get('file', '')!r} {d['message']}"
            for d in report["diagnostics"] if d["severity"] != "REVIEW_REQUIRED"
        ]
        diagnostics.extend(
            f"{item['id']} {item['code']} {item.get('file', '')!r} {item['message']}" for item in items
        )
        if diagnostics:
            # GitHub caps each step summary at 1 MiB.
            listing = html.escape("\n".join(diagnostics)).encode()
            if len(listing) > 900000:
                raise ValueError("The PR diagnostics exceed GitHub's summary limit")
            out.write(f"<pre>{listing.decode()}</pre>\n\n")
        if marker:
            out.write(f"An authorized reviewer can approve this evidence with the following exact line.\n\n`{marker}`\n")


def main(binary, root):
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
    pr = event["pull_request"]
    number = int(pr["number"])
    repo = os.environ["GITHUB_REPOSITORY"]
    endpoint = f"repos/{repo}/pulls/{number}"
    base, head = pr["base"]["sha"], pr["head"]["sha"]
    if not all(re.fullmatch(r"[0-9a-f]{40}", value) for value in (base, head)):
        raise ValueError("GitHub must supply full PR commit IDs")
    current = require_current_pr(endpoint, base, head)
    if git(root, "rev-parse", "HEAD").decode().strip() != base:
        raise ValueError("The protected base checkout does not match GitHub")
    auth = base64.b64encode(f"x-access-token:{os.environ['GH_TOKEN']}".encode()).decode("ascii")
    git(
        root, "--config-env=http.extraHeader=KET_GIT_AUTH",
        "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "origin", f"refs/pull/{number}/head",
        env={**os.environ, "KET_GIT_AUTH": "AUTHORIZATION: basic " + auth, "GIT_TERMINAL_PROMPT": "0"},
    )
    if git(root, "rev-parse", "FETCH_HEAD").decode().strip() != head:
        raise ValueError("The fetched PR head differs from GitHub's comparison")
    human = declaration(root, base, head, number)
    repo_id = os.environ["KET_REPOSITORY_ID"]
    evidence = dict(repository_id=repo_id, base_revision=base, head_revision=head, governance_revision=base)
    pr_url = f"{os.environ['GITHUB_SERVER_URL']}/{repo}/pull/{number}"
    args = [
        binary, "--root", str(root), "validate", "--scope", "baseline", "--knowledge-rev", head,
        "--repo", repo_id, "--repo-path", f"{repo_id}={root}",
        "--base", base, "--head", head, "--governance-baseline", base, "--json",
    ]
    data = None
    if human is not None:
        args.extend(["--change-declaration", "-"])
        data = json.dumps({**human, **evidence, "schema_version": 1, "pr_ref": pr_url}, allow_nan=False)
    checked = subprocess.run(args, input=data, text=True, capture_output=True, check=False)
    report = json.loads(checked.stdout)
    items = (report.get("result") or {}).get("review_items", [])
    marker = None
    if checked.returncode == 0 and (items or human is not None):
        marker = review_marker({**evidence, "pr_ref": pr_url}, human, items)
    summary(report, items, pr_url, marker)
    if checked.returncode:
        return checked.returncode
    if marker:
        reviews = [review for page in api(f"{endpoint}/reviews?per_page=100", paginate=True) for review in page]

        def can_approve(login):
            permission = api(f"repos/{repo}/collaborators/{login}/permission")["permission"]
            return permission in {"admin", "maintain", "write"}

        if not has_review(reviews, head=head, author=current["user"]["login"], marker=marker, can_approve=can_approve):
            print("KET review is pending. See the job summary for the review request.")
            return 1
    require_current_pr(endpoint, base, head)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1], Path(sys.argv[2]).resolve()))
    except (KeyError, ValueError, subprocess.CalledProcessError) as failure:
        print(f"KET workflow could not finish: {failure}", file=sys.stderr)
        sys.exit(2)
