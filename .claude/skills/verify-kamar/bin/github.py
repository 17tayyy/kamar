"""The local GitHub of verify-kamar: what kamar asks of GitHub's API (pull requests, reviews, checks, merges and
Actions) and git over HTTP, on one address of this computer. Run by `verify-kamar launch --github`:

    github.py FOLDER PORT TOKEN_FILE

FOLDER holds repos/<owner>/<name>.git, bare repositories that are the truth of branches and commits; state.json, the
rest; and requests.log, a line for each request, without its token. Only the token in TOKEN_FILE reads or writes, as on a
private repository. `POST /_verify/...` is what a person or a CI would do on GitHub: verify-kamar github calls it.
"""
import base64
import json
import os
import re
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, unquote, urlsplit

FOLDER, PORT, TOKEN = sys.argv[1], int(sys.argv[2]), open(sys.argv[3]).read().strip()
WEB = "http://127.0.0.1:%d" % PORT
STATE = os.path.join(FOLDER, "state.json")
LOGIN = "verify"
LOCK = threading.RLock()


def now():
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def load():
    if os.path.exists(STATE):
        with open(STATE) as f:
            return json.load(f)
    return {"pulls": [], "checks": [], "runs": [], "next": 100}


def keep(state):
    with open(STATE + ".new", "w") as f:
        json.dump(state, f, indent=1)
    os.replace(STATE + ".new", STATE)


def git(repo, *args, ok=True, env=None):
    p = subprocess.run(["git", "-C", os.path.join(FOLDER, "repos", repo + ".git"), *args], capture_output=True, text=True,
                       env={**os.environ, **(env or {})})
    if ok and p.returncode:
        raise RuntimeError("git %s: %s" % (args[0], p.stderr.strip()))
    return p.stdout.strip() if p.returncode == 0 else ""


def tip(repo, branch):
    return git(repo, "rev-parse", "--verify", "--quiet", "refs/heads/" + branch, ok=False)


def fresh(state, pull):
    """An open pull request follows its branch: a push moves its head."""
    if pull["state"] == "open":
        head = tip(pull["repo"], pull["head"])
        if head and head != pull["head_sha"]:
            pull["head_sha"], pull["updated_at"] = head, now()
            keep(state)
    git(pull["repo"], "update-ref", "refs/pull/%d/head" % pull["number"], pull["head_sha"])
    return pull


def base_of(pull):
    return pull.get("merged_base") or tip(pull["repo"], pull["base"])


def fork_of(pull):
    return git(pull["repo"], "merge-base", base_of(pull), pull["head_sha"])


def shown(pull):
    out = {"number": pull["number"], "node_id": "PR_%d" % pull["number"], "title": pull["title"], "body": pull["body"],
           "user": {"login": pull.get("user", LOGIN)}, "state": pull["state"], "draft": pull["draft"], "merged": bool(pull["merged_at"]),
           "head": {"ref": pull["head"], "sha": pull["head_sha"]}, "base": {"ref": pull["base"], "sha": base_of(pull)},
           "html_url": "%s/%s/pull/%d" % (WEB, pull["repo"], pull["number"]), "merge_commit_sha": pull["merge_commit"],
           "created_at": pull["created_at"], "updated_at": pull["updated_at"], "merged_at": pull["merged_at"]}
    if pull["state"] == "open":
        tree = git(pull["repo"], "merge-tree", "--write-tree", base_of(pull), pull["head_sha"], ok=False)
        out["mergeable"] = bool(tree)
        out["mergeable_state"] = "draft" if pull["draft"] else "dirty" if not tree else "clean"
    return out


def files_of(pull):
    fork, head = fork_of(pull), pull["head_sha"]
    kinds = {"A": "added", "D": "removed", "M": "modified"}
    out = []
    for line in git(pull["repo"], "diff", "--no-renames", "--name-status", fork, head).splitlines():
        kind, path = line.split("\t", 1)
        added, gone = git(pull["repo"], "diff", "--no-renames", "--numstat", fork, head, "--", path).split("\t")[:2]
        patch = git(pull["repo"], "diff", "--no-renames", fork, head, "--", path)
        at = patch.find("\n@@")
        added, gone = int(added) if added != "-" else 0, int(gone) if gone != "-" else 0
        out.append({"filename": path, "status": kinds.get(kind[0], "modified"), "additions": added, "deletions": gone,
                    "changes": added + gone, "patch": patch[at + 1:] if at >= 0 else ""})
    return out


