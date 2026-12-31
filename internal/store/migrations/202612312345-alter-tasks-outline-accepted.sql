-- The outline keeps that the reviewer accepted something new in a change it had approved, which automerge reads: such a
-- pull request waits for a person. No report of before says it, so the outlines there are stay as they are.
DROP TRIGGER tasks_outline_changed;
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
		'Weakened', new.report -> '$.Weakened',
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
			'Kept', new.report -> (r.fullkey || '.Kept'),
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
					'accepted_since', CASE WHEN json_array_length(new.report, r.fullkey || '.Review.accepted_since') > 0 THEN json('[{}]') END,
					'findings', json((SELECT json_group_array(json_object('severity', new.report -> (f.fullkey || '.severity'),
						'unconfirmed', substr(new.report ->> (f.fullkey || '.unconfirmed'), 1, 1)))
						FROM json_each(new.report, r.fullkey || '.Review.findings') f WHERE f.type = 'object'))) END))
			FROM json_each(new.report, '$.Rounds') r WHERE r.type = 'object'))
		) END
	WHERE CASE WHEN json_valid(new.report) THEN json_type(new.report) IN ('object', 'null') ELSE 0 END;
END;
