-- own_gates says that a task's gates were given by hand, with --gate. The table is made anew for report to stay its last
-- column, as 202612220440-alter-tasks-outline.sql says, with the indexes and the triggers it has; task_outlines stays.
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
	report           TEXT NOT NULL DEFAULT ''
);
INSERT INTO tasks_new (rowid, id, source, base, text, gates, wants_pr, state, pr_number, pr_url, error, pid, created_at, started_at, finished_at,
	issue, stop_asked, proposal, machine, worker, lease, reply, cleanup, publish, first_started_at, worked, plan, issue_read, stopped, start_mode,
	after_tasks, position, demoted, schedule, edited, guard, report_only, investigates, chat, placed, next_machine, moving, moved_at, ran_on, handed, report)
SELECT rowid, id, source, base, text, gates, wants_pr, state, pr_number, pr_url, error, pid, created_at, started_at, finished_at,
	issue, stop_asked, proposal, machine, worker, lease, reply, cleanup, publish, first_started_at, worked, plan, issue_read, stopped, start_mode,
	after_tasks, position, demoted, schedule, edited, guard, report_only, investigates, chat, placed, next_machine, moving, moved_at, ran_on, handed, report
FROM tasks ORDER BY rowid;
DROP TABLE tasks;
ALTER TABLE tasks_new RENAME TO tasks;
CREATE INDEX tasks_state ON tasks(state, created_at);
CREATE INDEX tasks_issue ON tasks(issue) WHERE issue != '';
CREATE INDEX tasks_chat ON tasks(chat);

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
			'Left', CASE WHEN json_array_length(new.report, r.fullkey || '.Left') > 0 THEN json('[""]') END,
			'Unproven', CASE WHEN json_array_length(new.report, r.fullkey || '.Unproven') > 0 THEN json('[""]') END,
			'Proofs', json((SELECT json_group_array(json_object('not_done', substr(new.report ->> (p.fullkey || '.not_done'), 1, 1),
				'files', CASE WHEN json_array_length(new.report, p.fullkey || '.files') > 0 THEN json('[""]') END))
				FROM json_each(new.report, r.fullkey || '.Proofs') p WHERE p.type = 'object')),
			'Changes', CASE WHEN json_array_length(new.report, r.fullkey || '.Changes') > 0 THEN json('[{}]') END,
			'Gates', CASE json_type(new.report, r.fullkey || '.Gates') WHEN 'array' THEN json((SELECT json_group_array(json_object('Gate', json_object('Name', new.report -> (g.fullkey || '.Gate.Name')),
				'OK', new.report -> (g.fullkey || '.OK'), 'Flaky', new.report -> (g.fullkey || '.Flaky'), 'Skipped', new.report -> (g.fullkey || '.Skipped')))
				FROM json_each(new.report, r.fullkey || '.Gates') g WHERE g.type = 'object')) END,
			'Review', CASE WHEN r.key = json_array_length(new.report, '$.Rounds') - 1 AND json_type(new.report, r.fullkey || '.Review') = 'object'
				THEN json_object('summary', new.report -> (r.fullkey || '.Review.summary'), 'Tampered', new.report -> (r.fullkey || '.Review.Tampered'),
					'Invalid', new.report -> (r.fullkey || '.Review.Invalid'),
					'findings', json((SELECT json_group_array(json_object('severity', new.report -> (f.fullkey || '.severity')))
						FROM json_each(new.report, r.fullkey || '.Review.findings') f WHERE f.type = 'object'))) END))
			FROM json_each(new.report, '$.Rounds') r WHERE r.type = 'object'))
		) END
	WHERE CASE WHEN json_valid(new.report) THEN json_type(new.report) IN ('object', 'null') ELSE 0 END;
END;

-- Since tasks have placed, only those of a terminal come without it, and their gates are the ones --gate gave them.
-- Those of before, or that were given a computer since, cannot be told from the rest.
UPDATE tasks SET own_gates = 1
	WHERE placed = 0 AND gates NOT IN ('', '[]', 'null') AND report_only = 0
	AND issue = '' AND proposal = '' AND schedule = '' AND guard = '' AND chat = ''
	AND created_at >= (SELECT applied_at FROM schema_migrations WHERE name = '0053-alter-tasks-placed');