def commits_of(pull):
    out = []
    for sha in git(pull["repo"], "rev-list", "--reverse", fork_of(pull) + ".." + pull["head_sha"]).split():
        name, date, message = git(pull["repo"], "show", "-s", "--format=%an%x00%aI%x00%B", sha).split("\0")
        out.append({"sha": sha, "author": {"login": LOGIN}, "commit": {"message": message.strip(), "author": {"name": name, "date": date}}})
    return out


def decision(pull):
    """What its reviews amount to: nothing, unless somebody made it need one."""
    if not pull.get("needs_review"):
        return None
    last = [r["state"] for r in pull["reviews"] if r["state"] in ("APPROVED", "CHANGES_REQUESTED")][-1:]
    return last[0] if last else "REVIEW_REQUIRED"


def merge(state, pull, body):
    if pull["state"] != "open" or pull["merged_at"]:
        return 405, {"message": "Pull Request is not mergeable"}
    if pull["draft"]:
        return 405, {"message": "Pull Request is still a draft"}
    if decision(pull) not in (None, "APPROVED"):
        return 405, {"message": "At least 1 approving review is required by reviewers with write access."}
    if body.get("sha") and body["sha"] != pull["head_sha"]:
        return 409, {"message": "Head branch was modified. Review and try the merge again."}
    repo, base, head = pull["repo"], base_of(pull), pull["head_sha"]
    tree = git(repo, "merge-tree", "--write-tree", base, head, ok=False)
    if not tree:
        return 405, {"message": "Pull Request has merge conflicts"}
    method = body.get("merge_method", "merge")
    if method == "rebase":
        return 405, {"message": "Rebase merges are not allowed on this repository."}
    parents = ["-p", base] + (["-p", head] if method == "merge" else [])
    who = {"GIT_AUTHOR_NAME": LOGIN, "GIT_AUTHOR_EMAIL": "verify@kamar.invalid", "GIT_COMMITTER_NAME": "GitHub", "GIT_COMMITTER_EMAIL": "noreply@kamar.invalid"}
    sha = git(repo, "commit-tree", tree.split("\n")[0], *parents, "-m", "%s (#%d)" % (pull["title"], pull["number"]), env=who)
    git(repo, "update-ref", "refs/heads/" + pull["base"], sha, base)
    pull.update(state="closed", merged_at=now(), updated_at=now(), merge_commit=sha, merged_base=base, merge_method=method)
    keep(state)
    return 200, {"sha": sha, "merged": True, "message": "Pull Request successfully merged"}


def run_shown(run):
    return {**{k: run[k] for k in ("id", "name", "head_sha", "head_branch", "event", "status", "conclusion", "created_at", "updated_at", "run_attempt")},
            "html_url": "%s/%s/actions/runs/%d" % (WEB, run["repo"], run["id"]), "head_commit": {"message": run["message"]}}


