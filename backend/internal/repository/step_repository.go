package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/google/uuid"
)

// StepRepository handles database operations for execution steps
type StepRepository struct {
	db *sql.DB
}

// NewStepRepository creates a new step repository
func NewStepRepository(db *sql.DB) *StepRepository {
	return &StepRepository{db: db}
}

// Save inserts a new execution step
func (r *StepRepository) Save(ctx context.Context, step *model.ExecutionStep) error {
	if step.ID == "" {
		step.ID = uuid.New().String()
	}
	step.CreatedAt = time.Now()

	query := `
		INSERT INTO execution_steps (id, task_id, session_id, step_number, step_type, tool_name, tool_input, tool_output, content, duration_ms, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`
	_, err := r.db.ExecContext(ctx, query,
		step.ID, step.TaskID, step.SessionID, step.StepNumber, step.StepType,
		step.ToolName, step.ToolInput, step.ToolOutput, step.Content, step.DurationMs,
		step.CreatedAt,
	)
	return err
}

// ListByTaskID retrieves all steps for a task ordered by step number
func (r *StepRepository) ListByTaskID(ctx context.Context, taskID string) ([]*model.ExecutionStep, error) {
	query := `
		SELECT id, task_id, session_id, step_number, step_type, tool_name, tool_input, tool_output, content, duration_ms, created_at
		FROM execution_steps WHERE task_id = $1 ORDER BY step_number ASC
	`
	return r.scanSteps(ctx, query, taskID)
}

// ListAfterID retrieves steps after a given step ID (for incremental polling)
func (r *StepRepository) ListAfterID(ctx context.Context, taskID, afterID string) ([]*model.ExecutionStep, error) {
	query := `
		SELECT id, task_id, session_id, step_number, step_type, tool_name, tool_input, tool_output, content, duration_ms, created_at
		FROM execution_steps 
		WHERE task_id = $1 AND created_at > (SELECT created_at FROM execution_steps WHERE id = $2)
		ORDER BY step_number ASC
	`
	return r.scanSteps(ctx, query, taskID, afterID)
}

func (r *StepRepository) scanSteps(ctx context.Context, query string, args ...interface{}) ([]*model.ExecutionStep, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var steps []*model.ExecutionStep
	for rows.Next() {
		s := &model.ExecutionStep{}
		if err := rows.Scan(
			&s.ID, &s.TaskID, &s.SessionID, &s.StepNumber, &s.StepType,
			&s.ToolName, &s.ToolInput, &s.ToolOutput, &s.Content, &s.DurationMs,
			&s.CreatedAt,
		); err != nil {
			return nil, err
		}
		steps = append(steps, s)
	}
	return steps, rows.Err()
}
