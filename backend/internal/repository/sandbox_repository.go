package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
)

// SandboxRepository handles database operations for sandboxes
type SandboxRepository struct {
	db *sql.DB
}

// NewSandboxRepository creates a new sandbox repository
func NewSandboxRepository(db *sql.DB) *SandboxRepository {
	return &SandboxRepository{db: db}
}

// Create inserts a new sandbox into the database
func (r *SandboxRepository) Create(ctx context.Context, sandbox *model.Sandbox) error {
	query := `
		INSERT INTO sandboxes (id, agent_id, owner_id, status, cpu_limit, memory_limit, storage_limit, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`
	_, err := r.db.ExecContext(ctx, query,
		sandbox.ID,
		sandbox.AgentID,
		sandbox.OwnerID,
		sandbox.Status,
		sandbox.CPULimit,
		sandbox.MemoryLimit,
		sandbox.StorageLimit,
		sandbox.CreatedAt,
		sandbox.UpdatedAt,
	)
	return err
}

// GetByID retrieves a sandbox by its ID
func (r *SandboxRepository) GetByID(ctx context.Context, id string) (*model.Sandbox, error) {
	query := `
		SELECT id, agent_id, owner_id, status, cpu_limit, memory_limit, storage_limit, created_at, updated_at
		FROM sandboxes
		WHERE id = $1
	`
	sandbox := &model.Sandbox{}
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&sandbox.ID,
		&sandbox.AgentID,
		&sandbox.OwnerID,
		&sandbox.Status,
		&sandbox.CPULimit,
		&sandbox.MemoryLimit,
		&sandbox.StorageLimit,
		&sandbox.CreatedAt,
		&sandbox.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sandbox, nil
}

// List retrieves all sandboxes, optionally filtered by owner
func (r *SandboxRepository) List(ctx context.Context, ownerID *string) ([]*model.Sandbox, error) {
	var query string
	var args []interface{}

	if ownerID != nil {
		query = `
			SELECT id, agent_id, owner_id, status, cpu_limit, memory_limit, storage_limit, created_at, updated_at
			FROM sandboxes
			WHERE owner_id = $1 OR owner_id IS NULL
			ORDER BY created_at DESC
		`
		args = append(args, *ownerID)
	} else {
		query = `
			SELECT id, agent_id, owner_id, status, cpu_limit, memory_limit, storage_limit, created_at, updated_at
			FROM sandboxes
			ORDER BY created_at DESC
		`
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sandboxes []*model.Sandbox
	for rows.Next() {
		sandbox := &model.Sandbox{}
		err := rows.Scan(
			&sandbox.ID,
			&sandbox.AgentID,
			&sandbox.OwnerID,
			&sandbox.Status,
			&sandbox.CPULimit,
			&sandbox.MemoryLimit,
			&sandbox.StorageLimit,
			&sandbox.CreatedAt,
			&sandbox.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		sandboxes = append(sandboxes, sandbox)
	}

	return sandboxes, rows.Err()
}

// Update updates a sandbox in the database
func (r *SandboxRepository) Update(ctx context.Context, sandbox *model.Sandbox) error {
	query := `
		UPDATE sandboxes
		SET agent_id = $2, owner_id = $3, status = $4, updated_at = $5
		WHERE id = $1
	`
	sandbox.UpdatedAt = time.Now()
	_, err := r.db.ExecContext(ctx, query,
		sandbox.ID,
		sandbox.AgentID,
		sandbox.OwnerID,
		sandbox.Status,
		sandbox.UpdatedAt,
	)
	return err
}

// Delete removes a sandbox from the database
func (r *SandboxRepository) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM sandboxes WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id)
	return err
}

// UpdateStatus updates only the status of a sandbox
func (r *SandboxRepository) UpdateStatus(ctx context.Context, id string, status model.SandboxStatus) error {
	query := `
		UPDATE sandboxes
		SET status = $2, updated_at = $3
		WHERE id = $1
	`
	_, err := r.db.ExecContext(ctx, query, id, status, time.Now())
	return err
}