def api(method, path, query, body):
    """What GitHub's API answers: a status and a body, a dict or a list for JSON and a string for text."""
    state = load()
    if (method, path) == ("GET", "/user"):
        return 200, {"login": LOGIN}
    if (method, path) == ("GET", "/user/installations"):
        return 200, {"total_count": 0, "installations": []}
    if (method, path) == ("GET", "/user/repos"):
        out = []
        for owner in sorted(os.listdir(os.path.join(FOLDER, "repos"))) if query.get("page", ["1"]) == ["1"] else []:
            for name in sorted(os.listdir(os.path.join(FOLDER, "repos", owner))):
                out.append({"name": name[:-4], "owner": {"login": owner}, "private": True, "archived": False, "pushed_at": now(), "description": ""})
        return 200, out
    if (method, path) == ("POST", "/graphql"):
        number = int(str(body.get("variables", {}).get("id", "PR_0")).split("_")[1])
        pull = next((p for p in state["pulls"] if p["number"] == number), None)
        asked = next((q for q in ("markPullRequestReadyForReview", "convertPullRequestToDraft", "reviewDecision") if q in body.get("query", "")), None)
        if asked is None or pull is None:
            return 200, {"errors": [{"message": "the local GitHub does not know that query"}]}
        if asked == "reviewDecision":
            return 200, {"data": {"node": {"reviewDecision": decision(pull)}}}
        pull["draft"], pull["updated_at"] = asked == "convertPullRequestToDraft", now()
        keep(state)
        return 200, {"data": {asked: {"pullRequest": {"isDraft": pull["draft"]}}}}

    m = re.match(r"/repos/([\w.-]+/[\w.-]+)(/.*)?$", path)
    if not m or not os.path.isdir(os.path.join(FOLDER, "repos", m[1] + ".git")):
        return 404, {"message": "Not Found"}
    repo, rest = m[1], m[2] or ""
    first = query.get("page", ["1"]) == ["1"]
    if rest == "":
        return 200, {"full_name": repo, "private": True, "visibility": "private", "default_branch": "main", "permissions": {"push": True}}
    if rest == "/pulls" and method == "POST":
        if "pulls" in state.get("refuses", []):
            return 403, {"message": "Resource not accessible by personal access token"}
        head = tip(repo, body["head"])
        if not head or not tip(repo, body["base"]):
            return 422, {"message": "Validation Failed: head or base is no branch of the repository"}
        if any(p["repo"] == repo and p["head"] == body["head"] and p["state"] == "open" for p in state["pulls"]):
            return 422, {"message": "A pull request already exists for %s." % body["head"]}
        pull = {"repo": repo, "number": max([p["number"] for p in state["pulls"]], default=100) + 1, "title": body["title"], "body": body.get("body", ""),
                "head": body["head"], "head_sha": head, "base": body["base"], "draft": bool(body.get("draft")), "state": "open", "merged_at": None,
                "merge_commit": None, "created_at": now(), "updated_at": now(), "reviews": [], "comments": [], "line_comments": []}
        state["pulls"].append(pull)
        keep(state)
        return 201, shown(fresh(state, pull))
    if rest == "/pulls":
        want, head = query.get("state", ["open"])[0], query.get("head", [""])[0].split(":")[-1]
        pulls = [fresh(state, p) for p in state["pulls"] if p["repo"] == repo and want in ("all", p["state"]) and head in ("", p["head"])]
        return 200, [shown(p) for p in sorted(pulls, key=lambda p: p["updated_at"], reverse=True)] if first else []
    m = re.match(r"/pulls/(\d+)(?:/(\w+))?$", rest)
    if m:
        pull = next((p for p in state["pulls"] if p["repo"] == repo and p["number"] == int(m[1])), None)
        if pull is None:
            return 404, {"message": "Not Found"}
        fresh(state, pull)
        what = (method, m[2])
        if what == ("GET", None):
            return 200, shown(pull)
        if what == ("PATCH", None):
            pull.update({k: body[k] for k in ("title", "body", "state") if k in body}, updated_at=now())
            keep(state)
            return 200, shown(pull)
        if what == ("PUT", "merge"):
            return merge(state, pull, body)
        if what == ("GET", "files"):
            return 200, files_of(pull) if first else []
        if what == ("GET", "commits"):
            return 200, commits_of(pull) if first else []
        if what == ("GET", "reviews"):
            return 200, pull["reviews"]
        if what == ("GET", "comments"):
            return 200, pull["line_comments"]
        if what == ("POST", "reviews"):
            kinds = {"APPROVE": "APPROVED", "REQUEST_CHANGES": "CHANGES_REQUESTED", "COMMENT": "COMMENTED"}
            pull["reviews"].append({"user": {"login": body.get("as", LOGIN)}, "state": kinds[body["event"]], "body": body.get("body", ""), "submitted_at": now()})
            pull["updated_at"] = now()
            keep(state)
            return 200, pull["reviews"][-1]
    if rest == "/issues" and method == "GET":
        return 200, []
    m = re.match(r"/labels/(.+)$", rest)
    if m:
        return (200, {"name": m[1]}) if m[1] in ("bug", "tests") else (404, {"message": "Not Found"})
    if rest == "/issues" and method == "POST":
        # Its issues are counted apart from its pull requests.
        if "issues" in state.get("refuses", []):
            return 403, {"message": "Resource not accessible by personal access token"}
        issue = {"number": 500 + len(state.setdefault("issues", [])), "title": body["title"], "body": body.get("body", ""), "state": "open",
                 "labels": [{"name": n} for n in body.get("labels", [])], "user": {"login": LOGIN}, "created_at": now(), "updated_at": now()}
        issue["html_url"] = "%s/%s/issues/%d" % (WEB, repo, issue["number"])
        state["issues"].append({**issue, "repo": repo})
        keep(state)
        return 201, issue
    m = re.match(r"/issues/(\d+)/comments$", rest)
    if m:
        pull = next((p for p in state["pulls"] if p["repo"] == repo and p["number"] == int(m[1])), None)
        if pull is None:
            return 404, {"message": "Not Found"}
        if method == "POST":
            pull["comments"].append({"user": {"login": LOGIN}, "body": body["body"], "created_at": now()})
            pull["updated_at"] = now()
            keep(state)
            return 201, pull["comments"][-1]
        return 200, pull["comments"]
    m = re.match(r"/git/ref/heads/(.+)$", rest)
    if m:
        sha = tip(repo, m[1])
        return (200, {"ref": "refs/heads/" + m[1], "object": {"sha": sha}}) if sha else (404, {"message": "Not Found"})
    m = re.match(r"/commits/(\w+)/(check-runs|status)$", rest)
    if m and m[2] == "status":
        return 200, {"state": "pending", "total_count": 0, "statuses": []}
    if m:
        runs = [c for c in state["checks"] if c["repo"] == repo and c["head_sha"] == m[1]] if first else []
        return 200, {"total_count": len(runs), "check_runs": runs}
    m = re.match(r"/check-runs/(\d+)/annotations$", rest)
    if m:
        return 200, next((c["annotations"] for c in state["checks"] if c["id"] == int(m[1])), [])
    if rest == "/releases":
        return 200, []
    m = re.match(r"/compare/(.+)\.\.\.(.+)$", rest)
    if m:
        behind, ahead = git(repo, "rev-list", "--left-right", "--count", m[1] + "..." + m[2]).split()
        return 200, {"status": "diverged" if behind != "0" and ahead != "0" else "ahead" if ahead != "0" else "behind" if behind != "0" else "identical"}
    if rest == "/actions/runs":
        branch, event = query.get("branch", [""])[0], query.get("event", [""])[0]
        runs = [r for r in state["runs"] if r["repo"] == repo and branch in ("", r["head_branch"]) and event in ("", r["event"])]
        return 200, {"total_count": len(runs), "workflow_runs": [run_shown(r) for r in reversed(runs)]}
    m = re.match(r"/actions/runs/(\d+)(?:/(.+))?$", rest)
    run = m and next((r for r in state["runs"] if r["repo"] == repo and r["id"] == int(m[1])), None)
    if run:
        if m[2] is None:
            return 200, run_shown(run)
        if m[2] == "rerun-failed-jobs" and method == "POST":
            run.update(status="queued", conclusion=None, run_attempt=run["run_attempt"] + 1, updated_at=now())
            keep(state)
            return 201, {}
        if m[2] == "jobs" or re.match(r"attempts/\d+/jobs$", m[2]):
            return 200, {"total_count": 1, "jobs": [{"id": run["id"], "name": run["name"], "status": run["status"], "conclusion": run["conclusion"],
                                                     "html_url": run_shown(run)["html_url"]}]}
        if m[2] == "artifacts":
            return 200, {"total_count": 0, "artifacts": []}
    m = re.match(r"/actions/jobs/(\d+)/logs$", rest)
    if m:
        return 200, next((r["log"] for r in state["runs"] if r["id"] == int(m[1])), "")
    return 404, {"message": "Not Found"}


