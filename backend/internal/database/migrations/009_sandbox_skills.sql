-- Track which skills are installed in each sandbox
CREATE TABLE IF NOT EXISTS sandbox_skills (
    id VARCHAR(36) PRIMARY KEY DEFAULT gen_random_uuid()::text,
    sandbox_id VARCHAR(36) NOT NULL REFERENCES sandboxes(id) ON DELETE CASCADE,
    skill_name VARCHAR(100) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'installed',  -- installing, installed, failed
    installed_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(sandbox_id, skill_name)
);

-- Index for fast lookup by sandbox
CREATE INDEX IF NOT EXISTS idx_sandbox_skills_sandbox ON sandbox_skills(sandbox_id);
