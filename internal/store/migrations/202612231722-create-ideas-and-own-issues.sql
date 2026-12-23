-- What the user notes down in kamar: ideas, half thought, and issues of kamar's own, which say what is to be done and
-- become a task only once they start. files are the captures kept with each, in kamar's data folder.
CREATE TABLE ideas (
	id         TEXT PRIMARY KEY,
	text       TEXT NOT NULL,
	files      TEXT NOT NULL DEFAULT '[]',
	project    TEXT NOT NULL DEFAULT '',
	origin     TEXT NOT NULL DEFAULT 'app',
	session    TEXT NOT NULL DEFAULT '',
	state      TEXT NOT NULL DEFAULT 'open',
	position   INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	edited     TEXT NOT NULL
);
-- position is on the same scale as that of the tasks of the backlog: both make one order. task is the one that carries
-- the issue out, or the last that did; how the issue stands comes from it. pr_url and pr_number are that task's pull
-- request, kept once the task is removed, for the issue to follow it still.
CREATE TABLE own_issues (
	ref         TEXT PRIMARY KEY,
	title       TEXT NOT NULL,
	text        TEXT NOT NULL DEFAULT '',
	files       TEXT NOT NULL DEFAULT '[]',
	project     TEXT NOT NULL,
	source      TEXT NOT NULL DEFAULT '',
	priority    INTEGER NOT NULL DEFAULT 0,
	labels      TEXT NOT NULL DEFAULT '[]',
	idea        TEXT NOT NULL DEFAULT '',
	definition  TEXT NOT NULL DEFAULT '{}',
	start_mode  TEXT NOT NULL DEFAULT 'manual',
	after_items TEXT NOT NULL DEFAULT '[]',
	machine     TEXT NOT NULL DEFAULT '',
	placed      INTEGER NOT NULL DEFAULT 0,
	position    INTEGER NOT NULL DEFAULT 0,
	demoted     TEXT NOT NULL DEFAULT '',
	task        TEXT NOT NULL DEFAULT '',
	pr_url      TEXT NOT NULL DEFAULT '',
	pr_number   INTEGER NOT NULL DEFAULT 0,
	done_at     TEXT NOT NULL DEFAULT '',
	dropped_at  TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL,
	edited      TEXT NOT NULL
);
CREATE INDEX own_issues_by_idea ON own_issues (idea);
-- The letters of the references of a project's issues, none until its first one, the last number given, and the
-- project's repositories, by which kamar knows it when its name changes.
CREATE TABLE issue_projects (
	project TEXT PRIMARY KEY,
	letters TEXT UNIQUE,
	last    INTEGER NOT NULL DEFAULT 0,
	sources TEXT NOT NULL DEFAULT '[]'
);

-- own_issue is the issue of kamar's own a task carries out, and files the captures its agent gets. The table is made anew
-- for report to stay its last column, as 202612220440-alter-tasks-outline.sql says, with the indexes and the triggers it
-- has; task_outlines stays.
CREATE TABLE tasks_new (
	id               TEXT PRIMARY KEY,
	source           TEXT NOT NULL,
	base             TEXT NOT NULL DEFAULT '',
	text             TEXT NOT NULL,
	gates            TEXT NOT NULL DEFAULT '[]',
	wants_pr         INTEGER NOT NULL DEFAULT 0,
	state            TEXT NOT NULL,
	pr_number        INTEGER NOT NULL DEFAULT 0,
	pr_url           TEXT NOT NULL DEFAULT '',
	error            TEXT NOT NULL DEFAULT '',
	pid              INTEGER NOT NULL DEFAULT 0,
	created_at       TEXT NOT NULL,
	started_at       TEXT NOT NULL DEFAULT '',
	finished_at      TEXT NOT NULL DEFAULT '',
	issue            TEXT NOT NULL DEFAULT '',
	stop_asked       TEXT NOT NULL DEFAULT '',
	proposal         TEXT NOT NULL DEFAULT '',
	machine          TEXT NOT NULL DEFAULT '',
	worker           TEXT NOT NULL DEFAULT '',
	lease            TEXT NOT NULL DEFAULT '',
	reply            TEXT NOT NULL DEFAULT '',
	cleanup          TEXT NOT NULL DEFAULT '',
	publish          TEXT NOT NULL DEFAULT '',
	first_started_at TEXT NOT NULL DEFAULT '',
	worked           INTEGER NOT NULL DEFAULT 0,
	plan             INTEGER NOT NULL DEFAULT 0,
	issue_read       TEXT NOT NULL DEFAULT '',
	stopped          TEXT NOT NULL DEFAULT '',
	start_mode       TEXT NOT NULL DEFAULT 'manual',
	after_tasks      TEXT NOT NULL DEFAULT '[]',
	position         INTEGER NOT NULL DEFAULT 0,
	demoted          TEXT NOT NULL DEFAULT '',
	schedule         TEXT NOT NULL DEFAULT '',
	edited           TEXT NOT NULL DEFAULT '',
	guard            TEXT NOT NULL DEFAULT '',
	report_only      INTEGER NOT NULL DEFAULT 0,
	investigates     TEXT NOT NULL DEFAULT '',
	chat             TEXT NOT NULL DEFAULT '',
	placed           INTEGER NOT NULL DEFAULT 0,
	next_machine     TEXT NOT NULL DEFAULT '',
	moving           INTEGER NOT NULL DEFAULT 0,
	moved_at         TEXT NOT NULL DEFAULT '',
	ran_on           TEXT NOT NULL DEFAULT '',
	handed           TEXT NOT NULL DEFAULT '',
	own_gates        INTEGER NOT NULL DEFAULT 0,
	own_issue        TEXT NOT NULL DEFAULT '',
	files            TEXT NOT NULL DEFAULT '[]',
	report           TEXT NOT NULL DEFAULT ''
);
INSERT INTO tasks_new (rowid, id, source, base, text, gates, wants_pr, state, pr_number, pr_url, error, pid, created_at, started_at, finished_at,
	issue, stop_asked, proposal, machine, worker, lease, reply, cleanup, publish, first_started_at, worked, plan, issue_read, stopped, start_mode,
	after_tasks, position, demoted, schedule, edited, guard, report_only, investigates, chat, placed, next_machine, moving, moved_at, ran_on, handed, own_gates, report)