def person(what, body):
    """What somebody, or a CI, does on GitHub."""
    state = load()
    if what == "refuse":
        state["refuses"] = body["what"].split()
        keep(state)
        return 200, {"message": "refuses " + (body["what"] or "nothing")}
    repo = body["repo"]
    state["next"] += 1
    if what == "pull":
        # A pull request of somebody, with one file of theirs on a branch of its own.
        number = max([p["number"] for p in state["pulls"]], default=100) + 1
        path, words, head = body.get("path", "note-%d.txt" % number), body.get("words", body["title"] + "\n"), "theirs-%d" % number
        index = os.path.join(FOLDER, "index-%d" % number)
        blob = subprocess.run(["git", "-C", os.path.join(FOLDER, "repos", repo + ".git"), "hash-object", "-w", "--stdin"], input=words, capture_output=True, text=True, check=True).stdout.strip()
        git(repo, "read-tree", tip(repo, "main"), env={"GIT_INDEX_FILE": index})
        git(repo, "update-index", "--add", "--cacheinfo", "100644,%s,%s" % (blob, path), env={"GIT_INDEX_FILE": index})
        tree = git(repo, "write-tree", env={"GIT_INDEX_FILE": index})
        os.remove(index)
        who = {"GIT_AUTHOR_NAME": body["user"], "GIT_AUTHOR_EMAIL": "verify@kamar.invalid", "GIT_COMMITTER_NAME": body["user"], "GIT_COMMITTER_EMAIL": "verify@kamar.invalid"}
        sha = git(repo, "commit-tree", tree, "-p", tip(repo, "main"), "-m", body["title"], env=who)
        git(repo, "update-ref", "refs/heads/" + head, sha)
        state["pulls"].append({"repo": repo, "number": number, "title": body["title"], "body": body.get("body", ""), "user": body["user"], "head": head, "head_sha": sha,
                               "base": "main", "draft": body.get("draft") == "1", "needs_review": body.get("needs_review") == "1", "state": "open", "merged_at": None,
                               "merge_commit": None, "created_at": now(), "updated_at": now(), "reviews": [], "comments": [], "line_comments": []})
        keep(state)
        return 200, {"message": "#%d of %s" % (number, body["user"])}
    if what == "check":
        pull = next((p for p in state["pulls"] if p["repo"] == repo and p["number"] == int(body["number"])), None)
        if pull is None:
            return 404, {"message": "no pull request #%s" % body["number"]}
        sha, ends = fresh(state, pull)["head_sha"], body["conclusion"]
        state["checks"] = [c for c in state["checks"] if (c["head_sha"], c["name"]) != (sha, body["name"])]
        done = ends != "pending"
        state["checks"].append({"repo": repo, "id": state["next"], "name": body["name"], "head_sha": sha, "status": "completed" if done else "in_progress",
                                "conclusion": ends if done else None, "html_url": "%s/%s/runs/%d" % (WEB, repo, state["next"]), "started_at": now(),
                                "completed_at": now() if done else None, "output": {"title": "", "summary": body.get("summary", "")},
                                "annotations": [{"path": "double.txt", "start_line": 1, "annotation_level": "failure", "message": body["summary"]}] if body.get("summary") and ends == "failure" else []})
        keep(state)
        return 200, {"message": "%s is %s on %s, the head of #%d" % (body["name"], ends, sha[:7], pull["number"])}
    if what == "run":
        sha, ends = tip(repo, body["branch"]), body["conclusion"]
        if not sha:
            return 404, {"message": "no branch " + body["branch"]}
        done = ends != "pending"
        going = next((r for r in state["runs"] if (r["repo"], r["name"], r["head_branch"]) == (repo, body["name"], body["branch"]) and r["status"] != "completed"), None)
        if going:
            going.update(status="completed" if done else "in_progress", conclusion=ends if done else None, updated_at=now(), log=body.get("log", ""))
            keep(state)
            return 200, {"message": "%s, run %d, attempt %d, is %s on %s" % (going["name"], going["id"], going["run_attempt"], ends, going["head_branch"])}
        state["runs"].append({"repo": repo, "id": state["next"], "name": body["name"], "head_sha": sha, "head_branch": body["branch"], "event": "push",
                              "status": "completed" if done else "in_progress", "conclusion": ends if done else None, "created_at": now(), "updated_at": now(),
                              "run_attempt": 1, "message": git(repo, "show", "-s", "--format=%s", sha), "log": body.get("log", "")})
        keep(state)
        return 200, {"message": "%s, run %d, is %s on %s (%s)" % (body["name"], state["next"], ends, body["branch"], sha[:7])}
    return 404, {"message": "the local GitHub does not know " + what}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def note(self, status):
        with LOCK, open(os.path.join(FOLDER, "requests.log"), "a") as f:
            f.write("%s %s %s -> %d\n" % (now(), self.command, self.path, status))

    def answer(self, status, out, headers=()):
        data = out.encode() if isinstance(out, str) else json.dumps(out).encode()
        self.send_response(status)
        self.send_header("Content-Type", "text/plain; charset=utf-8" if isinstance(out, str) else "application/json")
        self.send_header("Content-Length", str(len(data)))
        for k, v in headers:
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(data)
        self.note(status)

    def body(self):
        if self.headers.get("Transfer-Encoding", "").lower() == "chunked":
            data = b""
            while size := int(self.rfile.readline().split(b";")[0], 16):
                data += self.rfile.read(size)
                self.rfile.readline()
            self.rfile.readline()
            return data
        return self.rfile.read(int(self.headers.get("Content-Length") or 0))

    def handle_one(self):
        url, data = urlsplit(self.path), self.body()
        path, auth = unquote(url.path), self.headers.get("Authorization", "")
        if re.match(r"/[\w.-]+/[\w.-]+\.git/(info/refs|git-(upload|receive)-pack)$", path):
            if auth != "Basic " + base64.b64encode(b"x-access-token:" + TOKEN.encode()).decode():
                return self.answer(401, "authentication required", [("WWW-Authenticate", 'Basic realm="GitHub"')])
            return self.git_http(path, url.query, data)
        try:
            body = json.loads(data) if data else {}
        except ValueError:
            return self.answer(400, {"message": "Problems parsing JSON"})
        if auth != "Bearer " + TOKEN:
            return self.answer(401, {"message": "Bad credentials"})
        try:
            with LOCK:
                if path.startswith("/_verify/") and self.command == "POST":
                    out = person(path[len("/_verify/"):], body)
                elif path == "/api/graphql" or path.startswith("/api/v3/") and path != "/api/v3/graphql":
                    out = api(self.command, path.removeprefix("/api/v3").removeprefix("/api"), parse_qs(url.query), body)
                else:
                    out = 404, {"message": "Not Found"}
        except Exception as e:  # a hole of this double, which its log and the answer say
            print("%s %s: %r" % (self.command, self.path, e), file=sys.stderr, flush=True)
            out = 500, {"message": "the local GitHub failed: %r" % e}
        self.answer(*out)

    do_GET = do_POST = do_PUT = do_PATCH = handle_one

    def git_http(self, path, query, data):
        with LOCK:  # a pull request has its commit at refs/pull/<number>/head, for who fetches it
            state = load()
            for pull in state["pulls"]:
                if path.startswith("/%s.git/" % pull["repo"]):
                    fresh(state, pull)
        if "git-receive-pack" in path + query and "pushes" in state.get("refuses", []):
            return self.answer(403, "Permission to push denied.")
        env = {**os.environ, "GIT_PROJECT_ROOT": os.path.join(FOLDER, "repos"), "GIT_HTTP_EXPORT_ALL": "1", "REQUEST_METHOD": self.command,
               "PATH_INFO": path, "QUERY_STRING": query, "CONTENT_TYPE": self.headers.get("Content-Type", ""), "CONTENT_LENGTH": str(len(data)),
               "REMOTE_USER": LOGIN, "REMOTE_ADDR": "127.0.0.1", "HTTP_CONTENT_ENCODING": self.headers.get("Content-Encoding", ""),
               "GIT_PROTOCOL": self.headers.get("Git-Protocol", "")}
        out = subprocess.run(["git", "http-backend"], input=data, capture_output=True, env=env).stdout
        head, _, rest = out.partition(b"\r\n\r\n")
        status, headers = 200, []
        for line in head.decode().split("\r\n"):
            k, _, v = line.partition(": ")
            if k.lower() == "status":
                status = int(v.split()[0])
            elif k:
                headers.append((k, v))
        self.send_response(status)
        for k, v in headers:
            self.send_header(k, v)
        self.send_header("Content-Length", str(len(rest)))
        self.end_headers()
        self.wfile.write(rest)
        self.note(status)


ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
