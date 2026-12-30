#!/usr/bin/env python3
"""A local Linear for the isolated kamar: it answers the GraphQL queries kamar makes from DIR/issues.json and keeps
the comments kamar writes in DIR/comments.jsonl and the issues it creates in DIR/created.jsonl. A new issue takes four
seconds when its text says [slow]; the first time, it is refused with [refused], and created with its answer lost with
[lost]. Usage: linear.py DIR PORT."""
import json
import os
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

DIR, PORT = sys.argv[1], int(sys.argv[2])
VIEWER = "Verify"
PRIORITIES = ["No priority", "Urgent", "High", "Medium", "Low"]
STATES = [("Backlog", "backlog"), ("Todo", "unstarted"), ("In Progress", "started"), ("In Review", "started"), ("Done", "completed")]


def issues():
    with open(f"{DIR}/issues.json") as f:
        return json.load(f)


def save(all_issues):
    with open(f"{DIR}/issues.json.new", "w") as f:
        json.dump(all_issues, f, indent=1)
    os.replace(f"{DIR}/issues.json.new", f"{DIR}/issues.json")


def node(i):
    return {"id": "u-" + i["identifier"], "identifier": i["identifier"], "title": i["title"], "description": i.get("description", ""),
            "url": "https://linear.invalid/" + i["identifier"], "createdAt": i.get("created", "2026-11-20T10:00:00Z"), "updatedAt": "2026-11-23T10:00:00Z",
            "priority": i.get("priority", 0), "priorityLabel": PRIORITIES[i.get("priority", 0)],
            "parent": next(({"identifier": p["identifier"], "title": p["title"]} for p in issues() if p["identifier"] == i.get("parent")), None),
            "team": {"key": i["identifier"].split("-")[0]}, "project": None, "state": {"name": i.get("state", "Todo"), "type": i.get("type", "unstarted")},
            "assignee": {"name": i["assignee"]} if i.get("assignee") else None, "creator": {"name": i["creator"]} if i.get("creator") else None,
            "labels": {"nodes": [{"name": n} for n in i.get("labels", [])]}}


def has(i, word, team, number):
    """Whether an issue has a word of a search in its title, or is the one the word names."""
    key, n = i["identifier"].split("-")
    return word.lower() in i["title"].lower() or number == int(n) and (team or key).lower() == key.lower()


def first_time(word, text):
    """Whether an issue whose text says a word comes for the first time."""
    at = f"{DIR}/{word}.seen"
    if f"[{word}]" not in text or os.path.exists(at):
        return False
    open(at, "w").close()
    return True


def answer(q, v):
    if "viewer" in q:
        return {"viewer": {"name": VIEWER}}
    if "issueLabels" in q:
        labels = [{"id": "label-" + n, "name": n} for n in ("bug", "tests")]
        return {"teams": {"nodes": [{"id": "team-" + v["team"], "labels": {"nodes": labels}}]}, "issueLabels": {"nodes": []}}
    if "issueCreate" in q:
        i = v["input"]
        if "[slow]" in i.get("description", ""):
            time.sleep(4)
        if first_time("refused", i.get("description", "")):
            return None
        all_issues = issues()
        team = i["teamId"].removeprefix("team-")
        made = {"identifier": "%s-%d" % (team, 100 + len(all_issues)), "title": i["title"], "description": i.get("description", ""),
                "labels": [l.removeprefix("label-") for l in i.get("labelIds", [])], "state": "Backlog", "type": "backlog"}
        save(all_issues + [made])
        with open(f"{DIR}/created.jsonl", "a") as f:
            f.write(json.dumps(made) + "\n")
        if first_time("lost", made["description"]):
            raise ConnectionAbortedError("the answer of this issue is lost")
        return {"issueCreate": {"success": True, "issue": node(made)}}
    if "teams(" in q:
        return {"teams": {"nodes": [{"key": k} for k in sorted({i["identifier"].split("-")[0] for i in issues()})]}}
    if "commentCreate" in q:
        with open(f"{DIR}/comments.jsonl", "a") as f:
            f.write(json.dumps({"at": time.strftime("%H:%M:%S"), "issue": v["issue"], "body": v["body"]}) + "\n")
        return {"commentCreate": {"success": True}}
    if "issueUpdate" in q:
        all_issues = issues()
        for i in all_issues:
            if i["identifier"] == v["issue"]:
                i["state"], i["type"] = next((n, t) for n, t in STATES if "state-" + n == v["state"])
        save(all_issues)
        return {"issueUpdate": {"success": True}}
    if "workflowStates" in q:
        return {"workflowStates": {"nodes": [{"id": "state-" + n, "name": n, "type": t, "position": k} for k, (n, t) in enumerate(STATES)]}}
    if "comments(" in q:
        i = next((i for i in issues() if i["identifier"] == v["id"]), {})
        return {"issue": {"comments": {"nodes": i.get("comments", [])}}}
    if "issues(" in q:
        out = [i for i in issues() if i.get("type", "unstarted") not in ("completed", "canceled")]
        if "label" in v:
            out = [i for i in out if v["label"].lower() in (n.lower() for n in i.get("labels", []))]
        if v.get("teams"):
            out = [i for i in out if i["identifier"].split("-")[0] in v["teams"]]
        # The key's owner is VIEWER; an issue with no assignee is nobody's, which the query takes when it asks for null.
        if "isMe" in q:
            out = [i for i in out if i.get("assignee") == VIEWER or not i.get("assignee") and "assignee: {null: true}" in q]
        for n in (k.removeprefix("term") for k in v if k.startswith("term")):
            out = [i for i in out if has(i, v["term" + n], v.get("team" + n), v.get("number" + n))]
        start = int(v.get("after") or 0)
        end = start + int(v.get("first") or len(out))
        return {"issues": {"nodes": [node(i) for i in out[start:end]], "pageInfo": {"hasNextPage": end < len(out), "endCursor": str(min(end, len(out)))}}}
    if "issue(" in q:
        i = next((i for i in issues() if i["identifier"] == v["id"]), None)
        return {"issue": node(i)} if i else None
    return {}


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        try:
            data = answer(body.get("query", ""), body.get("variables") or {})
        except ConnectionAbortedError:
            self.close_connection = True
            return
        out = {"data": data} if data is not None else {"errors": [{"message": "Entity not found"}]}
        raw = json.dumps(out).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, fmt, *args):
        sys.stderr.write("%s %s\n" % (time.strftime("%H:%M:%S"), fmt % args))


ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
