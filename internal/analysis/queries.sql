-- Queries of the analysis package, the numbers behind the studio
-- overview's charts and lists.
--
-- The scoped queries take the Filter as their first four arguments
--   $1 partner ('' = any), $2 narrow to teams, $3 teams (an exam of no team
--   is ''), $4 assigned user (0 = anyone; else only submissions that user
--   proctors or evaluates).
-- Times are bucketed in UTC.

-- name: activity-stats
-- $5 now. One row per period: schedules that started, distinct candidates
-- who started, attempts finished, and how many of those passed and failed.
WITH p(key, since, ord) AS (
  VALUES ('24h', $5::TIMESTAMPTZ - INTERVAL '1 day', 1), ('7d', $5::TIMESTAMPTZ - INTERVAL '7 days', 2),
         ('30d', $5::TIMESTAMPTZ - INTERVAL '30 days', 3), ('all', '-infinity'::TIMESTAMPTZ, 4)
),
sub AS (
  SELECT sub.candidate_id, sub.status, sub.result_status, sub.exam_started_time,
         COALESCE(sub.exam_submitted_time, sub.updated_at) AS finished
  FROM submissions sub JOIN exams e ON e.id = sub.exam_id
  WHERE ($1 = '' OR e.partner_id = $1)
    AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
    AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
),
sch AS (
  SELECT s.start_date_time FROM schedules s JOIN exams e ON e.id = s.exam_id
  WHERE ($1 = '' OR e.partner_id = $1)
    AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
    AND ($4::BIGINT = 0 OR EXISTS (SELECT 1 FROM submissions x WHERE x.schedule_id = s.id
                                     AND (x.assigned_proctor_id = $4 OR x.assigned_evaluator_id = $4)))
)
SELECT p.key,
  (SELECT COUNT(*) FROM sch WHERE sch.start_date_time >= p.since AND sch.start_date_time <= $5) AS held,
  (SELECT COUNT(DISTINCT candidate_id) FROM sub WHERE exam_started_time >= p.since AND exam_started_time <= $5) AS candidates,
  (SELECT COUNT(*) FROM sub WHERE status IN ('Submitted', 'Terminated') AND finished >= p.since) AS done,
  (SELECT COUNT(*) FROM sub WHERE status IN ('Submitted', 'Terminated') AND finished >= p.since AND result_status = 'Passed') AS passed,
  (SELECT COUNT(*) FROM sub WHERE status IN ('Submitted', 'Terminated') AND finished >= p.since AND result_status = 'Failed') AS failed
FROM p ORDER BY p.ord;

-- name: outcome-buckets
-- $5 since, $6 unit (hour, day or month). Attempts started per unit, by
-- what became of them. Empty units are left out.
SELECT DATE_TRUNC($6, sub.exam_started_time AT TIME ZONE 'UTC') AS at,
  COUNT(*) AS started,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted' AND sub.evaluation_status <> 'Pending' AND sub.result_status = 'Passed') AS passed,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted' AND sub.evaluation_status <> 'Pending' AND sub.result_status = 'Failed') AS failed,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted' AND sub.evaluation_status = 'Pending') AS awaiting,
  COUNT(*) FILTER (WHERE sub.status = 'Terminated') AS terminated
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.exam_started_time >= $5
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY 1 ORDER BY 1;

-- name: top-exams
-- $5 since, $6 until, $7 how many. The exams with the most attempts
-- started in the period, with how those went.
SELECT e.id, e.title, e.pass_percentage,
  COUNT(*) AS candidates,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted' AND sub.evaluation_status <> 'Pending' AND sub.result_status = 'Passed') AS passed,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted' AND sub.evaluation_status <> 'Pending' AND sub.result_status = 'Failed') AS failed,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted' AND sub.evaluation_status = 'Pending') AS waiting,
  COUNT(*) FILTER (WHERE sub.status = 'Terminated') AS terminated
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.exam_started_time >= $5 AND sub.exam_started_time <= $6
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY e.id ORDER BY candidates DESC, e.title, e.id
LIMIT $7;

-- name: score-bins
-- $5 exams, $6 since, $7 until. Scores of the marked papers of those exams
-- started in the period, in tenths of the exam's total (0 to 9; full marks
-- count in the top tenth).
SELECT sub.exam_id, LEAST(9, GREATEST(0, FLOOR(sub.total_marks * 10 / e.total_marks)))::INT AS bin, COUNT(*) AS n
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.exam_id = ANY($5::TEXT[]) AND sub.exam_started_time >= $6 AND sub.exam_started_time <= $7
  AND sub.status = 'Submitted' AND sub.evaluation_status <> 'Pending' AND e.total_marks > 0
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY 1, 2;

