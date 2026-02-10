-- Add summary column to conversation_sessions for context management
ALTER TABLE conversation_sessions ADD COLUMN IF NOT EXISTS summary TEXT DEFAULT '';
