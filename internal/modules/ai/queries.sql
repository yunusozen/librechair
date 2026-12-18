-- name: GetAnalysis :one
SELECT * FROM ai_analyses WHERE submission_id = $1;

-- name: ListAnalyses :many
SELECT * FROM ai_analyses WHERE submission_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: QueueAnalysis :exec
-- A fresh analysis of file: the previous result and error are cleared. Token counters are kept so that
-- they add up everything spent on the submission.
INSERT INTO ai_analyses (submission_id, source_file_id, status)
VALUES ($1, $2, 'pending')
ON CONFLICT (submission_id) DO UPDATE
SET source_file_id = EXCLUDED.source_file_id, status = 'pending', model = '', result = '{}', error = '',
    created_at = now(), completed_at = NULL;

-- name: MarkRunning :execrows
UPDATE ai_analyses SET status = 'running'
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');

-- name: MarkRetrying :execrows
UPDATE ai_analyses
SET status = 'pending', error = $3,
    input_tokens = input_tokens + sqlc.arg(input_tokens)::int, output_tokens = output_tokens + sqlc.arg(output_tokens)::int
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');

-- name: MarkDone :execrows
UPDATE ai_analyses
SET status = 'done', model = $3, result = $4, error = '',
    input_tokens = input_tokens + sqlc.arg(input_tokens)::int, output_tokens = output_tokens + sqlc.arg(output_tokens)::int,
    completed_at = now()
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');

-- name: MarkFinished :execrows
-- Ends an analysis without a result (failed or skipped).
UPDATE ai_analyses
SET status = sqlc.arg(status)::text, error = sqlc.arg(error)::text, model = $3,
    input_tokens = input_tokens + sqlc.arg(input_tokens)::int, output_tokens = output_tokens + sqlc.arg(output_tokens)::int,
    completed_at = now()
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');

-- name: GetFormatRules :one
SELECT * FROM ai_format_rules WHERE conference_id = $1;

-- name: UpsertFormatRules :exec
INSERT INTO ai_format_rules (conference_id, rules) VALUES ($1, $2)
ON CONFLICT (conference_id) DO UPDATE SET rules = EXCLUDED.rules, updated_at = now();

-- name: SetFormatTemplate :exec
INSERT INTO ai_format_rules (conference_id, template_name, template_pdf) VALUES ($1, $2, $3)
ON CONFLICT (conference_id) DO UPDATE SET template_name = EXCLUDED.template_name, template_pdf = EXCLUDED.template_pdf, updated_at = now();

-- name: ClearFormatTemplate :exec
UPDATE ai_format_rules SET template_name = '', template_pdf = NULL, updated_at = now() WHERE conference_id = $1;

-- name: GetFormatCheck :one
SELECT * FROM ai_format_checks WHERE submission_id = $1;

-- name: ListFormatChecks :many
SELECT * FROM ai_format_checks WHERE submission_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: QueueFormatCheck :exec
INSERT INTO ai_format_checks (submission_id, source_file_id, status)
VALUES ($1, $2, 'pending')
ON CONFLICT (submission_id) DO UPDATE
SET source_file_id = EXCLUDED.source_file_id, status = 'pending', model = '', result = '{}', error = '',
    created_at = now(), completed_at = NULL;

-- name: MarkFormatRunning :execrows
UPDATE ai_format_checks SET status = 'running'
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');

-- name: MarkFormatRetrying :execrows
UPDATE ai_format_checks
SET status = 'pending', error = $3,
    input_tokens = input_tokens + sqlc.arg(input_tokens)::int, output_tokens = output_tokens + sqlc.arg(output_tokens)::int
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');

-- name: MarkFormatDone :execrows
UPDATE ai_format_checks
SET status = 'done', model = $3, result = $4, error = '',
    input_tokens = input_tokens + sqlc.arg(input_tokens)::int, output_tokens = output_tokens + sqlc.arg(output_tokens)::int,
    completed_at = now()
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');

-- name: MarkFormatFinished :execrows
UPDATE ai_format_checks
SET status = sqlc.arg(status)::text, error = sqlc.arg(error)::text, model = $3,
    input_tokens = input_tokens + sqlc.arg(input_tokens)::int, output_tokens = output_tokens + sqlc.arg(output_tokens)::int,
    completed_at = now()
WHERE submission_id = $1 AND source_file_id = $2 AND status IN ('pending', 'running');