SELECT rowid, id, source, base, text, gates, wants_pr, state, pr_number, pr_url, error, pid, created_at, started_at, finished_at,
	issue, stop_asked, proposal, machine, worker, lease, reply, cleanup, publish, first_started_at, worked, plan, issue_read, stopped, start_mode,
	after_tasks, position, demoted, schedule, edited, guard, report_only, investigates, chat, placed, next_machine, moving, moved_at, ran_on, handed, own_gates, report
FROM tasks ORDER BY rowid;
DROP TABLE tasks;
ALTER TABLE tasks_new RENAME TO tasks;
CREATE INDEX tasks_state ON tasks(state, created_at);
CREATE INDEX tasks_issue ON tasks(issue) WHERE issue != '';
CREATE INDEX tasks_chat ON tasks(chat);
CREATE INDEX tasks_own_issue ON tasks(own_issue) WHERE own_issue != '';

CREATE TRIGGER tasks_outline_added AFTER INSERT ON tasks WHEN new.report != '' BEGIN
	UPDATE tasks SET report = report WHERE id = new.id;
END;
CREATE TRIGGER tasks_outline_removed AFTER DELETE ON tasks BEGIN
	DELETE FROM task_outlines WHERE task = old.id;
END;
CREATE TRIGGER tasks_outline_changed AFTER UPDATE OF report ON tasks BEGIN
	DELETE FROM task_outlines WHERE task = new.id;
	INSERT INTO task_outlines (task, outline)
	SELECT new.id, CASE json_type(new.report) WHEN 'null' THEN 'null' WHEN 'object' THEN json_object(
		'NeedsHuman', new.report -> '$.NeedsHuman',
		'Why', new.report -> '$.Why',
		'Question', new.report -> '$.Question',
		'Decision', CASE json_type(new.report, '$.Decision') WHEN 'object' THEN json_object('question', new.report -> '$.Decision.question',
			'context', new.report -> '$.Decision.context', 'recommended', new.report -> '$.Decision.recommended',
			'options', json((SELECT json_group_array(json_object('label', new.report -> (o.fullkey || '.label'),
				'effect', new.report -> (o.fullkey || '.effect'), 'do', new.report -> (o.fullkey || '.do')))
				FROM json_each(new.report, '$.Decision.options') o WHERE o.type = 'object'))) END,
		'Secret', new.report -> '$.Secret',
		'Lost', new.report -> '$.Lost',
		'PlanWait', new.report -> '$.PlanWait',
		'Unpublished', new.report -> '$.Unpublished',
		'NoteVerdicts', new.report -> '$.NoteVerdicts',
		'Size', length(new.report),
		'Changes', CASE WHEN json_array_length(new.report, '$.Changes') > 0 THEN json_array(json_object(
			'additions', (SELECT COALESCE(SUM(new.report ->> (c.fullkey || '.additions')), 0) FROM json_each(new.report, '$.Changes') c WHERE c.type = 'object'),
			'deletions', (SELECT COALESCE(SUM(new.report ->> (c.fullkey || '.deletions')), 0) FROM json_each(new.report, '$.Changes') c WHERE c.type = 'object'))) END,
		'Log', CASE WHEN json_array_length(new.report, '$.Log') > 0 THEN json_array(json_object('sha', new.report -> '$.Log[#-1].sha')) END,
		'Worktree', json_object('Dir', new.report -> '$.Worktree.Dir'),
		'NewAgent', CASE json_type(new.report, '$.NewAgent') WHEN 'object' THEN json_object('After', new.report -> '$.NewAgent.After',
			'Left', CASE json_type(new.report, '$.NewAgent.Left') WHEN 'object' THEN json_object('Machine', new.report -> '$.NewAgent.Left.Machine') END) END,
		'Plan', CASE json_type(new.report, '$.Plan') WHEN 'object' THEN json_object('verdict', new.report -> '$.Plan.verdict',
			'text', substr(new.report ->> '$.Plan.text', 1, 1)) END,
		'Issues', json((SELECT json_group_array(json_object('title', new.report -> (i.fullkey || '.title')))
			FROM json_each(new.report, '$.Issues') i WHERE i.type = 'object')),
		'Learned', json((SELECT json_group_array(json_object('name', new.report -> (l.fullkey || '.name'),
			'description', new.report -> (l.fullkey || '.description'), 'everywhere', new.report -> (l.fullkey || '.everywhere')))
			FROM json_each(new.report, '$.Learned') l WHERE l.type = 'object')),
		'Rounds', json((SELECT json_group_array(json_object(
			'Agent', json_object('SessionID', new.report -> (r.fullkey || '.Agent.SessionID')),
			'CommittedBy', new.report -> (r.fullkey || '.CommittedBy'),
			'Tried', new.report -> (r.fullkey || '.Tried'),
			'Minors', new.report -> (r.fullkey || '.Minors'),
			'Cut', new.report -> (r.fullkey || '.Cut'),
			'Left', CASE WHEN json_array_length(new.report, r.fullkey || '.Left') > 0 THEN json('[""]') END,
			'Unproven', CASE WHEN json_array_length(new.report, r.fullkey || '.Unproven') > 0 THEN json('[""]') END,
			'Proofs', json((SELECT json_group_array(json_object('not_done', substr(new.report ->> (p.fullkey || '.not_done'), 1, 1),
				'files', CASE WHEN json_array_length(new.report, p.fullkey || '.files') > 0 THEN json('[""]') END))
				FROM json_each(new.report, r.fullkey || '.Proofs') p WHERE p.type = 'object')),
			'Changes', CASE WHEN json_array_length(new.report, r.fullkey || '.Changes') > 0 THEN json('[{}]') END,
			'Gates', CASE json_type(new.report, r.fullkey || '.Gates') WHEN 'array' THEN json((SELECT json_group_array(json_object('Gate', json_object('Name', new.report -> (g.fullkey || '.Gate.Name')),
				'OK', new.report -> (g.fullkey || '.OK'), 'Flaky', new.report -> (g.fullkey || '.Flaky'), 'Skipped', new.report -> (g.fullkey || '.Skipped')))
				FROM json_each(new.report, r.fullkey || '.Gates') g WHERE g.type = 'object')) END,
			'Review', CASE WHEN json_type(new.report, r.fullkey || '.Review') = 'object' AND NOT EXISTS (
				SELECT 1 FROM json_each(new.report, '$.Rounds') l WHERE l.key > r.key AND l.type = 'object' AND (
					json_type(new.report, l.fullkey || '.Review') = 'object' OR json_type(new.report, l.fullkey || '.Gates') = 'array'
					OR json_array_length(new.report, l.fullkey || '.Changes') > 0
					OR new.report ->> (l.fullkey || '.Tried') = 1 OR new.report ->> (l.fullkey || '.CommittedBy') = 1))
				THEN json_object('summary', new.report -> (r.fullkey || '.Review.summary'), 'Tampered', new.report -> (r.fullkey || '.Review.Tampered'),
					'Invalid', new.report -> (r.fullkey || '.Review.Invalid'),
					'findings', json((SELECT json_group_array(json_object('severity', new.report -> (f.fullkey || '.severity'),
						'unconfirmed', substr(new.report ->> (f.fullkey || '.unconfirmed'), 1, 1)))
						FROM json_each(new.report, r.fullkey || '.Review.findings') f WHERE f.type = 'object'))) END))
			FROM json_each(new.report, '$.Rounds') r WHERE r.type = 'object'))
		) END
	WHERE CASE WHEN json_valid(new.report) THEN json_type(new.report) IN ('object', 'null') ELSE 0 END;
END;