-- name: funnel
-- $5 since, $6 until. Of the schedules that started in the period: who
-- registered, started, submitted and passed.
SELECT
  COUNT(*) FILTER (WHERE sub.status <> 'Registration Cancelled') AS registered,
  COUNT(*) FILTER (WHERE sub.exam_started_time IS NOT NULL) AS started,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted') AS submitted,
  COUNT(*) FILTER (WHERE sub.status = 'Submitted' AND sub.result_status = 'Passed') AS passed
FROM submissions sub JOIN schedules s ON s.id = sub.schedule_id JOIN exams e ON e.id = sub.exam_id
WHERE s.start_date_time >= $5 AND s.start_date_time <= $6
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4);

-- name: groups
-- $5 since, $6 until, $7 how many. Attempts started in the period by whose
-- exam it is: the partner's, else the team's, else no one's ('').
SELECT CASE WHEN e.partner_id IS NOT NULL THEN 'partner' WHEN e.team_id IS NOT NULL THEN 'team' ELSE '' END AS kind,
  COALESCE(e.partner_id, e.team_id, '') AS label, COUNT(*) AS n
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.exam_started_time >= $5 AND sub.exam_started_time <= $6
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY 1, 2 ORDER BY n DESC, label
LIMIT $7;

-- name: upcoming
-- $5 from, $6 to. Schedules starting in [from, to) by UTC day, with their
-- candidates (registrations not cancelled).
SELECT DATE_TRUNC('day', s.start_date_time AT TIME ZONE 'UTC') AS at,
  COUNT(DISTINCT s.id) AS schedules, COUNT(sub.id) AS candidates
FROM schedules s JOIN exams e ON e.id = s.exam_id
LEFT JOIN submissions sub ON sub.schedule_id = s.id AND sub.status <> 'Registration Cancelled'
WHERE s.start_date_time >= $5 AND s.start_date_time < $6
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY 1 ORDER BY 1;

-- name: load
-- $5 now. Candidates in an exam during each hour of the last 7 days (the
-- hour starting at "at"). An attempt runs from its start to its
-- submission; one never submitted to the end of its time, at most.
WITH sub AS (
  SELECT sub.exam_started_time AS s,
    LEAST(COALESCE(sub.exam_submitted_time, CASE WHEN sub.status = 'Started' THEN $5::TIMESTAMPTZ ELSE sub.updated_at END),
          sub.exam_started_time + make_interval(mins => e.duration + sub.additional_time_given)) AS f
  FROM submissions sub JOIN exams e ON e.id = sub.exam_id
  WHERE sub.exam_started_time >= $5::TIMESTAMPTZ - INTERVAL '8 days' AND sub.exam_started_time <= $5
    AND ($1 = '' OR e.partner_id = $1)
    AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
    AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
)
SELECT h AS at, (SELECT COUNT(*) FROM sub WHERE sub.s < h + INTERVAL '1 hour' AND sub.f > h) AS n
FROM generate_series(DATE_TRUNC('hour', $5::TIMESTAMPTZ AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' - INTERVAL '167 hours',
                     DATE_TRUNC('hour', $5::TIMESTAMPTZ AT TIME ZONE 'UTC') AT TIME ZONE 'UTC', INTERVAL '1 hour') h;

-- name: backlog-now
-- Papers waiting for an evaluator now, and when the oldest was submitted.
SELECT COUNT(*) AS waiting, MIN(sub.exam_submitted_time) AS oldest
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.status = 'Submitted' AND sub.evaluation_status = 'Pending'
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4);

-- name: backlog-trend
-- $5 now, $6 days. Papers waiting for an evaluator at the same time of day
-- on each of the last $6 days, the last point being now. A paper waited
-- from its submission until evaluated_at (papers marked before that was
-- recorded are left out).
WITH sub AS (
  SELECT sub.exam_submitted_time AS t, sub.evaluated_at AS ea, sub.evaluation_status AS es
  FROM submissions sub JOIN exams e ON e.id = sub.exam_id
  WHERE sub.status = 'Submitted' AND (sub.evaluation_status = 'Pending' OR sub.evaluated_at IS NOT NULL)
    AND ($1 = '' OR e.partner_id = $1)
    AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
    AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
)
SELECT d AS at, (SELECT COUNT(*) FROM sub WHERE sub.t <= d AND (sub.es = 'Pending' OR sub.ea > d)) AS n
FROM generate_series($5::TIMESTAMPTZ - make_interval(days => $6::INT - 1), $5::TIMESTAMPTZ, INTERVAL '1 day') d
ORDER BY d;

