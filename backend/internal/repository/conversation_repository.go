package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/google/uuid"
)

// ConversationRepository handles database operations for conversations
type ConversationRepository struct {
	db *sql.DB
}

// NewConversationRepository creates a new conversation repository
func NewConversationRepository(db *sql.DB) *ConversationRepository {
	return &ConversationRepository{db: db}
}

// CreateSession inserts a new conversation session
func (r *ConversationRepository) CreateSession(ctx context.Context, session *model.ConversationSession) error {
	if session.ID == "" {
		session.ID = uuid.New().String()
	}
	session.CreatedAt = time.Now()
	session.UpdatedAt = time.Now()

	query := `
		INSERT INTO conversation_sessions (id, sandbox_id, agent_id, title, status, model_provider, model_name, billing_mode, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`
	_, err := r.db.ExecContext(ctx, query,
		session.ID, session.SandboxID, session.AgentID, session.Title,
		session.Status, session.ModelProvider, session.ModelName, session.BillingMode,
		session.CreatedAt, session.UpdatedAt,
	)
	return err
}

// GetSession retrieves a conversation session by ID
func (r *ConversationRepository) GetSession(ctx context.Context, id string) (*model.ConversationSession, error) {
	query := `
		SELECT id, sandbox_id, agent_id, title, status, model_provider, model_name, billing_mode, created_at, updated_at
		FROM conversation_sessions WHERE id = $1
	`
	s := &model.ConversationSession{}
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&s.ID, &s.SandboxID, &s.AgentID, &s.Title,
		&s.Status, &s.ModelProvider, &s.ModelName, &s.BillingMode,
		&s.CreatedAt, &s.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return s, err
}

// ListSessionsBySandbox lists all sessions for a sandbox
func (r *ConversationRepository) ListSessionsBySandbox(ctx context.Context, sandboxID string) ([]*model.ConversationSession, error) {
	query := `
		SELECT id, sandbox_id, agent_id, title, status, model_provider, model_name, billing_mode, created_at, updated_at
		FROM conversation_sessions WHERE sandbox_id = $1 ORDER BY created_at DESC
	`
	rows, err := r.db.QueryContext(ctx, query, sandboxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []*model.ConversationSession
	for rows.Next() {
		s := &model.ConversationSession{}
		if err := rows.Scan(&s.ID, &s.SandboxID, &s.AgentID, &s.Title,
			&s.Status, &s.ModelProvider, &s.ModelName, &s.BillingMode,
			&s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

// UpdateSessionStatus updates the status of a session
func (r *ConversationRepository) UpdateSessionStatus(ctx context.Context, id string, status model.SessionStatus) error {
	query := `UPDATE conversation_sessions SET status = $2, updated_at = $3 WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id, status, time.Now())
	return err
}

// SaveMessage inserts a new message into the conversation
func (r *ConversationRepository) SaveMessage(ctx context.Context, msg *model.ConversationMessage) error {
	if msg.ID == "" {
		msg.ID = uuid.New().String()
	}
	msg.CreatedAt = time.Now()

	toolCallsJSON, _ := json.Marshal(msg.ToolCalls)
	tokenUsageJSON, _ := json.Marshal(msg.TokenUsage)

	query := `
		INSERT INTO conversation_messages (id, session_id, task_id, role, content, tool_calls, token_usage, cost, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`
	_, err := r.db.ExecContext(ctx, query,
		msg.ID, msg.SessionID, msg.TaskID, msg.Role, msg.Content,
		toolCallsJSON, tokenUsageJSON, msg.Cost, msg.CreatedAt,
	)
	return err
}

// GetMessages retrieves all messages for a session
func (r *ConversationRepository) GetMessages(ctx context.Context, sessionID string) ([]*model.ConversationMessage, error) {
	query := `
		SELECT id, session_id, task_id, role, content, tool_calls, token_usage, cost, created_at
		FROM conversation_messages WHERE session_id = $1 ORDER BY created_at ASC
	`
	return r.scanMessages(ctx, query, sessionID)
}

// GetRecentMessages retrieves the most recent messages for a session
func (r *ConversationRepository) GetRecentMessages(ctx context.Context, sessionID string, limit int) ([]*model.ConversationMessage, error) {
	query := `
		SELECT id, session_id, task_id, role, content, tool_calls, token_usage, cost, created_at
		FROM conversation_messages WHERE session_id = $1 ORDER BY created_at DESC LIMIT $2
	`
	return r.scanMessages(ctx, query, sessionID, limit)
}

// GetSessionSummary retrieves the conversation summary for a session
func (r *ConversationRepository) GetSessionSummary(ctx context.Context, sessionID string) (string, error) {
	var summary sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT summary FROM conversation_sessions WHERE id = $1`, sessionID).Scan(&summary)
	if err != nil {
		return "", err
	}
	return summary.String, nil
}

// SaveSessionSummary saves the conversation summary for a session
func (r *ConversationRepository) SaveSessionSummary(ctx context.Context, sessionID, summary string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE conversation_sessions SET summary = $2, updated_at = $3 WHERE id = $1`, sessionID, summary, time.Now())
	return err
}

// CountMessages returns the total number of messages for a session
func (r *ConversationRepository) CountMessages(ctx context.Context, sessionID string) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_messages WHERE session_id = $1`, sessionID).Scan(&count)
	return count, err
}

func (r *ConversationRepository) scanMessages(ctx context.Context, query string, args ...interface{}) ([]*model.ConversationMessage, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var messages []*model.ConversationMessage
	for rows.Next() {
		m := &model.ConversationMessage{}
		var toolCallsJSON, tokenUsageJSON []byte
		if err := rows.Scan(&m.ID, &m.SessionID, &m.TaskID, &m.Role, &m.Content,
			&toolCallsJSON, &tokenUsageJSON, &m.Cost, &m.CreatedAt); err != nil {
			return nil, err
		}
		if len(toolCallsJSON) > 0 {
			json.Unmarshal(toolCallsJSON, &m.ToolCalls)
		}
		if len(tokenUsageJSON) > 0 {
			json.Unmarshal(tokenUsageJSON, &m.TokenUsage)
		}
		messages = append(messages, m)
	}
	return messages, rows.Err()
}
