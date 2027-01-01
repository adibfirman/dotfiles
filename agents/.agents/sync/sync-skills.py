#!/usr/bin/env python3
"""Sync the skills of other repos into the vault on the homelab.

    sync-skills.py                   compare the repos with the vault, and show the difference. In a terminal it then asks
                                     if it must write it. With no terminal, for example for an agent, it writes nothing.
    sync-skills.py --apply <folder>  write the difference that a check with no terminal put in <folder>.

The skills are only in the vault: the copies for the comparison are in a temp folder, and the script deletes it.

skills.json lists the skills. upstream.json in the vault has the version of each skill that the vault has now.
A skill is an instruction for the agents, so read the difference before you apply it.
"""

import argparse
import io
import json
import pathlib
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile

MACHINE = "homelab"
SKILLS = "vault/agents/skills"
UPSTREAM = f"{SKILLS}/upstream.json"
CONFIG = pathlib.Path(__file__).resolve().with_name("skills.json")
PREFIX = "sync-skills-"  # the start of the name of each temp folder


def run(*argv, stdin=None):
    """Run a program and return its output as bytes. A failed program raises CalledProcessError."""
    return subprocess.run(argv, input=stdin, check=True, capture_output=True).stdout


def homelab(*argv, stdin=None):
    """Run a program on the homelab."""
    feed = ["--stdin"] if stdin is not None else []
    return run("hc", "exec", "--on", MACHINE, "--timeout", "600", *feed, "--", *argv, stdin=stdin)


def fetch(names, folder):
    """Copy the named skills of the vault into folder. It copies one at a time, because hc exec cuts an output at 8 MB."""
    folder.mkdir()
    for name in names:
        run("tar", "-xzf", "-", "-C", str(folder), stdin=homelab("tar", "-czf", "-", "-C", SKILLS, name))


def files(folder):
    """Return the paths of all files in folder, relative to it."""
    return {p.relative_to(folder).as_posix() for p in folder.rglob("*") if p.is_file()}


def take(source, target, local_name):
    """Copy one skill out of its repo. local_name replaces the name in its front matter."""
    # A link can point at any file of this machine, and the copy would put that file in the vault.
    if any(p.is_symlink() for p in [source, *source.rglob("*")]):
        raise ValueError("it has a symbolic link")
    shutil.copytree(source, target)
    if local_name:
        skill = target / "SKILL.md"
        text = skill.read_text(encoding="utf-8")
        skill.write_text(re.sub(r"^name:.*$", f"name: {local_name}", text, count=1, flags=re.M), encoding="utf-8")


def changed_skills(repo, rows, have, failed):
    """Return the rows of one repo whose tree is not the one that the vault has, with the tree of each."""
    changed = []
    for row in rows:
        name = row["destination"]
        try:
            tree = run("git", "-C", str(repo), "rev-parse", f"HEAD:{row['path']}").decode().strip()
        except subprocess.CalledProcessError:
            failed.append(f"{name}: {row['path']} is not in {row['source']}")
            continue
        if have.get(name, {}).get("tree") != tree:
            changed.append((row, tree))
    return changed


def check():
    """Compare every repo with the vault, and show the difference. In a terminal, ask and write it. Return the exit code."""
    work = pathlib.Path(tempfile.mkdtemp(prefix=PREFIX))
    keep = False
    try:
        found, code = compare(work)
        if not found:
            return code
        if not (sys.stdin.isatty() and sys.stdout.isatty()):
            keep = True
            print(f"The full difference: {work / 'changes.diff'}")
            print(f"Write it to the vault: {pathlib.Path(__file__).resolve()} --apply {work}")
            return code
        # git shows a long difference in its pager.
        subprocess.run([*diff_command(work), "old", "new"])
        if input("Write this to the vault? [y/N] ").strip().lower() not in ("y", "yes"):
            print("Nothing is written.")
            return code
        return apply(work) or code
    finally:
        if not keep:
            shutil.rmtree(work, ignore_errors=True)


def diff_command(work):
    """Return the git command that compares two folders in work. It ends with exit code 1 when they differ."""
    return ["git", "-C", str(work), "-c", "core.quotePath=false", "diff", "--no-index"]


