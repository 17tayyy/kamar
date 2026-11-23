#!/usr/bin/env python3
"""A local Linear for the isolated kamar: it answers the GraphQL queries kamar makes from DIR/issues.json and keeps
the comments kamar writes in DIR/comments.jsonl. Usage: linear.py DIR PORT."""
import json
import os
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

DIR, PORT = sys.argv[1], int(sys.argv[2])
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
            "url": "https://linear.invalid/" + i["identifier"], "updatedAt": "2026-11-23T10:00:00Z", "priority": 0, "priorityLabel": "No priority",
            "team": {"key": i["identifier"].split("-")[0]}, "project": None, "state": {"name": i.get("state", "Todo"), "type": i.get("type", "unstarted")},
            "assignee": None, "labels": {"nodes": [{"name": n} for n in i.get("labels", [])]}}


def answer(q, v):
    if "viewer" in q:
        return {"viewer": {"name": "Verify"}}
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
        return {"issues": {"nodes": [node(i) for i in out]}}
    if "issue(" in q:
        i = next((i for i in issues() if i["identifier"] == v["id"]), None)
        return {"issue": node(i)} if i else None
    return {}


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        data = answer(body.get("query", ""), body.get("variables") or {})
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
