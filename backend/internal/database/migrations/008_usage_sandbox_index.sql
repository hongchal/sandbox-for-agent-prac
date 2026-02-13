-- Add index on usage_records for per-sandbox usage queries
-- GetSandboxUsageSummary queries by sandbox_id + created_at
CREATE INDEX IF NOT EXISTS idx_usage_records_sandbox ON usage_records(sandbox_id, created_at);