-- name: alert-types
-- $5 since, $6 until. Warnings raised in the period, by type.
SELECT m.warning_type AS label, COUNT(*) AS n
FROM messages m JOIN submissions sub ON sub.id = m.submission_id JOIN exams e ON e.id = sub.exam_id
WHERE m.created_at >= $5 AND m.created_at <= $6
  AND m.type_of_message IN ('Warning', 'Critical')
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY 1 ORDER BY n DESC, label;

-- name: noisy-sessions
-- $5 since, $6 until, $7 how many. Schedules that started in the period,
-- by warnings among their candidates who started.
WITH w AS (
  SELECT m.submission_id, COUNT(*) AS n FROM messages m
  WHERE m.type_of_message IN ('Warning', 'Critical')
  GROUP BY 1
)
SELECT s.id AS schedule_id, e.id AS exam_id, e.title, s.start_date_time AS start,
  COUNT(*) AS candidates,
  COUNT(*) FILTER (WHERE sub.status = 'Terminated') AS terminated,
  COALESCE(SUM(w.n), 0) AS alerts
FROM submissions sub
JOIN schedules s ON s.id = sub.schedule_id
JOIN exams e ON e.id = sub.exam_id
LEFT JOIN w ON w.submission_id = sub.id
WHERE sub.exam_started_time IS NOT NULL
  AND s.start_date_time >= $5 AND s.start_date_time <= $6
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY s.id, e.id, e.title, s.start_date_time
HAVING COALESCE(SUM(w.n), 0) > 0
ORDER BY alerts DESC, s.start_date_time DESC, s.id
LIMIT $7;

-- name: pass-rates
-- $5 since, $6 until, $7 fewest papers with a result. Exams by the pass
-- rate of the attempts started in the period, lowest first.
SELECT e.id, e.title,
  COUNT(*) AS decided,
  COUNT(*) FILTER (WHERE sub.result_status = 'Passed') AS passed,
  ROUND(COUNT(*) FILTER (WHERE sub.result_status = 'Passed') * 100.0 / COUNT(*), 1)::FLOAT8 AS rate
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.exam_started_time >= $5 AND sub.exam_started_time <= $6
  AND sub.status = 'Submitted' AND sub.evaluation_status <> 'Pending' AND sub.result_status IN ('Passed', 'Failed')
  AND ($1 = '' OR e.partner_id = $1)
  AND (NOT $2::BOOLEAN OR COALESCE(e.team_id, '') = ANY($3::TEXT[]))
  AND ($4::BIGINT = 0 OR sub.assigned_proctor_id = $4 OR sub.assigned_evaluator_id = $4)
GROUP BY e.id, e.title
HAVING COUNT(*) >= $7
ORDER BY rate, decided DESC, e.title, e.id
LIMIT 500;

-- name: eval-queue
-- $1 evaluator, $2 now. Their waiting papers (those still in the exam's
-- evaluation window, as the evaluator page lists them) by exam and by how
-- long they have waited, the exam with the oldest first.
SELECT e.id AS exam_id, e.title,
  COUNT(*) FILTER (WHERE sub.exam_submitted_time > $2::TIMESTAMPTZ - INTERVAL '1 day') AS fresh,
  COUNT(*) FILTER (WHERE sub.exam_submitted_time <= $2::TIMESTAMPTZ - INTERVAL '1 day'
                     AND sub.exam_submitted_time > $2::TIMESTAMPTZ - INTERVAL '3 days') AS mid,
  COUNT(*) FILTER (WHERE sub.exam_submitted_time <= $2::TIMESTAMPTZ - INTERVAL '3 days') AS old
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.assigned_evaluator_id = $1 AND sub.candidate_id <> $1
  AND sub.status = 'Submitted' AND sub.evaluation_status = 'Pending'
  AND sub.exam_submitted_time + make_interval(
        days => CASE WHEN e.evaluation_ends_in_days > 0 THEN e.evaluation_ends_in_days ELSE 3 END) >= $2
GROUP BY e.id, e.title
ORDER BY MIN(sub.exam_submitted_time), e.id;

-- name: turnaround
-- $1 evaluator, $2 since, $3 until. Papers they finished marking in the
-- period and the median time from submission to finished, in seconds.
SELECT COUNT(*) AS n,
  COALESCE(PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM sub.evaluated_at - sub.exam_submitted_time)), 0) AS median
FROM submissions sub
WHERE sub.assigned_evaluator_id = $1 AND sub.evaluated_at >= $2 AND sub.evaluated_at < $3
  AND sub.exam_submitted_time IS NOT NULL;

