package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
)

// TaskRepository handles database operations for tasks
type TaskRepository struct {
	db *sql.DB
}

// NewTaskRepository creates a new task repository
func NewTaskRepository(db *sql.DB) *TaskRepository {
	return &TaskRepository{db: db}
}

// Create inserts a new task into the database
func (r *TaskRepository) Create(ctx context.Context, task *model.Task) error {
	resultJSON, err := json.Marshal(task.Result)
	if err != nil {
		resultJSON = []byte("{}")
	}

	query := `
		INSERT INTO tasks (id, sandbox_id, agent_id, name, description, status, result, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`
	_, err = r.db.ExecContext(ctx, query,
		task.ID,
		task.SandboxID,
		task.AgentID,
		task.Name,
		task.Description,
		task.Status,
		resultJSON,
		task.CreatedAt,
		task.UpdatedAt,
	)
	return err
}

// GetByID retrieves a task by its ID
func (r *TaskRepository) GetByID(ctx context.Context, id string) (*model.Task, error) {
	query := `
		SELECT id, sandbox_id, agent_id, name, description, status, result, created_at, updated_at
		FROM tasks
		WHERE id = $1
	`
	task := &model.Task{}
	var resultJSON []byte

	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&task.ID,
		&task.SandboxID,
		&task.AgentID,
		&task.Name,
		&task.Description,
		&task.Status,
		&resultJSON,
		&task.CreatedAt,
		&task.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if len(resultJSON) > 0 {
		json.Unmarshal(resultJSON, &task.Result)
	}

	return task, nil
}

// ListBySandboxID retrieves all tasks for a sandbox
func (r *TaskRepository) ListBySandboxID(ctx context.Context, sandboxID string) ([]*model.Task, error) {
	query := `
		SELECT id, sandbox_id, agent_id, name, description, status, result, created_at, updated_at
		FROM tasks
		WHERE sandbox_id = $1
		ORDER BY created_at DESC
	`

	rows, err := r.db.QueryContext(ctx, query, sandboxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tasks []*model.Task
	for rows.Next() {
		task := &model.Task{}
		var resultJSON []byte

		err := rows.Scan(
			&task.ID,
			&task.SandboxID,
			&task.AgentID,
			&task.Name,
			&task.Description,
			&task.Status,
			&resultJSON,
			&task.CreatedAt,
			&task.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}

		if len(resultJSON) > 0 {
			json.Unmarshal(resultJSON, &task.Result)
		}

		tasks = append(tasks, task)
	}

	return tasks, rows.Err()
}

// Update updates a task in the database
func (r *TaskRepository) Update(ctx context.Context, task *model.Task) error {
	resultJSON, err := json.Marshal(task.Result)
	if err != nil {
		resultJSON = []byte("{}")
	}

	query := `
		UPDATE tasks
		SET sandbox_id = $2, agent_id = $3, name = $4, description = $5, status = $6, result = $7, updated_at = $8
		WHERE id = $1
	`
	task.UpdatedAt = time.Now()
	_, err = r.db.ExecContext(ctx, query,
		task.ID,
		task.SandboxID,
		task.AgentID,
		task.Name,
		task.Description,
		task.Status,
		resultJSON,
		task.UpdatedAt,
	)
	return err
}

// UpdateStatus updates only the status and result of a task
func (r *TaskRepository) UpdateStatus(ctx context.Context, id string, status model.TaskStatus, result map[string]interface{}) error {
	resultJSON, err := json.Marshal(result)
	if err != nil {
		resultJSON = []byte("{}")
	}

	query := `
		UPDATE tasks
		SET status = $2, result = $3, updated_at = $4
		WHERE id = $1
	`
	_, err = r.db.ExecContext(ctx, query, id, status, resultJSON, time.Now())
	return err
}

// Delete removes a task from the database
func (r *TaskRepository) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM tasks WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id)
	return err
}
