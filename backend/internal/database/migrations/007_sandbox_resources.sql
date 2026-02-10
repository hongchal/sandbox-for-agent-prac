-- Add resource limit columns to sandboxes table
ALTER TABLE sandboxes ADD COLUMN IF NOT EXISTS cpu_limit VARCHAR(20) NOT NULL DEFAULT '1';
ALTER TABLE sandboxes ADD COLUMN IF NOT EXISTS memory_limit VARCHAR(20) NOT NULL DEFAULT '512Mi';
ALTER TABLE sandboxes ADD COLUMN IF NOT EXISTS storage_limit VARCHAR(20) NOT NULL DEFAULT '1Gi';
