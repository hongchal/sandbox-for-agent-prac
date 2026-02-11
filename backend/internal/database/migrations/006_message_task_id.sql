-- conversation_messages에 task_id 컬럼 추가
-- assistant 메시지에 연결된 task를 통해 실행 과정(execution_steps)을 조회할 수 있습니다.
ALTER TABLE conversation_messages ADD COLUMN IF NOT EXISTS task_id VARCHAR(36);
CREATE INDEX IF NOT EXISTS idx_conv_messages_task ON conversation_messages(task_id);