def compare(work):
    """Put the changed skills in work/new, the ones of the vault in work/old, and the plan for apply in work/plan.json.
    Show a summary. Return if there is a new version, and the exit code: 1 when a skill could not be compared."""
    skills = json.loads(CONFIG.read_text(encoding="utf-8"))["skills"]
    have = json.loads(homelab("cat", UPSTREAM))
    (work / "new").mkdir()
    repos = {}
    for row in skills:
        repos.setdefault((row["source"], row["branch"]), []).append(row)
    failed, rows = [], {}
    for n, ((source, branch), mine) in enumerate(repos.items()):
        print(f"{source} ({branch})", flush=True)
        repo = work / "repos" / str(n)
        try:
            run("git", "clone", "--quiet", "--depth", "1", "--filter=blob:none", "--no-checkout", "--branch", branch, source, str(repo))
            commit = run("git", "-C", str(repo), "rev-parse", "HEAD").decode().strip()
            changed = changed_skills(repo, mine, have, failed)
            if changed:
                run("git", "-C", str(repo), "sparse-checkout", "set", *[row["path"] for row, _ in changed])
                run("git", "-C", str(repo), "checkout", "--quiet")
        except subprocess.CalledProcessError as err:
            failed.append(f"{source}: {err.stderr.decode(errors='replace').strip()}")
            continue
        for row, tree in changed:
            name = row["destination"]
            try:
                take(repo / row["path"], work / "new" / name, row.get("local_name"))
            except (OSError, ValueError) as err:
                failed.append(f"{name}: {err}")
                shutil.rmtree(work / "new" / name, ignore_errors=True)
                continue
            rows[name] = {"source": source, "path": row["path"], "branch": branch, "commit": commit, "tree": tree}
    shutil.rmtree(work / "repos", ignore_errors=True)

    fetch([name for name in rows if name in have], work / "old")
    plan = {
        "rows": rows,
        "before": {name: have.get(name) for name in rows},
        "gone": sorted(files(work / "old") - files(work / "new")),
    }
    (work / "plan.json").write_text(json.dumps(plan, indent=2) + "\n", encoding="utf-8")
    print(f"\n{len(rows)} of {len(skills)} skills have a new version.")
    if rows:
        print(subprocess.run([*diff_command(work), "--stat=150", "old", "new"], capture_output=True, text=True).stdout)
        full = subprocess.run([*diff_command(work), "old", "new"], capture_output=True).stdout
        (work / "changes.diff").write_bytes(full)
    extra = sorted(set(have) - {row["destination"] for row in skills})
    if extra:
        print("In the vault, but not in skills.json: " + ", ".join(extra))
    for line in failed:
        print(f"FAILED {line}", file=sys.stderr)
    return bool(rows), 1 if failed else 0


def apply(work):
    """Write the difference of a check to the vault. Return the exit code."""
    plan = json.loads((work / "plan.json").read_text(encoding="utf-8"))
    rows = plan["rows"]
    if not rows:
        print("There is nothing to write.")
        return 0
    have = json.loads(homelab("cat", UPSTREAM))
    if {name: have.get(name) for name in rows} != plan["before"]:
        print("The vault changed after this check. Run the check again.", file=sys.stderr)
        return 1
    stream = io.BytesIO()
    with tarfile.open(fileobj=stream, mode="w") as tar:
        for path in sorted((work / "new").iterdir()):
            tar.add(path, arcname=path.name)
    homelab("tar", "-xf", "-", "-C", SKILLS, stdin=stream.getvalue())
    if plan["gone"]:
        homelab("rm", "--", *[f"{SKILLS}/{path}" for path in plan["gone"]])
        # git has no empty folders, so one that stays here would make each next comparison fail.
        homelab("find", *[f"{SKILLS}/{name}" for name in rows], "-type", "d", "-empty", "-delete")
    with tempfile.TemporaryDirectory() as temp:
        now = pathlib.Path(temp) / "now"
        fetch(list(rows), now)
        same = subprocess.run(["diff", "-r", str(now), str(work / "new")], capture_output=True, text=True)
        if same.returncode != 0:
            print(f"The vault is not the same as the new version:\n{same.stdout}{same.stderr}", file=sys.stderr)
            return 1
    # The list comes last: after a stop in the middle, the next check shows the same skills again.
    text = json.dumps({**have, **rows}, indent=2, sort_keys=True) + "\n"
    run("hc", "file", "write", "--on", MACHINE, UPSTREAM, stdin=text.encode())
    print(f"{len(rows)} skills are written to the vault: {', '.join(sorted(rows))}")
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--apply", metavar="<folder>", type=pathlib.Path, help="the folder that the check printed")
    args = parser.parse_args()
    try:
        if not args.apply:
            return check()
        code = apply(args.apply)
        if code == 0 and args.apply.name.startswith(PREFIX):
            shutil.rmtree(args.apply)
        return code
    except (EOFError, KeyboardInterrupt):
        print("\nStopped.", file=sys.stderr)
        return 130
    except subprocess.CalledProcessError as err:
        print(f"{' '.join(err.cmd[:6])} failed: {err.stderr.decode(errors='replace').strip()}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
