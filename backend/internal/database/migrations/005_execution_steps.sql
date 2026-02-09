-- Execution steps for autonomous agent execution (P0)
CREATE TABLE IF NOT EXISTS execution_steps (
    id VARCHAR(36) PRIMARY KEY,
    task_id VARCHAR(36) NOT NULL,
    session_id VARCHAR(36),
    step_number INT NOT NULL,
    step_type VARCHAR(20) NOT NULL,
    tool_name VARCHAR(100),
    tool_input TEXT,
    tool_output TEXT,
    content TEXT,
    duration_ms INT,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_exec_steps_task ON execution_steps(task_id, step_number);

-- Extend tasks table for autonomous execution
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS execution_mode VARCHAR(20) DEFAULT 'manual';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS session_id VARCHAR(36);
