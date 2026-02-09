-- Add owner_id to agents (NULL = system template, non-null = user-created)
ALTER TABLE agents ADD COLUMN IF NOT EXISTS owner_id VARCHAR(255);
CREATE INDEX IF NOT EXISTS idx_agents_owner_id ON agents(owner_id);