-- name: throughput
-- $1 evaluator, $2 first day (UTC midnight), $3 days. Per day: papers they
-- finished marking, and papers needing marking that reached them.
SELECT d AS at,
  (SELECT COUNT(*) FROM submissions sub WHERE sub.assigned_evaluator_id = $1
     AND sub.evaluated_at >= d AND sub.evaluated_at < d + INTERVAL '1 day') AS done,
  (SELECT COUNT(*) FROM submissions sub WHERE sub.assigned_evaluator_id = $1 AND sub.candidate_id <> $1
     AND sub.status = 'Submitted' AND (sub.evaluation_status = 'Pending' OR sub.evaluated_at IS NOT NULL)
     AND sub.exam_submitted_time >= d AND sub.exam_submitted_time < d + INTERVAL '1 day') AS arrived
FROM generate_series($2::TIMESTAMPTZ, $2::TIMESTAMPTZ + make_interval(days => $3::INT - 1), INTERVAL '1 day') d
ORDER BY d;

-- ---------------------------------------------------------------------------
-- One exam, one schedule of it, or one attempt. The caller has already
-- checked that the exam may be read. $1 exam, $2 schedule ('' = every
-- schedule of the exam).
-- ---------------------------------------------------------------------------

-- name: exam-statuses
-- Attempts (registrations not cancelled) by status, result and evaluation.
SELECT sub.status, sub.result_status, sub.evaluation_status, COUNT(*) AS n
FROM submissions sub
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2) AND sub.status <> 'Registration Cancelled'
GROUP BY 1, 2, 3;

-- name: exam-attempts
-- $3 how many. Every attempt (registrations not cancelled) with who sat it
-- and how it went, the best marks first.
SELECT sub.id, sub.schedule_id, u.email, COALESCE(NULLIF(u.full_name, ''), u.email) AS name,
  sub.status, sub.result_status, sub.evaluation_status, sub.total_marks,
  sub.exam_started_time, sub.exam_submitted_time, sub.additional_time_given,
  sub.warning_count, sub.attention_score, sub.total_away_time, sub.total_distracted_time, sub.face_count_changes
FROM submissions sub JOIN users u ON u.id = sub.candidate_id
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2) AND sub.status <> 'Registration Cancelled'
ORDER BY (sub.status = 'Submitted') DESC, sub.total_marks DESC, name, sub.id
LIMIT $3;

-- name: exam-warning-times
-- $3 attempt ('' = every attempt), $4 origin, $5 bucket length in seconds.
-- Warnings by type in buckets counted from the origin.
SELECT FLOOR(EXTRACT(EPOCH FROM (m.created_at - $4::TIMESTAMPTZ)) / $5::INT)::INT AS bucket,
  m.warning_type AS type, COUNT(*) AS n
FROM messages m JOIN submissions sub ON sub.id = m.submission_id
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2) AND ($3 = '' OR sub.id = $3)
  AND m.type_of_message IN ('Warning', 'Critical') AND m.created_at >= $4
GROUP BY 1, 2 ORDER BY 1, 2;

-- name: exam-proctors
-- Each proctor's candidates who started (no proctor: name ''), how many of
-- them were terminated, and their warnings.
SELECT COALESCE(NULLIF(u.full_name, ''), u.email, '') AS name,
  COUNT(*) AS candidates,
  COUNT(*) FILTER (WHERE sub.status = 'Terminated') AS terminated,
  COALESCE(SUM(sub.warning_count), 0) AS warnings
FROM submissions sub LEFT JOIN users u ON u.id = sub.assigned_proctor_id
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2) AND sub.exam_started_time IS NOT NULL
GROUP BY 1 ORDER BY candidates DESC, name;

-- name: exam-evaluators
-- Each evaluator's submitted papers (no evaluator: name ''): marked and
-- still waiting.
SELECT COALESCE(NULLIF(u.full_name, ''), u.email, '') AS name,
  COUNT(*) FILTER (WHERE sub.evaluation_status <> 'Pending') AS marked,
  COUNT(*) FILTER (WHERE sub.evaluation_status = 'Pending') AS pending
FROM submissions sub LEFT JOIN users u ON u.id = sub.assigned_evaluator_id
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2) AND sub.status = 'Submitted'
GROUP BY 1 ORDER BY pending DESC, marked DESC, name;

-- name: attempt-answers
-- $1 attempt. Its answers in paper order, with each question's category,
-- difficulty and marks.
SELECT a.seq_no, a.question_id, a.is_correct, a.evaluation_status, a.mark, a.answer <> '' AS answered,
  q.mark AS max_mark, q.category_id, q.difficulty
FROM answers a JOIN questions q ON q.id = a.question_id
WHERE a.submission_id = $1
ORDER BY a.seq_no, a.id;

-- name: attempt-messages
-- $1 attempt. Its messages by kind: chats (by sender), warnings, criticals.
SELECT CASE WHEN type_of_message = 'General' THEN sender ELSE type_of_message END AS label, COUNT(*) AS n
FROM messages WHERE submission_id = $1
GROUP BY 1 ORDER BY 1;
